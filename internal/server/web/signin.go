package web

import (
	"cmp"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/layer87-labs/nosquare/internal/server/auth"
	"github.com/layer87-labs/nosquare/internal/server/config"
	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/visible"
)

func redirect(w http.ResponseWriter, r *http.Request, path string) error {
	http.Redirect(w, r, path, http.StatusSeeOther)
	return nil
}

func (s *Server) home(w http.ResponseWriter, r *http.Request, c *call) error {
	if c.person == nil {
		return redirect(w, r, "/sign-in")
	}
	return redirect(w, r, startPage)
}

const startPage = "/buildings"

type signInData struct {
	Email, Next string
	Problem     *Problem
}

func (s *Server) signInPage(w http.ResponseWriter, r *http.Request, c *call) error {
	next := auth.LocalPath(r.URL.Query().Get("next"))
	if c.person != nil {
		if next == "" {
			next = startPage
		}
		return redirect(w, r, next)
	}
	s.render(w, c, http.StatusOK, "signin", "signin.title", signInData{Next: next})
	return nil
}

func (s *Server) requestLink(w http.ResponseWriter, r *http.Request, c *call) error {
	data := signInData{Email: strings.TrimSpace(r.PostFormValue("email")), Next: auth.LocalPath(r.PostFormValue("next"))}
	refuse := func(p *Problem) error {
		note(r, func(i *info) { i.code = p.Code })
		data.Problem = p
		s.render(w, c, p.Status, "signin", "signin.title", data)
		return nil
	}
	email, err := config.SignInEmail(data.Email)
	if err != nil {
		return refuse(&Problem{Status: http.StatusBadRequest, Code: "E_EMAIL"})
	}
	if proof, ok := strings.CutPrefix(data.Next, acceptPath); ok { // from the page of an invitation, so somebody is there
		if hash, err := hex.DecodeString(proof); err == nil {
			if err := s.opened(r.Context(), hash); err != nil {
				return err
			}
		}
	}
	browser, crowded, err := s.Auth.RequestLink(r.Context(), c.origin, email, c.language, data.Next, s.cookie(r, knownCookie))
	if errors.Is(err, auth.ErrTooMany) {
		return refuse(problemOf(err))
	} else if err != nil {
		return err
	}
	s.setCookie(w, browserCookie, browser, 20*time.Minute)
	s.setCookie(w, addressCookie, base64.RawURLEncoding.EncodeToString([]byte(email)), 20*time.Minute)
	if crowded {
		return redirect(w, r, "/sign-in/code?crowded=1")
	}
	return redirect(w, r, "/sign-in/code")
}

type codeData struct {
	Address string // that was typed in
	Unseen  bool   // it holds characters that nobody sees; said for every such address, with an account or without
	Crowded bool   // the mails for new addresses are used up, for all or for the network
	Problem *Problem
}

// typed is the address that was typed in on the page before. It stays out of the path, which ends up in logs of others.
func (s *Server) typed(r *http.Request) string {
	text, err := base64.RawURLEncoding.DecodeString(s.cookie(r, addressCookie))
	if err != nil {
		return ""
	}
	email, err := config.SignInEmail(string(text))
	if err != nil {
		return ""
	}
	return email
}

func (s *Server) codePage(w http.ResponseWriter, r *http.Request, c *call) error {
	if s.cookie(r, browserCookie) == "" {
		return redirect(w, r, "/sign-in")
	}
	address := s.typed(r)
	s.render(w, c, http.StatusOK, "code", "code.title", codeData{Address: address, Unseen: config.Unseen(address), Crowded: r.URL.Query().Get("crowded") != ""})
	return nil
}

func (s *Server) confirmCode(w http.ResponseWriter, r *http.Request, c *call) error {
	result, err := s.Auth.ByCode(r.Context(), c.origin, r.PostFormValue("code"), s.cookie(r, browserCookie), clientHint(r), c.language)
	if errors.Is(err, auth.ErrInvalid) {
		s.signIns.Inc(r.Context(), "code", "refused")
		p := &Problem{Status: http.StatusForbidden, Code: "E_CODE"}
		note(r, func(i *info) { i.code = p.Code })
		address := s.typed(r)
		s.render(w, c, p.Status, "code", "code.title", codeData{Address: address, Unseen: config.Unseen(address), Problem: p})
		return nil
	} else if err != nil {
		return err
	}
	return s.welcome(w, r, c, "code", result)
}

func (s *Server) welcome(w http.ResponseWriter, r *http.Request, c *call, way string, result auth.SignedIn) error {
	s.signIns.Inc(r.Context(), way, "ok")
	if old := s.cookie(r, sessionCookie); old != "" { // the browser forgets it, so nobody else may use it either
		if err := s.Auth.End(r.Context(), old); err != nil {
			return err
		}
	}
	known, err := s.Auth.Remember(r.Context(), result.Person.ID, result.Person.Email, s.cookie(r, knownCookie))
	if err != nil {
		return err
	}
	s.setCookie(w, knownCookie, known, 400*24*time.Hour) // longer than that browsers keep none
	s.setCookie(w, browserCookie, "", 0)
	s.setCookie(w, addressCookie, "", 0)
	s.setCookie(w, inviteCookie, "", 0)
	s.setCookie(w, sessionCookie, result.Secret, auth.SessionAbsolute)
	next := cmp.Or(result.Next, startPage)
	if result.New && (next == startPage || next == "/") { // there is nothing to see yet
		next = firstPage
	}
	next, err = s.accept(r, c, result.Secret, next)
	if err != nil {
		return err
	}
	return redirect(w, r, next)
}

const firstPage = "/buildings/new" // after the first sign-in

type linkData struct {
	Token string
	State store.LinkState
}

// linkPage only looks. Mail scanners and previews open links too; what they fetch must not use a link up.
func (s *Server) linkPage(w http.ResponseWriter, r *http.Request, c *call) error {
	token := r.URL.Query().Get("token")
	if token == "" { // it may be behind the "#"
		s.render(w, c, http.StatusOK, "open", "link.title", openData{Action: "/sign-in/link/open", About: "open.link"})
		return nil
	}
	return s.showLink(w, r, c, token)
}

// openData is a page whose link holds a secret behind the "#". Browsers keep that part to themselves, so it gets into no
// log; a script sends it on.
type openData struct{ Action, About string }

func (s *Server) openLink(w http.ResponseWriter, r *http.Request, c *call) error {
	return s.showLink(w, r, c, r.PostFormValue("token"))
}

func (s *Server) showLink(w http.ResponseWriter, r *http.Request, c *call, token string) error {
	state, err := s.Auth.Inspect(r.Context(), token, s.cookie(r, browserCookie))
	if err != nil {
		return err
	}
	s.render(w, c, http.StatusOK, "link", "link.title", linkData{token, state})
	return nil
}

func (s *Server) confirmLink(w http.ResponseWriter, r *http.Request, c *call) error {
	token, browser := r.PostFormValue("token"), s.cookie(r, browserCookie)
	result, err := s.Auth.ByLink(r.Context(), c.origin, token, browser, clientHint(r), c.language)
	if errors.Is(err, auth.ErrInvalid) {
		s.signIns.Inc(r.Context(), "link", "refused")
		note(r, func(i *info) { i.code = "E_SIGN_IN_INVALID" })
		state, err := s.Auth.Inspect(r.Context(), token, browser)
		if err != nil {
			return err
		}
		s.render(w, c, http.StatusForbidden, "link", "link.title", linkData{token, state})
		return nil
	} else if err != nil {
		return err
	}
	return s.welcome(w, r, c, "link", result)
}

func (s *Server) signOut(w http.ResponseWriter, r *http.Request, c *call) error {
	if c.person != nil {
		if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error {
			return tx.RevokeSession(r.Context(), c.person.ID, c.session.ID)
		}); err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
	}
	s.setCookie(w, sessionCookie, "", 0)
	s.setCookie(w, inviteCookie, "", 0)
	return redirect(w, r, "/sign-in")
}

type requestData struct {
	Form    store.AccessRequest
	Done    bool
	Problem *Problem
}

func (s *Server) mayAsk() error {
	if s.Config.Registration != config.Request {
		return store.ErrNotFound
	}
	return nil
}

func (s *Server) requestPage(w http.ResponseWriter, r *http.Request, c *call) error {
	if err := s.mayAsk(); err != nil {
		return err
	}
	s.render(w, c, http.StatusOK, "request", "request.title", requestData{Form: store.AccessRequest{Email: s.typed(r)}, Done: r.URL.Query().Has("done")})
	return nil
}

func (s *Server) requestAccess(w http.ResponseWriter, r *http.Request, c *call) error {
	if err := s.mayAsk(); err != nil {
		return err
	}
	form := store.AccessRequest{Email: strings.TrimSpace(r.PostFormValue("email")), Name: line(r.PostFormValue("name"), 100),
		Company: line(r.PostFormValue("company"), 100), Message: clean(r.PostFormValue("message"), 1000), Locale: c.language}
	refuse := func(p *Problem) error {
		note(r, func(i *info) { i.code = p.Code })
		s.render(w, c, p.Status, "request", "request.title", requestData{Form: form, Problem: p})
		return nil
	}
	email, err := config.NormalizeEmail(form.Email)
	if err != nil {
		return refuse(&Problem{Status: http.StatusBadRequest, Code: "E_EMAIL"})
	}
	if form.Name == "" {
		return refuse(&Problem{Status: http.StatusBadRequest, Code: "E_NAME"})
	}
	stored := form
	stored.Email = email
	if err := s.Auth.AskForAccess(r.Context(), c.origin, stored); errors.Is(err, auth.ErrTooMany) {
		return refuse(&Problem{Status: http.StatusTooManyRequests, Code: "E_TOO_MANY_REQUESTS"})
	} else if err != nil {
		return err
	}
	return redirect(w, r, "/request-access?done")
}

func (s *Server) setLanguage(w http.ResponseWriter, r *http.Request, c *call) error {
	language := i18n.Known(r.PostFormValue("language"))
	http.SetCookie(w, &http.Cookie{Name: languageCookie, Value: language, Path: "/", MaxAge: 365 * 24 * 3600,
		Secure: s.Config.Secure(), HttpOnly: true, SameSite: http.SameSiteLaxMode})
	if c.person != nil {
		if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error {
			return tx.UpdateAccount(r.Context(), c.person.ID, c.person.Name, c.person.Company, language)
		}); err != nil {
			return err
		}
	}
	target := auth.LocalPath(r.PostFormValue("back"))
	if target == "" {
		target = "/sign-in"
	}
	return redirect(w, r, target)
}

// clean removes characters that nobody sees, except line breaks and tabs, and cuts at a number of characters. A text of
// nothing else is empty.
func clean(text string, limit int) string {
	const keep = "\n\t"
	text = visible.Text(strings.ReplaceAll(strings.ToValidUTF8(text, ""), string(unicode.ReplacementChar), ""), keep)
	if runes := []rune(text); len(runes) > limit {
		text = visible.Text(string(runes[:limit]), keep) // the cut may leave a joiner at the end
	}
	if !strings.ContainsFunc(text, func(r rune) bool { return !visible.Blank(r) }) {
		return ""
	}
	return strings.TrimSpace(text)
}

// line is a text without line breaks.
func line(text string, limit int) string {
	text = clean(strings.Join(strings.Fields(text), " "), len(text))
	return clean(strings.Join(strings.Fields(text), " "), limit) // again: there may have been something between two spaces
}

// clientHint names browser and system roughly, so that people recognise their own sessions. Nothing else of the
// header is kept.
func clientHint(r *http.Request) string {
	agent := r.UserAgent()
	find := func(names ...string) string {
		for i := 0; i < len(names); i += 2 {
			if strings.Contains(agent, names[i]) {
				return names[i+1]
			}
		}
		return ""
	}
	browser := find("Firefox/", "Firefox", "Edg/", "Edge", "OPR/", "Opera", "Chrome/", "Chrome", "Safari/", "Safari")
	system := find("Android", "Android", "iPhone", "iPhone", "iPad", "iPad", "Windows", "Windows", "Mac OS X", "macOS", "Linux", "Linux")
	return strings.Trim(browser+", "+system, ", ")
}

// Account ----------------------------------------------------------------------------------------------------------------

type accountData struct {
	Sessions []store.Session
	Current  string
	Saved    bool
	Unwanted bool           // no invitations by mail
	News     *store.Consent // in force
	AskNews  bool           // whether there are news at all, or a consent that can be withdrawn

	MCP         string // address for AI clients, empty when they are switched off
	Connections []connection
	Buildings   []store.Card
}

// connection is an AI client that a person has allowed something.
type connection struct {
	store.Grant
	Names []string // of its buildings
	One   bool     // it can only ever reach one
}

// Has tells whether a building is ticked.
func (c connection) Has(id string) bool { return slices.Contains(c.Grant.Buildings, id) }

func (s *Server) wantInvitations(w http.ResponseWriter, r *http.Request, c *call) error {
	if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error {
		return tx.WantInvitations(r.Context(), r.PostFormValue("wanted") == "yes")
	}); err != nil {
		return err
	}
	return redirect(w, r, "/account?saved")
}

func (s *Server) accountPage(w http.ResponseWriter, r *http.Request, c *call) error {
	data := accountData{Current: c.session.ID, Saved: r.URL.Query().Has("saved")}
	if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) (err error) {
		if data.Unwanted, err = tx.WantsNoInvitations(r.Context(), c.person.Email); err != nil {
			return err
		}
		consents, err := tx.Consents(r.Context())
		if err != nil {
			return err
		}
		if len(consents) > 0 && consents[0].WithdrawnAt == nil {
			data.News = &consents[0]
		}
		data.AskNews = s.askingForNews() || data.News != nil
		if data.Sessions, err = tx.Sessions(r.Context(), c.person.ID, auth.SessionIdle); err != nil || !s.Config.MCP {
			return err
		}
		data.MCP = s.resource("")
		if data.Buildings, err = tx.Buildings(r.Context()); err != nil {
			return err
		}
		grants, err := tx.Grants(r.Context())
		for _, g := range grants {
			connected := connection{Grant: g, One: g.Resource != data.MCP}
			for _, b := range data.Buildings {
				if connected.Has(b.ID) {
					connected.Names = append(connected.Names, b.Name)
				}
			}
			data.Connections = append(data.Connections, connected)
		}
		return err
	}); err != nil {
		return err
	}
	s.render(w, c, http.StatusOK, "account", "account.title", data)
	return nil
}

func (s *Server) updateAccount(w http.ResponseWriter, r *http.Request, c *call) error {
	if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error {
		return tx.UpdateAccount(r.Context(), c.person.ID, line(r.PostFormValue("name"), 100), line(r.PostFormValue("company"), 100),
			i18n.Known(r.PostFormValue("language")))
	}); err != nil {
		return err
	}
	return redirect(w, r, "/account?saved")
}

func (s *Server) revokeSession(w http.ResponseWriter, r *http.Request, c *call) error {
	id := r.PathValue("id")
	if !store.IsID(id) {
		return store.ErrNotFound
	}
	if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error {
		if err := tx.RevokeSession(r.Context(), c.person.ID, id); err != nil {
			return err
		}
		return tx.Audit(r.Context(), c.origin, "", "session.revoke", id, nil)
	}); err != nil {
		return err
	}
	return redirect(w, r, "/account")
}

func (s *Server) revokeOthers(w http.ResponseWriter, r *http.Request, c *call) error {
	if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error {
		// the step is always possible, so it must not fill the log when there is nothing to end
		if ended, err := tx.RevokeOtherSessions(r.Context(), c.person.ID, c.session.ID); err != nil || !ended {
			return err
		}
		return tx.Audit(r.Context(), c.origin, "", "session.revoke", "others", nil)
	}); err != nil {
		return err
	}
	return redirect(w, r, "/account")
}
