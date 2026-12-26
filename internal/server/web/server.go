// Package web answers HTTP requests: the pages for people and the JSON API below /api/v1.
package web

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/layer87-labs/nosquare/internal/server/auth"
	"github.com/layer87-labs/nosquare/internal/server/config"
	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/oauth"
	"github.com/layer87-labs/nosquare/internal/server/obs"
	"github.com/layer87-labs/nosquare/internal/server/product"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

const (
	formLimit = 32 << 10  // of forms and small JSON; anybody may keep hundreds of them open
	rowsLimit = 256 << 10 // of a list of measurements
)

// Server holds what the handlers need. All of it is safe for concurrent use.
type Server struct {
	Config  config.Config
	Store   *store.Store
	Auth    *auth.Service
	Pool    *survey.Pool
	Clients *oauth.Fetcher
	Viewer  []byte // the web component; empty when the binary was built without it
	Log     *slog.Logger
	Meter   obs.Meter
	Tracer  trace.Tracer // nil: requests have a trace id, and that is all

	handler   http.Handler
	limiter   *limiter
	tools     *limiter // AI clients by network
	views     *limiter // pictures of buildings for AI clients, by account
	mcpServer http.Handler
	schemas   *mcp.SchemaCache
	inputs    map[inputKey]*jsonschema.Schema
	toolCalls obs.Counter
	transfers *transfers
	pictures  *pictures
	visits    *transfers // the same for the examples, by network: visitors do not take the places of members
	duration  obs.Timer
	signIns   obs.Counter
	proxied   *atomic.Bool // whether a proxy seems to be in front that is not configured

	assets     map[string]asset
	assetPaths map[string]string
	examples   []*example
}

// call is one request after the common checks.
type call struct {
	person       *store.Person // nil when nobody is signed in
	session      store.Session
	actor        store.Actor
	origin       store.Origin
	language     string
	api          bool
	openRequests int             // for the menu of an administrator
	answer       []byte          // of the tool that has made the new version
	leftOut      *survey.LeftOut // files of the uploaded archive that are not kept
}

type handlerFunc func(w http.ResponseWriter, r *http.Request, c *call) error

// access says who may use a route.
type access int

const (
	public access = iota
	signedIn
	admin
)

type infoKey struct{}

// info carries what the handlers find out back to the log line of the request.
type info struct {
	actorKind, account, building, code string
	err                                error
}

// New builds the routes.
func New(s Server) *Server {
	s.limiter = newLimiter(s.Config.Limits.RequestsPerMinute)
	s.tools = newLimiter(10 * s.Config.Limits.RequestsPerMinute)
	s.views = newLimiterOf(picturesPerMinute, 5) // the house, its storeys and a room in one go
	s.schemas, s.inputs = mcp.NewSchemaCache(), inputSchemas()
	if s.Tracer == nil {
		s.Tracer = obs.Silent()
	}
	s.toolCalls = s.Meter.Counter("tool_calls", "call", "Calls of AI clients by tool and result.", "tool", "result")
	s.mcpServer = s.newMCP()
	s.transfers = newTransfers(s.Config.Limits.Transfers, s.Config.Limits.TransfersOwn, s.Config.Registration == config.Open)
	s.pictures = &pictures{}
	s.visits = newTransfers(4*s.transfers.limit, s.transfers.limit, false)
	s.Meter.Level("transfers", "{transfer}", "Uploads and downloads of buildings on their way.", s.transfers.running)
	s.duration = s.Meter.Timer("http.server.request.duration", "Duration of HTTP server requests.")
	s.signIns = s.Meter.Counter("sign_ins", "sign_in", "Sign-ins by way and result.", "way", "result")
	s.assets, s.assetPaths = loadAssets(s.Viewer)
	s.proxied = new(atomic.Bool)
	if s.Config.Examples {
		s.examples = loadExamples()
	}
	mux := http.NewServeMux()
	s.routes(mux)

	crossOrigin := http.NewCrossOriginProtection()
	// a proxy may pass on another Host header than the one people see; the configured address is the right one
	if err := crossOrigin.AddTrustedOrigin(s.Config.BaseURL.String()); err != nil {
		panic(err) // checked when the configuration was loaded
	}
	crossOrigin.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.fail(w, r, s.newCall(r), &Problem{Status: http.StatusForbidden, Code: "E_CROSS_SITE"})
	}))
	s.handler = s.observe(s.guard(crossOrigin.Handler(mux)))
	return &s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.handler.ServeHTTP(w, r) }

type recorder struct {
	http.ResponseWriter
	status int
}

func (r *recorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *recorder) Write(data []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(data)
}

func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// observe gives a request its trace id, survives panics and writes one log line without anything personal.
func (s *Server) observe(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		// always a trace of its own: a "traceparent" from outside is the word of a stranger and is not read
		ctx, span := s.Tracer.Start(r.Context(), method(r.Method), trace.WithNewRoot(), trace.WithSpanKind(trace.SpanKindServer))
		defer func() { span.End() }() // deferred directly, End would write the text of a panic into the span
		found := &info{actorKind: store.Anonymous.Kind()}
		r = r.WithContext(context.WithValue(ctx, infoKey{}, found))
		w.Header().Set("X-Trace-Id", obs.Trace(ctx))
		out := &recorder{ResponseWriter: w}
		defer func() {
			if p := recover(); p != nil {
				if p == http.ErrAbortHandler {
					s.logRequest(r, out.status, time.Since(start), found)
					panic(p)
				}
				// the value of a panic may hold content of a building, the stack does not
				s.Log.ErrorContext(r.Context(), "panic", "stack", string(debug.Stack()))
				if out.status == 0 {
					s.fail(out, r, s.newCall(r), errors.New("panic"))
				}
			}
			s.logRequest(r, out.status, time.Since(start), found)
		}()
		next.ServeHTTP(out, r)
	})
}

func (s *Server) logRequest(r *http.Request, status int, elapsed time.Duration, found *info) {
	route := r.Pattern
	if route == "" {
		route = "none"
	}
	s.measure(r, status, elapsed, found)
	attrs := []any{"route", route, "method", method(r.Method), "status", status, "duration_ms", elapsed.Milliseconds(),
		"actor_kind", found.actorKind}
	for _, pair := range [][2]string{{"account_id", found.account}, {"building_id", found.building}, {"code", found.code}} {
		if pair[1] != "" {
			attrs = append(attrs, pair[0], pair[1])
		}
	}
	level := slog.LevelInfo
	if status == http.StatusServiceUnavailable {
		level = slog.LevelWarn
	} else if status >= 500 {
		level = slog.LevelError
		if found.err != nil {
			attrs = append(attrs, "error", found.err)
		}
	} else if status == http.StatusOK && found.err != nil { // cut off in the middle
		level = slog.LevelWarn
		attrs = append(attrs, "error", found.err)
	}
	s.Log.Log(r.Context(), level, "request", attrs...)
}

// measure says the same to the collector, and less: whom and which building only the log knows. The path is left out although
// the conventions ask for it, because ids and secrets stand in paths; the route tells enough.
func (s *Server) measure(r *http.Request, status int, elapsed time.Duration, found *info) {
	method := method(r.Method)
	if method == "other" {
		method = "_OTHER"
	}
	attributes := []attribute.KeyValue{attribute.String("http.request.method", method), attribute.String("url.scheme", s.Config.BaseURL.Scheme)}
	if status != 0 {
		attributes = append(attributes, attribute.Int("http.response.status_code", status))
	}
	if status >= 500 {
		attributes = append(attributes, attribute.String("error.type", strconv.Itoa(status)))
	}
	span := trace.SpanFromContext(r.Context())
	if start := strings.Index(r.Pattern, "/"); start >= 0 { // the pattern begins with the method
		attributes = append(attributes, attribute.String("http.route", r.Pattern[start:]))
		span.SetName(method + " " + r.Pattern[start:])
	}
	s.duration.Observe(r.Context(), elapsed, attributes...)
	span.SetAttributes(attributes...)
	if found.code != "" {
		span.SetAttributes(attribute.String(product.MetricPrefix+"code", found.code))
	}
	if status >= 500 {
		span.SetStatus(codes.Error, "")
	}
}

// method keeps made-up methods out of the log.
func method(m string) string {
	switch m {
	case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS":
		return m
	}
	return "other"
}

const contentPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; " +
	"form-action 'self'; base-uri 'none'; frame-ancestors 'none'"

// guard sets the headers of every response and refuses what is too much or comes from another site.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentPolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		// not no-referrer: with it browsers send "Origin: null" with forms, and the origin is part of the protection
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), geolocation=(), microphone=()")
		if strings.HasPrefix(r.URL.Path, "/oauth/") || strings.HasPrefix(r.URL.Path, "/sign-in") {
			h.Set("Cross-Origin-Opener-Policy", "unsafe-none") // AI clients open these in a window and wait for it
		} else {
			h.Set("Cross-Origin-Opener-Policy", "same-origin")
		}
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Cache-Control", "private, no-store")
		if s.Config.BaseURL.Scheme == "https" {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		s.noticeProxy(r)
		if !s.isAsset(r.URL.Path) && !isMCP(r.URL.Path) && !s.limiter.allow(s.network(r), time.Now()) {
			h.Set("Retry-After", "30")
			s.fail(w, r, s.newCall(r), &Problem{Status: http.StatusTooManyRequests, Code: "E_RATE"})
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" && !s.sameOrigin(r) {
			s.fail(w, r, s.newCall(r), &Problem{Status: http.StatusForbidden, Code: "E_CROSS_SITE"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// isMCP tells the endpoint for AI clients, which has limits of its own.
func isMCP(path string) bool {
	return path == product.MCPPath || strings.HasPrefix(path, product.MCPPath+"/")
}

// sameOrigin refuses what the standard library would let pass. SameSite cookies are no protection from another host of the
// same domain, so the origin has to be right.
func (s *Server) sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		// Browsers name the origin of every request that changes something. One with cookies but without an origin is no
		// browser we know.
		return r.Header.Get("Cookie") == "" || r.Header.Get("Sec-Fetch-Site") != ""
	}
	// the standard library compares hosts only, so http would do for https
	return s.Config.BaseURL.Scheme != "https" || origin == s.Config.BaseURL.String()
}

// address returns the address of the client. Only configured proxies may name another one.
func (s *Server) address(r *http.Request) netip.Addr {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0 && s.trusted(addr.Unmap()); i-- {
		hop, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			break
		}
		addr = hop
	}
	return addr.Unmap()
}

func (s *Server) trusted(addr netip.Addr) bool {
	for _, network := range s.Config.TrustedProxies {
		if network.Contains(addr) {
			return true
		}
	}
	return false
}

// noticeProxy says once that visitors come through a proxy nobody has configured. Their headers are not believed, so all
// of them share one limit.
func (s *Server) noticeProxy(r *http.Request) {
	if s.proxied.Load() || r.Header.Get("X-Forwarded-For") == "" && r.Header.Get("Forwarded") == "" {
		return
	}
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err == nil && !s.trusted(peer.Addr().Unmap()) && s.proxied.CompareAndSwap(false, true) {
		s.Log.WarnContext(r.Context(), "requests come through a proxy that NOSQUARE_TRUSTED_PROXIES does not name, or somebody sends its header; behind such a proxy all visitors share one limit",
			"code", "W_UNTRUSTED_PROXY")
	}
}

// network is the shortened address: enough to limit abuse, too little to identify somebody.
func (s *Server) network(r *http.Request) string {
	addr := s.address(r)
	bits := 24
	if addr.Is6() {
		bits = 56
	}
	prefix, err := addr.WithZone("").Prefix(bits)
	if err != nil {
		return "unknown"
	}
	return prefix.String()
}

func (s *Server) newCall(r *http.Request) *call {
	c := &call{actor: store.Anonymous, api: strings.HasPrefix(r.URL.Path, "/api/"),
		origin: store.Origin{TraceID: obs.Trace(r.Context()), Network: s.network(r)}}
	if cookie, err := r.Cookie(languageCookie); err == nil {
		c.language = i18n.Known(cookie.Value)
	} else {
		c.language = i18n.Match(r.Header.Get("Accept-Language"))
	}
	return c
}

// handle wraps a handler with everything that depends on who is asking.
func (s *Server) handle(needs access, limit int64, fn handlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c := s.newCall(r)
		if err := s.identify(r, c); err != nil {
			s.fail(w, r, c, err)
			return
		}
		switch {
		case needs != public && c.person == nil:
			if !c.api && r.Method == "GET" {
				http.Redirect(w, r, signInPath(r.URL.RequestURI()), http.StatusSeeOther)
				return
			}
			s.fail(w, r, c, &Problem{Status: http.StatusUnauthorized, Code: "E_SIGN_IN"})
			return
		case needs == admin && !c.person.IsAdmin:
			s.fail(w, r, c, store.ErrNotFound)
			return
		}
		if c.person != nil {
			r = s.marked(r, c.person)
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		if err := fn(w, r, c); err != nil {
			s.fail(w, r, c, err)
		}
	}
}

func (s *Server) identify(r *http.Request, c *call) error {
	secret := s.cookie(r, sessionCookie)
	if secret == "" {
		return nil
	}
	session, person, err := s.Auth.Session(r.Context(), secret)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	} else if err != nil {
		return err
	}
	// the flag in the database follows the configuration; an address taken out of it counts at once, even if that failed
	person.IsAdmin = person.IsAdmin && slices.Contains(s.Config.AdminEmails, person.Email)
	c.session, c.person, c.actor, c.language = session, &person, store.Account(person.ID), i18n.Known(person.Locale)
	if found, ok := r.Context().Value(infoKey{}).(*info); ok {
		found.actorKind, found.account = c.actor.Kind(), person.ID
	}
	if person.IsAdmin && !c.api && r.Method == "GET" && s.Config.Registration != config.Open {
		return s.Store.As(r.Context(), c.actor, func(tx *store.Tx) (err error) {
			c.openRequests, err = tx.OpenRequests(r.Context())
			return err
		})
	}
	return nil
}

// Cookies ---------------------------------------------------------------------------------------------------------------

const (
	sessionCookie  = "session"
	browserCookie  = "signin"
	addressCookie  = "address"    // that was typed in, for the page about the code
	inviteCookie   = "invitation" // the secret of the link that was opened
	knownCookie    = "known"      // tells that somebody has signed in here before
	languageCookie = product.Name + "-language"
)

// cookieName adds the prefix that keeps other hosts of the same domain from setting the cookie. It needs TLS.
func (s *Server) cookieName(name string) string {
	if s.Config.Secure() {
		return "__Host-" + name
	}
	return product.Name + "-" + name
}

// setCookie stores a secret in the browser; an empty value deletes it.
func (s *Server) setCookie(w http.ResponseWriter, name, value string, valid time.Duration) {
	c := &http.Cookie{Name: s.cookieName(name), Value: value, Path: "/", Secure: s.Config.Secure(), HttpOnly: true,
		SameSite: http.SameSiteLaxMode, MaxAge: int(valid / time.Second)}
	if value == "" {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}

func (s *Server) cookie(r *http.Request, name string) string {
	if c, err := r.Cookie(s.cookieName(name)); err == nil {
		return c.Value
	}
	return ""
}
