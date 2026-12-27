package web_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/layer87-labs/nosquare/internal/server/auth"
	"github.com/layer87-labs/nosquare/internal/server/config"
	"github.com/layer87-labs/nosquare/internal/server/jobs"
	"github.com/layer87-labs/nosquare/internal/server/mail"
	"github.com/layer87-labs/nosquare/internal/server/oauth"
	"github.com/layer87-labs/nosquare/internal/server/obs"
	"github.com/layer87-labs/nosquare/internal/server/obs/obstest"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
	"github.com/layer87-labs/nosquare/internal/server/survey/program"
	"github.com/layer87-labs/nosquare/internal/server/testdb"
	"github.com/layer87-labs/nosquare/internal/server/web"
)

// panicked is what a pool writes into the log when a computation has caught a panic.
const panicked = "panic in a computation"

// instance is a whole server on a real database; only the mail relay is replaced.
type instance struct {
	*testdb.DB
	t    testing.TB
	URL  string
	Log  *safeBuffer
	mail chan mail.Message
	auth *auth.Service
	seen *obstest.Collector

	clients  *oauth.Fetcher
	messages *jobs.Messages // moves on with Step only
}

type safeBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *safeBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

type relay chan mail.Message

func (r relay) Send(_ context.Context, m mail.Message) error { r <- m; return nil }

func start(t testing.TB, change ...func(*config.Config)) *instance {
	t.Helper()
	db := testdb.New(t)
	i := &instance{DB: db, t: t, Log: &safeBuffer{}, mail: make(chan mail.Message, 1000)}
	server := httptest.NewUnstartedServer(nil)
	base, err := url.Parse("http://" + server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	c := config.Config{BaseURL: base, InstanceName: "Test", Registration: config.Request, AdminEmails: []string{"admin@example.org"},
		MCP: true, Limits: config.DefaultLimits, SMTP: config.SMTP{Host: "relay"}}
	c.Limits.RequestsPerMinute = 1_000_000
	for _, f := range change {
		f(&c)
	}
	i.seen, i.clients = obstest.New(t), oauth.NewFetcher()
	log := obs.NewLogger(i.Log)
	i.auth = &auth.Service{Store: db.Store, Config: c, Rates: auth.RatesOf(c.Limits)}
	outbox := jobs.NewOutbox(jobs.Outbox{Store: db.Store, Sender: relay(i.mail), Standing: i.auth.Standing, PerDay: c.Limits.MailsPerDay,
		Log: log, Mails: i.seen.Meter.Counter("mails", "mail", "", "kind", "result")})
	i.auth.Kick = outbox.Kick
	i.messages = &jobs.Messages{Store: db.Store, Config: &i.auth.Config, Outbox: outbox, Log: log}
	limits := survey.LimitsOf(c.Limits)
	limits.Program = program.Path
	pool := survey.NewPool(limits, log, i.seen.Meter)
	server.Config.Handler = web.New(web.Server{Config: c, Viewer: []byte("export {}"), Store: db.Store, Auth: i.auth, Pool: pool, Clients: i.clients, Log: log, Meter: i.seen.Meter, Tracer: i.seen.Tracer})
	server.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, 0)
	if c.Limits.Stall < time.Second { // tests with slow clients: the kernel must not take a whole file off the server
		server.Config.ConnState = func(conn net.Conn, state http.ConnState) {
			if state == http.StateNew {
				_ = conn.(*net.TCPConn).SetWriteBuffer(4096)
			}
		}
	}
	server.Start()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); outbox.Run(ctx) }()
	t.Cleanup(func() { server.Close(); cancel(); <-done })
	t.Cleanup(func() { // the answer looks fine when a panic cost only a part of a building
		if log := i.Log.String(); strings.Contains(log, panicked) {
			t.Errorf("a panic was caught: %.4000s", log[strings.Index(log, panicked):])
		}
	})
	i.URL = server.URL
	return i
}

func (i *instance) metrics() string { return i.seen.Metrics() }

func (i *instance) count(sql string, args ...any) (n int) {
	i.t.Helper()
	conn, err := pgx.Connect(context.Background(), i.OwnerURL)
	if err != nil {
		i.t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	if err := conn.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		i.t.Fatal(err)
	}
	return n
}

// settled waits until the outbox has decided about every mail.
func (i *instance) settled() {
	i.t.Helper()
	for range 200 {
		if i.count(`select count(*) from mail_outbox where done_at is null`) == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	i.t.Fatal("mails are still waiting")
}

func (i *instance) nextMail() mail.Message {
	i.t.Helper()
	select {
	case m := <-i.mail:
		return m
	case <-time.After(5 * time.Second):
		i.t.Fatal("no mail")
		return mail.Message{}
	}
}

// browser keeps cookies and does not follow redirects.
type browser struct {
	*http.Client
	i *instance
}

func (i *instance) browser() *browser {
	jar, _ := cookiejar.New(nil) // never fails
	return &browser{&http.Client{Jar: secureJar{jar}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, i}
}

// secureJar treats http://127.0.0.1 like browsers do: as a safe place for Secure cookies.
type secureJar struct{ *cookiejar.Jar }

func safe(u *url.URL) *url.URL { c := *u; c.Scheme = "https"; return &c }

func (j secureJar) SetCookies(u *url.URL, c []*http.Cookie) { j.Jar.SetCookies(safe(u), c) }
func (j secureJar) Cookies(u *url.URL) []*http.Cookie       { return j.Jar.Cookies(safe(u)) }

type answer struct {
	Status   int
	Body     string
	Location string
	Header   http.Header
}

func (b *browser) do(r *http.Request) answer {
	b.i.t.Helper()
	response, err := b.Do(r)
	if err != nil {
		b.i.t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		b.i.t.Fatal(err)
	}
	return answer{response.StatusCode, string(body), response.Header.Get("Location"), response.Header}
}

func (b *browser) get(path string) answer {
	r, _ := http.NewRequest("GET", b.i.URL+path, nil)
	return b.do(r)
}

func (b *browser) post(path string, form ...string) answer {
	values := url.Values{}
	for n := 0; n+1 < len(form); n += 2 {
		values.Set(form[n], form[n+1])
	}
	return b.postForm(path, values)
}

// postForm sends fields of which some come more than once.
func (b *browser) postForm(path string, values url.Values) answer {
	r, _ := http.NewRequest("POST", b.i.URL+path, strings.NewReader(values.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", b.i.URL)
	return b.do(r)
}

var (
	linkPattern  = regexp.MustCompile(`/sign-in/link(?:\?token=|#)(\S+)`)
	codePattern  = regexp.MustCompile(`(?:^|\s)([A-Z2-9]{4}-[A-Z2-9]{4})(?:\s|$)`)
	tracePattern = regexp.MustCompile(`[0-9a-f]{32}`)
)

func token(m mail.Message) string { return linkPattern.FindStringSubmatch(m.Body)[1] }

// codeOf reads the code that stands alone. The secret in the link before it can look like one in the middle.
func codeOf(m mail.Message) string { return codePattern.FindStringSubmatch(m.Body)[1] }

func TestTheCodeOfAMailIsNoPieceOfItsLink(t *testing.T) {
	text := "Click the button.\nhttps://nosquare.example/sign-in/link#q7ABCD-EFGHx_Zk\n\nOr type in this code there: %s\n\nLink and code work once.\n"
	for _, want := range []string{"JKLM-2345", "WXYZ-6789"} {
		if got := codeOf(mail.Message{Body: fmt.Sprintf(text, want)}); got != want {
			t.Errorf("%s, want %s", got, want)
		}
	}
}

// signInMail is the next mail with a sign-in link; a notice about an accepted invitation can be in front of it.
func (i *instance) signInMail() mail.Message {
	i.t.Helper()
	m := i.nextMail()
	for !linkPattern.MatchString(m.Body) {
		m = i.nextMail()
	}
	return m
}

// signIn goes through the mail and returns a signed-in browser. The address needs an account or has to be an admin.
func (i *instance) signIn(email string) *browser {
	i.t.Helper()
	b := i.browser()
	if a := b.post("/sign-in", "email", email); a.Location != "/sign-in/code" {
		i.t.Fatalf("asking for a link: %d %s", a.Status, a.Body)
	}
	if a := b.post("/sign-in/link", "token", token(i.signInMail())); a.Status != http.StatusSeeOther {
		i.t.Fatalf("using the link: %d %s", a.Status, a.Body)
	}
	return b
}

func (i *instance) account(email string) string {
	i.t.Helper()
	var p store.Person
	if err := i.Store.As(context.Background(), store.Auth, func(tx *store.Tx) (err error) {
		p, err = tx.EnsureAccount(context.Background(), email, "", "", "en", nil)
		return err
	}); err != nil {
		i.t.Fatal(err)
	}
	return p.ID
}

func (b *browser) signedIn() bool { return b.get("/account").Status == http.StatusOK }

// The administrators hear of new requests once a day at most, and not again of the same ones.
func TestNoticeOfRequests(t *testing.T) {
	i := start(t)
	tell := func(mails int) {
		t.Helper()
		if err := i.auth.TellAdministrators(t.Context()); err != nil {
			t.Fatal(err)
		}
		i.settled()
		if len(i.mail) != mails {
			t.Fatalf("%d mails instead of %d", len(i.mail), mails)
		}
	}
	tell(0)
	i.browser().post("/request-access", "email", "ada@example.org", "name", "Ada")
	tell(1)
	if m := i.nextMail(); m.To != "admin@example.org" || !strings.Contains(m.Body, i.URL+"/admin") || strings.Contains(m.Subject+m.Body, "Ada") {
		t.Errorf("mail to %s: %s", m.To, m.Body)
	}
	i.browser().post("/request-access", "email", "grace@example.org", "name", "Grace")
	tell(0)
	ownerExec(i, `update rate_events set at = at - interval '23 hours 45 minutes'`)
	ownerExec(i, `update access_requests set created_at = created_at - interval '23 hours 45 minutes'`)
	tell(1) // of the second one, which came after the first mail
	i.nextMail()
	ownerExec(i, `update rate_events set at = at - interval '23 hours 45 minutes'`)
	tell(0)

	// a request that began before the mail and was stored after it
	i.browser().post("/request-access", "email", "mary@example.org", "name", "Mary")
	if err := i.Store.As(t.Context(), store.Anonymous, func(tx *store.Tx) error {
		tell(1)
		i.nextMail()
		return tx.AskForAccess(t.Context(), store.AccessRequest{Email: "edith@example.org", Name: "Edith", Locale: "en"})
	}); err != nil {
		t.Fatal(err)
	}
	tell(0)
	ownerExec(i, `update rate_events set at = at - interval '23 hours 45 minutes'`)
	ownerExec(i, `update access_requests set created_at = created_at - interval '23 hours 45 minutes'`)
	tell(1)
}

func TestRequestApproveSignIn(t *testing.T) {
	i := start(t)
	guest := i.browser()
	if a := guest.post("/request-access", "email", "Ada@Example.org", "name", "Ada", "message", "My <b>house</b>"); a.Location != "/request-access?done" {
		t.Fatalf("request: %d %s", a.Status, a.Body)
	}
	if guest.post("/sign-in", "email", "ada@example.org"); len(i.mail) != 0 {
		t.Error("a mail before the approval")
	}
	i.settled()

	boss := i.signIn("admin@example.org")
	page := boss.get("/admin").Body
	if !strings.Contains(page, "My &lt;b&gt;house&lt;/b&gt;") {
		t.Error("the message is not shown as text")
	}
	id := regexp.MustCompile(`/admin/requests/([0-9a-f-]{36})`).FindStringSubmatch(page)[1]
	if a := boss.post("/admin/requests/"+id, "decision", "approve"); a.Location != "/admin" {
		t.Fatalf("approve: %d %s", a.Status, a.Body)
	}
	if m := i.nextMail(); m.To != "ada@example.org" || m.Subject != "Your access to Test" {
		t.Errorf("mail to %s: %s", m.To, m.Subject)
	}
	ada := i.signIn("ada@example.org")
	if a := ada.get("/account"); a.Status != 200 || !strings.Contains(a.Body, `value="Ada"`) {
		t.Errorf("account page: %d", a.Status)
	}
	if a := ada.get("/admin"); a.Status != 404 {
		t.Errorf("admin page for an ordinary account: %d", a.Status)
	}
	if a := ada.post("/admin/requests/"+id, "decision", "approve"); a.Status != 404 {
		t.Errorf("admin action by an ordinary account: %d", a.Status)
	}
	ada.post("/sign-out")
	if ada.signedIn() {
		t.Error("still signed in after signing out")
	}
}

// Threat: a mail scanner or preview uses up the link.
func TestScannerDoesNotUseUpTheLink(t *testing.T) {
	i := start(t)
	person := i.browser()
	person.post("/sign-in", "email", "admin@example.org")
	link := token(i.signInMail())
	scanner := i.browser()
	for range 10 {
		if a := scanner.get("/sign-in/link?token=" + link); a.Status != 200 {
			t.Fatalf("scanner gets %d", a.Status)
		}
	}
	if a := person.post("/sign-in/link", "token", link); a.Status != http.StatusSeeOther || !person.signedIn() {
		t.Errorf("the link is used up: %d", a.Status)
	}
}

// Threat: a stolen or forwarded link.
func TestStolenLink(t *testing.T) {
	i := start(t)
	person, thief := i.browser(), i.browser()
	thief.post("/sign-in", "email", "nobody@example.org") // the thief has a cookie too, but another one
	person.post("/sign-in", "email", "admin@example.org")
	link := token(i.signInMail())
	if a := thief.post("/sign-in/link", "token", link); a.Status != http.StatusForbidden || thief.signedIn() {
		t.Errorf("the link works in another browser: %d", a.Status)
	}
	if a := person.post("/sign-in/link", "token", link); a.Status != http.StatusSeeOther {
		t.Errorf("the attempt of the thief has broken the link: %d", a.Status)
	}
	if a := person.post("/sign-in/link", "token", link); a.Status != http.StatusForbidden {
		t.Errorf("the link works twice: %d", a.Status)
	}
	if n := i.count(`select count(*) from login_tokens where encode(token_hash, 'escape') like '%'||$1||'%'`, link); n != 0 {
		t.Error("the link is readable in the database")
	}
}

func TestExpiredLink(t *testing.T) {
	i := start(t)
	b := i.browser()
	b.post("/sign-in", "email", "admin@example.org")
	m := i.nextMail()
	i.count(`with old as (update login_tokens set expires_at = now() - interval '1 second' returning 1) select count(*) from old`)
	if a := b.post("/sign-in/link", "token", token(m)); a.Status != http.StatusForbidden {
		t.Errorf("an expired link works: %d", a.Status)
	}
	if a := b.post("/sign-in/code", "code", codeOf(m)); a.Status != http.StatusForbidden {
		t.Errorf("an expired code works: %d", a.Status)
	}
}

// Threat: guessing the code.
func TestCode(t *testing.T) {
	i := start(t)
	b := i.browser()
	b.post("/sign-in", "email", "admin@example.org")
	m := i.nextMail()
	code := codeOf(m)
	if a := i.browser().post("/sign-in/code", "code", code); a.Status != http.StatusForbidden {
		t.Errorf("the code works in another browser: %d", a.Status)
	}
	for range 4 {
		b.post("/sign-in/code", "code", "AAAA-AAAA")
	}
	if a := b.post("/sign-in/code", "code", strings.ToLower(strings.Replace(code, "-", " ", 1))); a.Status != http.StatusSeeOther {
		t.Errorf("the fifth attempt with the right code fails: %d", a.Status)
	}

	b = i.browser()
	b.post("/sign-in", "email", "admin@example.org")
	m = i.nextMail()
	for range 5 {
		b.post("/sign-in/code", "code", "AAAA-AAAA")
	}
	if a := b.post("/sign-in/code", "code", codeOf(m)); a.Status != http.StatusForbidden {
		t.Errorf("the sixth attempt works: %d", a.Status)
	}
	if a := b.post("/sign-in/link", "token", token(m)); a.Status != http.StatusForbidden {
		t.Errorf("the link works after five wrong codes: %d", a.Status)
	}
}

// Threat: finding out which addresses have an account.
func TestKnownAndUnknownAddressLookTheSame(t *testing.T) {
	i := start(t)
	i.auth.Rates = auth.Rates{MailsPerAddress: 1000, MailsPerAddressDay: 1000, MailsPerAddressTotal: 1000, MailsPerNetwork: 1000, AsksPerNetwork: 1000,
		MailsPerNetworkDay: 1000, MailsPerAreaDay: 1000, MailsKnown: 1000, RequestsPerNetwork: 10}
	i.account("known@example.org")
	took := map[string][]time.Duration{}
	pages := map[string]string{}
	for range 100 {
		for _, email := range []string{"known@example.org", "other@example.org"} {
			b := i.browser()
			begin := time.Now()
			a := b.post("/sign-in", "email", email)
			took[email] = append(took[email], time.Since(begin))
			i.settled() // the outbox writes more for a known address; Jitter spreads that in the server, there is none here
			wrong := b.post("/sign-in/code", "code", "AAAA-AAAA")
			seen := strings.Join([]string{a.Location, a.Body, b.get("/sign-in/code").Body, wrong.Body}, "\n")
			pages[email] = strings.ReplaceAll(tracePattern.ReplaceAllString(seen, ""), email, "ADDRESS")
		}
	}
	if pages["known@example.org"] != pages["other@example.org"] {
		t.Error("the answers differ")
	}
	median := func(email string) time.Duration { slices.Sort(took[email]); return took[email][len(took[email])/2] }
	if d := (median("known@example.org") - median("other@example.org")).Abs(); d > 3*time.Millisecond {
		t.Errorf("the medians of the durations differ by %v", d)
	}
	i.settled()
	for len(i.mail) > 0 {
		if m := <-i.mail; m.To != "known@example.org" {
			t.Fatalf("a mail to %s", m.To)
		}
	}
	form := func(email string) string {
		a := i.browser().post("/request-access", "email", email, "name", "X")
		return a.Location + tracePattern.ReplaceAllString(a.Body, "")
	}
	if a, b := form("known@example.org"), form("other@example.org"); a != b {
		t.Errorf("the request form tells who has an account: %q, %q", a, b)
	}
}

// Threat: the server floods somebody with mail.
func TestMailFlood(t *testing.T) {
	i := start(t)
	var statuses []int
	for range 4 {
		statuses = append(statuses, i.browser().post("/sign-in", "email", "admin@example.org").Status)
	}
	if !slices.Equal(statuses, []int{303, 303, 303, 429}) {
		t.Errorf("statuses %v", statuses)
	}
	i.settled()
	if len(i.mail) != 3 {
		t.Errorf("%d mails, want 3", len(i.mail))
	}
	for n := range 7 { // ten in an hour from one network, whatever the address
		i.browser().post("/sign-in", "email", string(rune('a'+n))+"@example.org")
	}
	if a := i.browser().post("/sign-in", "email", "z@example.org"); a.Location != "/sign-in/code?crowded=1" {
		t.Errorf("the eleventh request of a network leads to %q", a.Location)
	}
	// and an end for each network, so that the queue stays short
	ownerExec(i, `insert into rate_events (bucket) select bucket from rate_events, generate_series(1, 100) where bucket like 'sign-in-asked:%'`)
	if a := i.browser().post("/sign-in", "email", "y@example.org"); a.Status != 429 {
		t.Errorf("more than a hundred requests of a network in an hour: %d", a.Status)
	}
}

// Threat: a stranger uses up the mails of somebody else and so locks them out.
func TestStrangerCannotLockSomebodyOut(t *testing.T) {
	i := start(t, func(c *config.Config) { c.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")} })
	ask := func(b *browser, from string) int {
		r, _ := http.NewRequest("POST", i.URL+"/sign-in", strings.NewReader("email=admin@example.org"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", i.URL)
		r.Header.Set("X-Forwarded-For", from)
		return b.do(r).Status
	}
	for n := range 4 {
		if got, want := ask(i.browser(), "198.51.100.7"), []int{303, 303, 303, 429}[n]; got != want {
			t.Errorf("request %d of the stranger: %d, want %d", n+1, got, want)
		}
	}
	i.settled()
	for range 3 {
		i.nextMail()
	}
	person := i.browser()
	if got := ask(person, "203.0.113.9"); got != 303 {
		t.Fatalf("the person gets %d", got)
	}
	ask(person, "203.0.113.9")
	ask(person, "203.0.113.9")
	if got := ask(person, "203.0.113.9"); got != 429 {
		t.Errorf("the fourth request: %d", got)
	}
	i.nextMail()
	i.nextMail()
	if a := person.post("/sign-in/link", "token", token(i.signInMail())); a.Status != 303 {
		t.Errorf("the link that has arrived does not work after the limit: %d", a.Status)
	}
	// from everywhere together there is still an end, of which nobody is told
	for n := range 40 {
		if got := ask(i.browser(), fmt.Sprintf("192.0.%d.1", n)); got != 303 {
			t.Errorf("request from network %d: %d", n, got)
		}
	}
	i.settled()
	if n := i.count(`select count(*) from mail_outbox where result = 'sent'`); n != 15 {
		t.Errorf("%d mails to one address in a day, want 15", n)
	}
}

func TestSignInEndsAllOtherLinksOfTheAddress(t *testing.T) {
	i := start(t)
	first, second := i.browser(), i.browser()
	first.post("/sign-in", "email", "admin@example.org")
	old := i.nextMail()
	second.post("/sign-in", "email", "admin@example.org")
	if a := second.post("/sign-in/link", "token", token(i.signInMail())); a.Status != 303 {
		t.Fatalf("sign in: %d", a.Status)
	}
	if a := first.post("/sign-in/link", "token", token(old)); a.Status != http.StatusForbidden {
		t.Errorf("the older link still works: %d", a.Status)
	}
	if a := first.post("/sign-in/code", "code", codeOf(old)); a.Status != http.StatusForbidden {
		t.Errorf("the older code still works: %d", a.Status)
	}
}

func TestMailTextIsGoneAfterwards(t *testing.T) {
	i := start(t)
	i.browser().post("/sign-in", "email", "admin@example.org")    // sent
	i.browser().post("/sign-in", "email", "stranger@example.org") // refused
	i.settled()
	if got := i.count(`select count(*) from mail_outbox where body = '' and result in ('sent', 'refused')`); got != 2 {
		t.Errorf("%d of 2 mails have lost their text", got)
	}
}

func TestDailyMailLimitIgnoresMadeUpAddresses(t *testing.T) {
	i := start(t, func(c *config.Config) { c.Limits.MailsPerDay = 1 })
	for n := range 5 {
		i.browser().post("/sign-in", "email", string(rune('a'+n))+"@example.org")
	}
	i.signIn("admin@example.org") // the only mail of the day
	i.browser().post("/sign-in", "email", "admin@example.org")
	i.settled()
	if len(i.mail) != 0 {
		t.Error("a mail above the limit of the instance")
	}
}

// Threat: another site uses the session of the visitor.
func TestCrossSite(t *testing.T) {
	i := start(t)
	b := i.signIn("admin@example.org")
	for name, header := range map[string][2]string{
		"other origin": {"Origin", "https://evil.example"}, "null origin": {"Origin", "null"}, "no origin": {"X-None", ""},
		"other site": {"Sec-Fetch-Site", "cross-site"}, "sister host": {"Sec-Fetch-Site", "same-site"},
	} {
		r, _ := http.NewRequest("POST", i.URL+"/sign-out", nil)
		r.Header.Set(header[0], header[1])
		if a := b.do(r); a.Status != http.StatusForbidden {
			t.Errorf("%s: %d", name, a.Status)
		}
	}
	if !b.signedIn() {
		t.Error("the session was ended from another site")
	}
	r, _ := http.NewRequest("GET", i.URL+"/sign-out", nil)
	if a := b.do(r); a.Status != 404 && a.Status != 405 {
		t.Errorf("GET /sign-out: %d", a.Status)
	}
}

func TestOnlyOwnPathsAfterSignIn(t *testing.T) {
	i := start(t)
	for next, want := range map[string]string{"/account?x=1": "/account?x=1", "https://evil.example": "/", "//evil.example": "/", `/\evil.example`: "/"} {
		if got := auth.LocalPath(next); got != want && !(want == "/" && got == "") {
			t.Errorf("%q leads to %q", next, got)
		}
	}
	b := i.browser()
	b.post("/sign-in", "email", "admin@example.org", "next", "//evil.example/x")
	if a := b.post("/sign-in/link", "token", token(i.signInMail())); strings.Contains(a.Location, "evil") {
		t.Errorf("redirect to %s", a.Location)
	}
}

func TestDisabledAccountIsOutAtOnce(t *testing.T) {
	i := start(t)
	id := i.account("ada@example.org")
	ada := i.signIn("ada@example.org")
	boss := i.signIn("admin@example.org")
	if a := boss.post("/admin/accounts/"+id, "step", "lock"); a.Status != http.StatusSeeOther {
		t.Fatalf("disable: %d %s", a.Status, a.Body)
	}
	if ada.signedIn() {
		t.Error("the session still works")
	}
	i.browser().post("/sign-in", "email", "ada@example.org")
	i.settled()
	if len(i.mail) != 0 {
		t.Error("a disabled account gets a mail")
	}
}

func TestConsoleLinkIsInNoLog(t *testing.T) {
	i := start(t)
	link, err := i.auth.ConsoleLink(t.Context(), "admin@example.org")
	if err != nil || !strings.HasPrefix(link, i.URL+"/sign-in/link#") {
		t.Fatalf("%s %v", link, err)
	}
	b := i.browser()
	if page := b.get("/sign-in/link").Body; !strings.Contains(page, `action="/sign-in/link/open" data-unwrap`) {
		t.Errorf("no form: %s", page)
	}
	if page := b.post("/sign-in/link/open", "token", linkPattern.FindStringSubmatch(link)[1]).Body; !strings.Contains(page, `action="/sign-in/link"`) || b.signedIn() {
		t.Errorf("no page to confirm: %s", page)
	}
}

func TestConsoleLink(t *testing.T) {
	i := start(t)
	link, err := i.auth.ConsoleLink(t.Context(), "home@example.org")
	if err != nil {
		t.Fatal(err)
	}
	if got := i.count(`select count(*) from login_tokens where purpose = 'console' and expires_at <= now() + interval '10 minutes'`); got != 1 {
		t.Error("the link is valid for more than 10 minutes")
	}
	if got := i.count(`select count(*) from audit_log where action = 'login_link.create'`); got != 1 {
		t.Errorf("%d audit entries, want 1", got)
	}
	b := i.browser()
	path := strings.TrimPrefix(link, i.URL)
	if a := b.get(path); a.Status != 200 {
		t.Errorf("open: %d", a.Status)
	}
	secret, _ := url.Parse(link)
	if b.post("/sign-in/link", "token", secret.Fragment); !b.signedIn() {
		t.Error("not signed in")
	}
	if a := i.browser().post("/sign-in/link", "token", secret.Fragment); a.Status != http.StatusForbidden {
		t.Errorf("the link works twice: %d", a.Status)
	}
}

// Threat: secrets or personal data in the log. The marker values below are everything a sign-in handles.
func TestLogHoldsNothingPersonal(t *testing.T) {
	i := start(t)
	b := i.browser()
	b.post("/request-access", "email", "marker-mail@example.org", "name", "Marker-Name", "message", "Marker-Message")
	i.account("marker-mail@example.org")
	b.post("/sign-in", "email", "marker-mail@example.org")
	m := i.nextMail()
	b.get("/sign-in/link?token=" + token(m))
	b.post("/sign-in/code", "code", codeOf(m))
	b.get("/account?marker-query=1")
	b.get("/marker-path")
	log := i.Log.String()
	if !strings.Contains(log, `"route":"GET /sign-in/link"`) {
		t.Fatal("the log is empty, the test proves nothing")
	}
	target, _ := url.Parse("https" + strings.TrimPrefix(i.URL, "http"))
	secrets := []string{"arker-", token(m), codeOf(m), "127.0.0.1"}
	for _, c := range b.Jar.(secureJar).Jar.Cookies(target) {
		secrets = append(secrets, c.Value)
	}
	if len(secrets) < 5 {
		t.Fatal("no session cookie")
	}
	for _, secret := range secrets {
		if strings.Contains(log, secret) {
			t.Errorf("%q is in the log", secret)
		}
	}
}

func TestErrorCarriesTheTraceIDOfTheLog(t *testing.T) {
	i := start(t)
	a := i.browser().get("/api/v1/nothing")
	id := a.Header.Get("X-Trace-Id")
	if a.Status != 404 || len(id) != 32 || !strings.Contains(a.Body, `"trace_id":"`+id+`"`) ||
		a.Header.Get("Content-Type") != "application/problem+json" {
		t.Errorf("%d %s", a.Status, a.Body)
	}
	if !strings.Contains(i.Log.String(), `"trace_id":"`+id+`"`) {
		t.Error("the trace id is not in the log")
	}
}

func TestHeadersAndCookies(t *testing.T) {
	i := start(t)
	b := i.browser()
	a := b.post("/sign-in", "email", "admin@example.org")
	if c := a.Header.Get("Set-Cookie"); !strings.HasPrefix(c, "__Host-signin=") || !strings.Contains(c, "HttpOnly; Secure; SameSite=Lax") {
		t.Errorf("cookie %q", c)
	}
	page := b.get("/sign-in")
	policy := page.Header.Get("Content-Security-Policy")
	for _, part := range []string{"default-src 'none'", "script-src 'self';", "frame-ancestors 'none'", "base-uri 'none'"} {
		if !strings.Contains(policy, part) {
			t.Errorf("%s is missing in %s", part, policy)
		}
	}
	if regexp.MustCompile(`<script(?: [^>]*)?>[^<]|<style|\son[a-z]+=|\sstyle=`).MatchString(page.Body) {
		t.Error("inline script or style in a page")
	}
	if regexp.MustCompile(`(?:src|href)="(?:https?:)?//`).MatchString(page.Body) {
		t.Error("a page loads something from another host")
	}
}

func TestRateLimitPerNetwork(t *testing.T) {
	i := start(t, func(c *config.Config) { c.Limits.RequestsPerMinute = 50 })
	b, refused := i.browser(), 0
	for range 15 { // a fifth of the limit may come at once
		if b.get("/sign-in").Status == http.StatusTooManyRequests {
			refused++
		}
	}
	if refused < 4 || refused > 5 {
		t.Errorf("%d of 15 requests were refused, want 5", refused)
	}
}
