package web

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/layer87-labs/nosquare/internal/server/auth"
	"github.com/layer87-labs/nosquare/internal/server/oauth"
	"github.com/layer87-labs/nosquare/internal/server/product"
	"github.com/layer87-labs/nosquare/internal/server/store"
)

// A small authorization server for AI clients: the code grant with PKCE and rotating refresh tokens, nothing else. See
// docs/server.md, section 5.

const (
	codeValid    = 2 * time.Minute
	accessValid  = time.Hour
	refreshValid = 60 * 24 * time.Hour
)

// resource is the address of an MCP endpoint: of all buildings, or of one.
func (s *Server) resource(building string) string {
	address := s.Config.BaseURL.String() + product.MCPPath
	if building != "" {
		address += "/b/" + building
	}
	return address
}

// buildingOf is the opposite; false when the address is no endpoint of this instance.
func (s *Server) buildingOf(resource string) (building string, ok bool) {
	if resource == s.resource("") {
		return "", true
	}
	building, ok = strings.CutPrefix(resource, s.resource("")+"/b/")
	return building, ok && store.IsID(building)
}

// protectedResource is the metadata of RFC 9728. It says the same for a building that does not exist.
func (s *Server) protectedResource(w http.ResponseWriter, r *http.Request, _ *call) error {
	building := r.PathValue("building")
	if building != "" && !store.IsID(building) {
		return store.ErrNotFound
	}
	return ok(w, map[string]any{
		"resource": s.resource(building), "authorization_servers": []string{s.Config.BaseURL.String()},
		"scopes_supported": []string{product.ScopeRead, product.ScopeWrite}, "bearer_methods_supported": []string{"header"},
		"resource_name": s.Config.InstanceName,
	})
}

// authorizationServer is the metadata of RFC 8414.
func (s *Server) authorizationServer(w http.ResponseWriter, _ *http.Request, _ *call) error {
	base := s.Config.BaseURL.String()
	metadata := map[string]any{
		"issuer": base, "authorization_endpoint": base + "/oauth/authorize", "token_endpoint": base + "/oauth/token",
		"revocation_endpoint": base + "/oauth/revoke", "scopes_supported": []string{product.ScopeRead, product.ScopeWrite},
		"response_types_supported": []string{"code"}, "response_modes_supported": []string{"query"},
		"grant_types_supported": []string{"authorization_code", "refresh_token"}, "code_challenge_methods_supported": []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"none"}, "revocation_endpoint_auth_methods_supported": []string{"none"},
		"client_id_metadata_document_supported": true, "authorization_response_iss_parameter_supported": true,
	}
	if s.Config.MCPRegistration {
		metadata["registration_endpoint"] = base + "/oauth/register"
	}
	return ok(w, metadata)
}

// authorization is a checked request of a client.
type authorization struct {
	client                     oauth.Client
	redirect                   *url.URL
	state, challenge, resource string
	building                   string // set when the endpoint is that of one building
	write                      bool
}

// sentBack is an error that belongs to the client, not to the person.
type sentBack struct{ code string }

func (e sentBack) Error() string { return e.code }

var challengePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

func (s *Server) authorization(ctx context.Context, c *call, query string) (a authorization, err error) {
	unknown := &Problem{Status: http.StatusBadRequest, Code: "E_CLIENT"}
	values, err := url.ParseQuery(query)
	if err != nil {
		return a, unknown
	}
	for _, list := range values {
		if len(list) != 1 {
			return a, unknown
		}
	}
	if a.client, err = s.client(ctx, c, values.Get("client_id")); errors.Is(err, oauth.ErrClient) || errors.Is(err, store.ErrNotFound) {
		s.Log.InfoContext(ctx, "client not accepted", "error", err)
		return a, unknown
	} else if err != nil {
		return a, err
	}
	redirect, ok := a.client.Redirect(values.Get("redirect_uri"))
	if !ok { // from here on errors go to the client, but never to an address that is not its own
		return a, unknown
	}
	a.redirect, a.state, a.challenge = redirect, values.Get("state"), values.Get("code_challenge")
	if a.resource = values.Get("resource"); a.resource == "" {
		a.resource = s.resource("")
	}
	if len(a.state) > 1000 {
		a.state = ""
		return a, sentBack{"invalid_request"}
	}
	if values.Get("response_type") != "code" {
		return a, sentBack{"unsupported_response_type"}
	}
	if values.Get("code_challenge_method") != "S256" || !challengePattern.MatchString(a.challenge) {
		return a, sentBack{"invalid_request"}
	}
	if a.building, ok = s.buildingOf(a.resource); !ok {
		return a, sentBack{"invalid_target"}
	}
	scopes := strings.Fields(values.Get("scope"))
	a.write = slices.Contains(scopes, product.ScopeWrite)
	if len(scopes) > 0 && !a.write && !slices.Contains(scopes, product.ScopeRead) {
		return a, sentBack{"invalid_scope"}
	}
	return a, nil
}

func (s *Server) client(ctx context.Context, c *call, id string) (client oauth.Client, err error) {
	if oauth.IsDocument(id) {
		return s.Clients.Client(ctx, id)
	}
	if !s.Config.MCPRegistration || !store.IsID(id) {
		return client, oauth.ErrClient
	}
	err = s.Store.As(ctx, c.actor, func(tx *store.Tx) error {
		found, err := tx.OAuthClient(ctx, id)
		client = oauth.Client{ID: found.ID, Name: found.Name, RedirectURIs: found.RedirectURIs}
		return err
	})
	return client, err
}

type consentData struct {
	Request                  string // the query, to be checked again
	Client, Host, ReturnHost string
	Document, Loopback       bool // whether Host is proven; whether the client runs on the computer of the person
	Write                    bool // whether the client asks for it
	Create                   bool // whether it can be allowed to create buildings
	One                      bool // endpoint of one building
	Buildings                []cardView
	Problem                  *Problem
	Ticked                   map[string]bool // what the person had ticked before a problem: ids of buildings, write, create
}

func (s *Server) consentPage(w http.ResponseWriter, r *http.Request, c *call) error {
	return s.consent(w, r, c, r.URL.RawQuery, nil)
}

func (s *Server) consent(w http.ResponseWriter, r *http.Request, c *call, query string, problem *Problem) error {
	a, err := s.authorization(r.Context(), c, query)
	if err != nil {
		return s.refuseClient(w, r, c, a, err)
	}
	data := consentData{Request: query, Client: line(a.client.Name, 60), ReturnHost: a.redirect.Hostname(), Loopback: oauth.Loopback(a.redirect),
		Write: a.write, Create: a.write && a.building == "" && s.ownLimit(c.person) > 0, One: a.building != "", Problem: problem}
	if u, err := url.Parse(a.client.ID); err == nil && u.Host != "" {
		data.Host, data.Document = u.Host, true
	}
	if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error {
		cards, err := tx.Buildings(r.Context())
		for _, card := range cards {
			if a.building == "" || card.ID == a.building {
				data.Buildings = append(data.Buildings, cardView{card, summaryOf(card.Summary)})
			}
		}
		return err
	}); err != nil {
		return err
	}
	if data.One && len(data.Buildings) == 0 {
		return store.ErrNotFound
	}
	status := http.StatusOK
	if problem != nil { // only then: a link must not be able to tick anything
		status = problem.Status
		data.Ticked = map[string]bool{"write": r.PostForm.Get("write") == "on", "create": r.PostForm.Get("create") == "on"}
		for _, id := range r.PostForm["building"] {
			data.Ticked[id] = true
		}
	}
	s.render(w, c, status, "consent", "consent.title", data)
	return nil
}

func (s *Server) refuseClient(w http.ResponseWriter, r *http.Request, c *call, a authorization, err error) error {
	var back sentBack
	if !errors.As(err, &back) {
		return err
	}
	note(r, func(i *info) { i.code = back.code })
	return s.sendBack(w, c, a, "error", back.code)
}

// sendBack returns to the client. It is a page and not a redirect: browsers apply form-action to redirects after a form
// too, and nobody knows where the client leads people next.
func (s *Server) sendBack(w http.ResponseWriter, c *call, a authorization, pairs ...string) error {
	target := *a.redirect
	query := target.Query()
	for i := 0; i < len(pairs); i += 2 {
		query.Set(pairs[i], pairs[i+1])
	}
	if a.state != "" {
		query.Set("state", a.state)
	}
	query.Set("iss", s.Config.BaseURL.String())
	target.RawQuery = query.Encode()
	s.render(w, c, http.StatusOK, "sentback", "consent.back_title", struct {
		URL, Client string
		Allowed     bool
	}{target.String(), line(a.client.Name, 60), pairs[0] == "code"})
	return nil
}

func (s *Server) decideConsent(w http.ResponseWriter, r *http.Request, c *call) error {
	if err := r.ParseForm(); err != nil {
		return broken(err)
	}
	query := r.PostForm.Get("request")
	a, err := s.authorization(r.Context(), c, query)
	if err != nil {
		return s.refuseClient(w, r, c, a, err)
	}
	if r.PostForm.Get("decision") != "allow" {
		return s.sendBack(w, c, a, "error", "access_denied")
	}
	buildings, err := ticked(r)
	if err != nil {
		return err
	}
	if a.building != "" {
		buildings = []string{a.building}
	}
	write := a.write && r.PostForm.Get("write") == "on"
	create := a.write && a.building == "" && r.PostForm.Get("create") == "on"
	if create && !write { // a building nobody may fill is of no use
		return s.consent(w, r, c, query, &Problem{Status: http.StatusBadRequest, Code: "E_CREATE_ONLY"})
	}
	if len(buildings) == 0 && !create {
		return s.consent(w, r, c, query, &Problem{Status: http.StatusBadRequest, Code: "E_NOTHING_TICKED"})
	}
	code := auth.Secret()
	g := store.Grant{ClientID: a.client.ID, ClientName: line(a.client.Name, 60), RedirectURI: a.redirect.String(), Resource: a.resource,
		MayWrite: write, MayCreate: create, Buildings: buildings}
	if g.ClientName == "" {
		g.ClientName = a.redirect.Hostname()
	}
	if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error {
		id, err := tx.CreateGrant(r.Context(), g, store.Hash(code), a.challenge, codeValid)
		if err != nil {
			return err
		}
		return tx.Audit(r.Context(), c.origin, "", "connection.allow", id, map[string]string{"client": g.ClientName})
	}); errors.Is(err, store.ErrForbidden) { // a building that is not theirs
		return store.ErrNotFound
	} else if err != nil {
		return err
	}
	return s.sendBack(w, c, a, "code", code)
}

func ticked(r *http.Request) ([]string, error) {
	buildings := r.PostForm["building"]
	if len(buildings) > 1000 || slices.ContainsFunc(buildings, func(id string) bool { return !store.IsID(id) }) {
		return nil, store.ErrNotFound
	}
	return buildings, nil
}

// For the programs ------------------------------------------------------------------------------------------------------------

// refused is an answer in the form of RFC 6749.
type refused struct {
	status int
	code   string
	about  string
}

func (e refused) Error() string { return e.code }

// program serves an endpoint that programs call without a cookie.
func (s *Server) program(fn handlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c := s.newCall(r)
		r.Body = http.MaxBytesReader(w, r.Body, formLimit)
		err := fn(w, r, c)
		var no refused
		if err == nil {
			return
		} else if errors.As(err, &no) {
			note(r, func(i *info) { i.code = no.code })
			writeJSON(w, no.status, "application/json", map[string]string{"error": no.code, "error_description": no.about})
			return
		}
		c.api = true
		s.fail(w, r, c, err)
	}
}

func once(r *http.Request) error {
	if err := r.ParseForm(); err != nil {
		return refused{http.StatusBadRequest, "invalid_request", "the form is not readable"}
	}
	for key, list := range r.PostForm {
		if len(list) != 1 {
			return refused{http.StatusBadRequest, "invalid_request", line(key, 40) + " is given twice"}
		}
	}
	return nil
}

func (s *Server) token(w http.ResponseWriter, r *http.Request, c *call) error {
	if err := once(r); err != nil {
		return err
	}
	form := r.PostForm
	client, resource := form.Get("client_id"), form.Get("resource")
	access, refresh := product.AccessToken+auth.Secret(), product.RefreshToken+auth.Secret()
	tokens := store.Tokens{Access: store.Hash(access), Refresh: store.Hash(refresh), AccessValid: accessValid, RefreshValid: refreshValid}
	var g store.Grant
	done := false
	var step func(*store.Tx) error
	switch form.Get("grant_type") {
	case "authorization_code":
		step = func(tx *store.Tx) (err error) {
			g, done, err = tx.TakeCode(r.Context(), store.Hash(form.Get("code")), func(g store.Grant, challenge string) bool {
				sum := sha256.Sum256([]byte(form.Get("code_verifier")))
				proof := base64.RawURLEncoding.EncodeToString(sum[:])
				return subtle.ConstantTimeCompare([]byte(proof), []byte(challenge)) == 1 && client == g.ClientID &&
					form.Get("redirect_uri") == g.RedirectURI && (resource == "" || resource == g.Resource)
			}, tokens)
			return err
		}
	case "refresh_token":
		step = func(tx *store.Tx) (err error) {
			g, done, err = tx.Refresh(r.Context(), store.Hash(form.Get("refresh_token")), func(g store.Grant) bool {
				return client == g.ClientID && (resource == "" || resource == g.Resource)
			}, tokens)
			return err
		}
	default:
		return refused{http.StatusBadRequest, "unsupported_grant_type", "authorization_code and refresh_token are supported"}
	}
	if err := s.Store.As(r.Context(), store.Auth, func(tx *store.Tx) error {
		if err := step(tx); err != nil || done || g.ID == "" {
			return err
		}
		// somebody has used a code or a token that was used before, or that is not theirs
		c.origin.Account = g.AccountID
		return tx.Audit(r.Context(), c.origin, "", "connection.misuse", g.ID, map[string]string{"client": g.ClientName})
	}); err != nil {
		return err
	}
	if !done {
		if g.ID != "" {
			s.Log.WarnContext(r.Context(), "a code or refresh token was used wrongly, the connection has ended", "code", "W_TOKEN_REUSE", "grant_id", g.ID)
		}
		return refused{http.StatusBadRequest, "invalid_grant", "the code or refresh token is not valid any more; ask the person again"}
	}
	scope := product.ScopeRead
	if g.MayWrite {
		scope += " " + product.ScopeWrite
	}
	w.Header().Set("Pragma", "no-cache")
	return ok(w, map[string]any{"access_token": access, "token_type": "Bearer", "expires_in": int(accessValid / time.Second),
		"refresh_token": refresh, "scope": scope})
}

// revokeToken answers the same whether there was something to revoke or not (RFC 7009).
func (s *Server) revokeToken(w http.ResponseWriter, r *http.Request, c *call) error {
	if err := once(r); err != nil {
		return err
	}
	if err := s.Store.As(r.Context(), store.Auth, func(tx *store.Tx) error {
		g, err := tx.RevokeToken(r.Context(), store.Hash(r.PostForm.Get("token")), r.PostForm.Get("client_id"))
		if err != nil {
			return err
		}
		c.origin.Account = g.AccountID
		return tx.Audit(r.Context(), c.origin, "", "connection.revoke", g.ID, map[string]string{"client": g.ClientName})
	}); err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	w.WriteHeader(http.StatusOK)
	return nil
}

// registerClient is RFC 7591, for clients that do not publish a document. Off unless configured.
func (s *Server) registerClient(w http.ResponseWriter, r *http.Request, c *call) error {
	var body struct {
		Name         string   `json:"client_name"`
		RedirectURIs []string `json:"redirect_uris"`
		Auth         string   `json:"token_endpoint_auth_method"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return refused{http.StatusBadRequest, "invalid_client_metadata", "the body is not readable"}
	}
	client := oauth.Client{ID: store.NewID(), Name: line(body.Name, 60), RedirectURIs: body.RedirectURIs}
	if err := client.Check(); err != nil {
		return refused{http.StatusBadRequest, "invalid_redirect_uri", err.Error()}
	}
	if body.Auth != "" && body.Auth != "none" {
		return refused{http.StatusBadRequest, "invalid_client_metadata", "token_endpoint_auth_method has to be none"}
	}
	if err := s.Store.As(r.Context(), store.Anonymous, func(tx *store.Tx) error {
		room, err := tx.Allow(r.Context(), store.Rate{Bucket: "register " + c.origin.Network, Limit: 20, Window: time.Hour},
			store.Rate{Bucket: "register", Limit: 500, Window: 24 * time.Hour})
		if err != nil {
			return err
		}
		if !room {
			return &Problem{Status: http.StatusTooManyRequests, Code: "E_RATE"}
		}
		return tx.AddOAuthClient(r.Context(), store.OAuthClient{ID: client.ID, Name: client.Name, RedirectURIs: client.RedirectURIs})
	}); err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, "application/json", map[string]any{"client_id": client.ID, "client_name": client.Name,
		"redirect_uris": client.RedirectURIs, "token_endpoint_auth_method": "none", "client_id_issued_at": time.Now().Unix(),
		"grant_types": []string{"authorization_code", "refresh_token"}, "response_types": []string{"code"}})
	return nil
}

// For the person --------------------------------------------------------------------------------------------------------------

func (s *Server) changeConnection(w http.ResponseWriter, r *http.Request, c *call) error {
	id := r.PathValue("id")
	if !store.IsID(id) {
		return store.ErrNotFound
	}
	if err := r.ParseForm(); err != nil {
		return broken(err)
	}
	buildings, err := ticked(r)
	if err != nil {
		return err
	}
	if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error {
		if r.PostForm.Get("action") == "revoke" {
			if err := tx.RevokeGrant(r.Context(), id); err != nil {
				return err
			}
			return tx.Audit(r.Context(), c.origin, "", "connection.revoke", id, nil)
		}
		if err := tx.ChangeGrant(r.Context(), id, buildings); err != nil {
			return err
		}
		return tx.Audit(r.Context(), c.origin, "", "connection.change", id, nil)
	}); errors.Is(err, store.ErrForbidden) {
		return store.ErrNotFound
	} else if err != nil {
		return err
	}
	return redirect(w, r, "/account?saved#connections")
}
