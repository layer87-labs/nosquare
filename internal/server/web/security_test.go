package web_test

// Cases found by a security review. Each one failed before it was fixed, or guards a protection no other test did.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/internal/server/auth"
	"github.com/layer87-labs/nosquare/internal/server/config"
	"github.com/layer87-labs/nosquare/internal/server/jobs"
	"github.com/layer87-labs/nosquare/internal/server/mail"
	"github.com/layer87-labs/nosquare/internal/server/obs"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/testdb"
	"github.com/layer87-labs/nosquare/internal/server/web"
)

func (b *browser) from(ip, method, path, form string, header ...string) answer {
	r, _ := http.NewRequest(method, b.i.URL+path, strings.NewReader(form))
	r.Header.Set("X-Forwarded-For", ip)
	if method == "POST" {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", b.i.URL)
	}
	for n := 0; n+1 < len(header); n += 2 {
		r.Header.Set(header[n], header[n+1])
	}
	return b.do(r)
}

func proxied(c *config.Config) {
	c.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}
}

// a stranger in another network keeps somebody else from signing in.
func TestAddressIsNotLockedForADay(t *testing.T) {
	i := start(t, proxied)
	for range 3 {
		i.browser().from("198.51.100.7", "POST", "/sign-in", "email=admin@example.org")
	}
	if a := i.browser().from("203.0.113.9", "POST", "/sign-in", "email=admin@example.org"); a.Status != 303 {
		t.Errorf("15 minutes: the real person in another network gets %d", a.Status)
	}
	// the same for a day: ten requests, one network, within its hourly limit
	i = start(t, proxied)
	for n := range 10 {
		if a := i.browser().from("198.51.100.7", "POST", "/sign-in", "email=admin@example.org"); a.Status != 303 {
			t.Fatalf("attacker's request %d: %d", n, a.Status)
		}
		ownerExec(i, `update rate_events set at = at - interval '5 minutes 5 seconds'`)
	}
	ownerExec(i, `update rate_events set at = at - interval '20 hours'`)
	if a := i.browser().from("203.0.113.9", "POST", "/sign-in", "email=admin@example.org"); a.Status != 303 {
		t.Errorf("20 hours later: the real person in another network gets %d", a.Status)
	}
}

func ownerExec(i *instance, sql string) {
	i.t.Helper()
	i.count(`with x as (` + sql + ` returning 1) select count(*) from x`)
}

// everything below /assets/ skips the limiter, but what is no asset reaches the database.
func TestMadeUpAssetsCountForTheLimit(t *testing.T) {
	i := start(t, func(c *config.Config) { c.Limits.RequestsPerMinute = 60 })
	refused, database := 0, 0
	b := i.browser()
	i.Store.Close() // now every request that asks the database is a visible failure
	for range 200 {
		r, _ := http.NewRequest("GET", i.URL+"/assets/x/y", nil)
		r.Header.Set("Cookie", "__Host-session=x")
		if a := b.do(r); a.Status == 429 {
			refused++
		}
	}
	database = strings.Count(i.Log.String(), `closed pool`)
	t.Logf("%d of 200 refused, log mentions database %d times", refused, database)
	if refused == 0 {
		t.Error("200 requests at a limit of 60 a minute, none refused")
	}
}

// proves that identify runs for such a path: last_used_at of a session moves.
func TestMadeUpAssetsDoNotAskTheDatabase(t *testing.T) {
	i := start(t)
	b := i.signIn("admin@example.org")
	ownerExec(i, `update sessions set last_used_at = now() - interval '1 hour'`)
	b.get("/assets/x/y")
	if n := i.count(`select count(*) from sessions where last_used_at > now() - interval '1 minute'`); n != 0 {
		t.Error("a request below /assets/ ran the session lookup and an update")
	}
}

// the outbox sends one mail after the other, so the delay of one's own mail tells whether the address before it
// has an account.
type slowRelay struct {
	mail  chan mail.Message
	delay time.Duration
}

func (r slowRelay) Send(_ context.Context, m mail.Message) error {
	time.Sleep(r.delay)
	r.mail <- m
	return nil
}

func TestQueueDoesNotTellWhoHasAnAccount(t *testing.T) {
	db := testdb.New(t)
	c := config.Config{BaseURL: &url.URL{Scheme: "http", Host: "localhost"}, Registration: config.Request, Limits: config.DefaultLimits}
	service := &auth.Service{Store: db.Store, Config: c, Rates: auth.Rates{MailsPerAddress: 1000, MailsPerAddressDay: 1000, MailsPerAddressTotal: 1000, MailsPerNetwork: 1000, AsksPerNetwork: 1000, MailsPerNetworkDay: 1000, MailsPerAreaDay: 1000}}
	sent := make(chan mail.Message, 100)
	outbox := jobs.NewOutbox(jobs.Outbox{Store: db.Store, Sender: slowRelay{sent, 200 * time.Millisecond}, Standing: service.Standing,
		PerDay: 1000, Parallel: 8, Hold: 250 * time.Millisecond, Log: obs.NewLogger(&safeBuffer{}), Mails: obs.Meter{}.Counter("m", "mail", "", "kind", "result")})
	service.Kick = outbox.Kick
	for _, email := range []string{"victim@example.org", "attacker@example.org"} {
		if err := db.Store.As(t.Context(), store.Auth, func(tx *store.Tx) error {
			_, err := tx.EnsureAccount(t.Context(), email, "", "", "en", nil)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); outbox.Run(ctx) }()
	defer func() { cancel(); <-done }()
	probe := func(email string) time.Duration {
		for range 2 {
			if _, _, err := service.RequestLink(ctx, store.Origin{Network: "n"}, email, "en", "", ""); err != nil {
				t.Fatal(err)
			}
		}
		begin := time.Now()
		if _, _, err := service.RequestLink(ctx, store.Origin{Network: "n"}, "attacker@example.org", "en", "", ""); err != nil {
			t.Fatal(err)
		}
		for m := range sent {
			if m.To == "attacker@example.org" {
				break
			}
		}
		return time.Since(begin)
	}
	least := time.Hour
	for range 3 { // a mail that waits for another one does so every time, a busy machine does not
		known, unknown := probe("victim@example.org"), probe("nobody@example.org")
		t.Logf("own mail after: known address %v, unknown address %v", known, unknown)
		least = min(least, known-unknown)
	}
	if least > 150*time.Millisecond {
		t.Error("the arrival of the own mail tells that the address has an account")
	}
}

// A proxy nobody has configured is not believed, but the log and the page of the administrators say so once.
func TestUnknownProxyIsReported(t *testing.T) {
	i := start(t)
	b := i.signIn("admin@example.org")
	if strings.Contains(b.get("/admin").Body, "W_UNTRUSTED_PROXY") {
		t.Error("reported without a proxy")
	}
	for range 3 {
		i.browser().from("198.51.100.7", "GET", "/sign-in", "")
	}
	if n := strings.Count(i.Log.String(), `"W_UNTRUSTED_PROXY"`); n != 1 {
		t.Errorf("%d lines in the log, want 1", n)
	}
	if !strings.Contains(b.get("/admin").Body, "W_UNTRUSTED_PROXY") {
		t.Error("the administrators do not learn of it")
	}
	i = start(t, proxied)
	i.browser().from("198.51.100.7", "GET", "/sign-in", "")
	if strings.Contains(i.Log.String(), "W_UNTRUSTED_PROXY") {
		t.Error("reported although it is configured")
	}
}

// invalid UTF-8 in "next" is a 500.
func TestInvalidUTF8IsNoServerError(t *testing.T) {
	i := start(t)
	if a := i.browser().from("", "POST", "/sign-in", "email=admin@example.org&next=%2F%FF"); a.Status != 303 {
		t.Errorf("status %d", a.Status)
	}
}

// signing in again leaves the old session of the same browser alive.
func TestNewSignInEndsTheOldSession(t *testing.T) {
	i := start(t)
	b := i.signIn("admin@example.org")
	b.post("/sign-in", "email", "admin@example.org")
	b.post("/sign-in/link", "token", token(i.signInMail()))
	if n := i.count(`select count(*) from sessions where revoked_at is null`); n != 1 {
		t.Errorf("%d sessions for one browser", n)
	}
}

// no address from the configuration, but still an administrator when the one attempt at start fails.
func TestAddressTakenOutOfTheConfigurationIsNoAdmin(t *testing.T) {
	i := start(t)
	b := i.signIn("admin@example.org")
	// the same database, a server whose configuration no longer names the address; sync_admins has not run (it runs once)
	c := config.Config{BaseURL: &url.URL{Scheme: "http", Host: "localhost"}, Registration: config.Request, Limits: config.DefaultLimits}
	site := web.New(web.Server{Config: c, Store: i.Store, Log: obs.NewLogger(i.Log),
		Auth: &auth.Service{Store: i.Store, Config: c, Rates: auth.RatesOf(c.Limits), Kick: func() {}}})
	r := httptest.NewRequest("GET", "/admin", nil)
	u, _ := url.Parse(i.URL)
	for _, cookie := range b.Jar.Cookies(u) {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	site.ServeHTTP(w, r)
	if w.Code != 404 {
		t.Errorf("GET /admin: %d", w.Code)
	}
}

// sign-in by a link from the console is not told apart in the audit log.
func TestConsoleSignInInTheAuditLog(t *testing.T) {
	i := start(t)
	i.account("person@example.org")
	link, err := i.auth.ConsoleLink(t.Context(), "person@example.org")
	if err != nil {
		t.Fatal(err)
	}
	_, secret, _ := strings.Cut(link, "#")
	if a := i.browser().post("/sign-in/link", "token", secret); a.Status != 303 {
		t.Fatal(a.Status)
	}
	if n := i.count(`select count(*) from audit_log where action || target || details::text ilike '%console%'`); n == 0 {
		t.Error("nothing says that the operator signed in as this person")
	}
}

func parallel(n int, f func(int)) {
	var wg sync.WaitGroup
	gate := make(chan struct{})
	for k := range n {
		wg.Go(func() { <-gate; f(k) })
	}
	close(gate)
	wg.Wait()
}

func TestSingleUseInParallel(t *testing.T) {
	i := start(t)
	for round := range 3 {
		browser, _, err := i.auth.RequestLink(t.Context(), store.Origin{}, "admin@example.org", "en", "", "")
		if err != nil {
			t.Fatal(err)
		}
		m := i.nextMail()
		code := codePattern.FindString(m.Body)
		var mu sync.Mutex
		ok := 0
		parallel(20, func(k int) {
			var err error
			if k%2 == 0 {
				_, err = i.auth.ByLink(context.Background(), store.Origin{}, token(m), browser, "", "en")
			} else {
				_, err = i.auth.ByCode(context.Background(), store.Origin{}, code, browser, "", "en")
			}
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				ok++
			} else if !errors.Is(err, auth.ErrInvalid) {
				t.Error(err)
			}
		})
		if ok != 1 {
			t.Errorf("round %d: %d sessions from one mail", round, ok)
		}
	}
}

func TestParallelCodeAttemptsAreCounted(t *testing.T) {
	i := start(t)
	browser, _, err := i.auth.RequestLink(t.Context(), store.Origin{}, "admin@example.org", "en", "", "")
	if err != nil {
		t.Fatal(err)
	}
	m := i.nextMail()
	parallel(40, func(int) { _, _ = i.auth.ByCode(context.Background(), store.Origin{}, "AAAAAAAA", browser, "", "en") })
	if n := i.count(`select max(attempts) from login_tokens`); n != 5 {
		t.Errorf("%d attempts counted", n)
	}
	if _, err := i.auth.ByCode(t.Context(), store.Origin{}, codePattern.FindString(m.Body), browser, "", "en"); !errors.Is(err, auth.ErrInvalid) {
		t.Errorf("the right code still works: %v", err)
	}
}

func TestHostHeaderAndForgedForward(t *testing.T) {
	i := start(t)
	r, _ := http.NewRequest("POST", i.URL+"/sign-in", strings.NewReader("email=admin@example.org"))
	r.Host = "evil.example"
	r.Header.Set("X-Forwarded-Host", "evil.example")
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", i.URL)
	i.browser().do(r)
	if m := i.nextMail(); strings.Contains(m.Body+m.Subject, "evil") {
		t.Error("host header in the mail")
	}
	// a trusted proxy appends the real address; what the client wrote before it does not count
	i = start(t, proxied)
	for n := range 11 {
		a := i.browser().from(fmt.Sprintf("10.9.%d.1, 198.51.100.7", n), "POST", "/sign-in", fmt.Sprintf("email=x%d@example.org", n))
		if n == 10 && a.Location != "/sign-in/code?crowded=1" {
			t.Errorf("forged addresses get around the limit: %s", a.Location)
		}
	}
}

func TestPagesWhenTheDatabaseIsGone(t *testing.T) {
	i := start(t)
	b := i.signIn("admin@example.org")
	i.Store.Close()
	for _, path := range []string{"/account", "/admin", "/nothing"} {
		a := b.get(path)
		if strings.Contains(a.Body, "pool") || strings.Contains(a.Body, "postgres") || a.Status == 200 {
			t.Errorf("%s: %d", path, a.Status)
		}
	}
}

// Fails when FindSession ignores the end and the idle time.
func TestSessionsEnd(t *testing.T) {
	for name, sql := range map[string]string{
		"idle":     `update sessions set last_used_at = now() - interval '31 days'`,
		"absolute": `update sessions set expires_at = now() - interval '1 minute'`,
	} {
		i := start(t)
		b := i.signIn("admin@example.org")
		ownerExec(i, sql)
		if b.signedIn() {
			t.Errorf("%s: still signed in", name)
		}
	}
}

// Fails when every peer is believed.
func TestForwardedHeaderFromAStranger(t *testing.T) {
	i := start(t) // no proxy configured
	last := ""
	for n := range 11 {
		last = i.browser().from(fmt.Sprintf("10.9.%d.1", n), "POST", "/sign-in", fmt.Sprintf("email=x%d@example.org", n)).Location
	}
	if last != "/sign-in/code?crowded=1" {
		t.Errorf("made-up X-Forwarded-For gets around the limit: %s", last)
	}
}
