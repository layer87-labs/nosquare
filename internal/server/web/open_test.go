package web_test

// An instance that everybody may join, and what one stranger can do to all others there.

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/internal/server/config"
	"github.com/layer87-labs/nosquare/internal/server/store"
)

func open(c *config.Config) { c.Registration, c.TermsURL = config.Open, "https://example.org/terms" }

// ask types an address in somewhere and tells what the server answers.
func (b *browser) ask(ip, email string) int {
	return b.from(ip, "POST", "/sign-in", "email="+email).Status
}

// mailed counts the mails to an address and forgets all that have come so far.
func (i *instance) mailed(email string) (n int) {
	i.t.Helper()
	i.settled()
	for len(i.mail) > 0 {
		if m := <-i.mail; m.To == email {
			n++
		}
	}
	return n
}

func (b *browser) forget(cookie string) {
	home, _ := url.Parse(b.i.URL)
	for _, c := range b.Jar.Cookies(home) {
		if strings.HasSuffix(c.Name, cookie) {
			b.Jar.SetCookies(home, []*http.Cookie{{Name: c.Name, Path: "/", Secure: true, MaxAge: -1}})
		}
	}
}

func TestSignInIsSignUp(t *testing.T) {
	i := start(t, open)
	b := i.browser()
	page := b.get("/sign-in").Body
	if !strings.Contains(page, "Sign in or start") || !strings.Contains(page, `What applies here: <a href="https://example.org/terms"`) || strings.Contains(page, "request-access") {
		t.Errorf("sign-in page: %s", page)
	}
	b.post("/sign-in", "email", "Ada@example.org")
	if page = b.get("/sign-in/code").Body; !strings.Contains(page, "sending a mail to ada@example.org") || strings.Contains(page, "request-access") {
		t.Errorf("page for the code: %s", page)
	}
	if a := b.post("/sign-in/link", "token", token(i.nextMail())); a.Location != "/buildings/new" {
		t.Errorf("the first sign-in leads to %q", a.Location)
	}
	b.create("House") // and may have buildings at once
	b.post("/sign-out")
	b.post("/sign-in", "email", "ada@example.org")
	if a := b.post("/sign-in/link", "token", token(i.nextMail())); a.Location != "/buildings" {
		t.Errorf("the second sign-in leads to %q", a.Location)
	}
	if a := i.browser().get("/request-access"); a.Status != 404 {
		t.Errorf("the page for requests: %d", a.Status)
	}
	// asked for before everybody could join; there is nothing to decide any more
	ownerExec(i, `insert into access_requests (id, email, name, locale) values ('01a2a393-c197-7eff-aeb1-5cd7d6f2b708', 'bob@example.org', 'Bob', 'en')`)
	if page := i.signIn("admin@example.org").get("/admin").Body; strings.Contains(page, "Bob") || strings.Contains(page, `class="count"`) {
		t.Error("requests are shown although everybody can sign up")
	}
}

// Whoever types in an address without access has to learn what to do, and nobody learns whether it has access.
func TestCodePageLeadsToTheRequest(t *testing.T) {
	i := start(t)
	page := func(email string) string {
		b := i.browser()
		b.post("/sign-in", "email", email)
		body := b.get("/sign-in/code").Body
		if form := b.get("/request-access").Body; !strings.Contains(form, `value="`+email+`"`) {
			t.Errorf("the form for a request does not know %s", email)
		}
		return strings.ReplaceAll(body, email, "ADDRESS")
	}
	known, unknown := page("admin@example.org"), page("nobody@example.org")
	trace := regexp.MustCompile(`[0-9a-f]{32}`)
	if trace.ReplaceAllString(known, "") != trace.ReplaceAllString(unknown, "") {
		t.Error("the pages differ")
	}
	if !strings.Contains(unknown, `href="/request-access"`) || !strings.Contains(unknown, "Other addresses get none") {
		t.Errorf("no way to a request: %s", unknown)
	}
}

// Threat: somebody with many networks uses up the mails of an address, so that its owner cannot sign in.
func TestNobodyLocksAnAddressOut(t *testing.T) {
	for _, registration := range []config.Registration{config.Request, config.Open} {
		i := start(t, proxied, func(c *config.Config) { c.Registration = registration })
		i.account("ada@example.org")
		ada := i.browser()
		ada.from("203.0.113.9", "POST", "/sign-in", "email=ada@example.org")
		if a := ada.from("203.0.113.9", "POST", "/sign-in/link", "token="+token(i.nextMail())); a.Status != 303 {
			t.Fatalf("sign in: %d", a.Status)
		}
		for n := range 60 { // of twenty networks, all of the same shape for the one who asks
			if status := i.browser().ask(fmt.Sprintf("198.%d.100.7", 20+n/3), "ada@example.org"); status != 303 {
				t.Fatalf("request %d: %d", n, status)
			}
		}
		if got := i.mailed("ada@example.org"); got != 14 {
			t.Errorf("%s: %d mails of the attacker have gone out, want 15 a day with the first one", registration, got)
		}
		if ada.ask("192.0.2.1", "ada@example.org"); i.mailed("ada@example.org") != 1 {
			t.Errorf("%s: no mail for the browser that has signed in before, in a new network", registration)
		}
		if i.browser().ask("203.0.113.77", "ada@example.org"); i.mailed("ada@example.org") != 1 {
			t.Errorf("%s: no mail for a new browser in the network of earlier sign-ins", registration)
		}
		if i.browser().ask("192.0.2.1", "ada@example.org"); i.mailed("ada@example.org") != 0 {
			t.Errorf("%s: a stranger in a new network still causes mails", registration)
		}
		// the cookie is worth something for that address only
		for n := range 3 {
			i.browser().ask("198.51.100.7", fmt.Sprintf("other%d@example.org", n))
		}
		i.mailed("")
		for range 4 {
			ada.ask("192.0.2.1", "ada@example.org")
		}
		if n := i.mailed("ada@example.org"); n != 2 { // three in 15 minutes, one of them above
			t.Errorf("%s: a known browser gets %d more mails", registration, n)
		}
	}
}

// Threat: the server is used to write to people who have never heard of it.
func TestStrangersAreLeftAlone(t *testing.T) {
	i := start(t, open, proxied)
	flood := func() int {
		for n := range 30 {
			i.browser().ask(fmt.Sprintf("198.%d.100.7", 20+n), "victim@example.org")
		}
		return i.mailed("victim@example.org")
	}
	if n := flood(); n != 5 {
		t.Errorf("first day: %d mails", n)
	}
	nextDay := func() {
		ownerExec(i, `update rate_events set at = at - interval '25 hours'`)
		if err := i.Store.As(t.Context(), store.System, func(tx *store.Tx) error { return tx.Sweep(t.Context()) }); err != nil {
			t.Fatal(err)
		}
	}
	nextDay()
	if n := flood(); n != 5 {
		t.Errorf("second day: %d mails", n)
	}
	nextDay()
	if n := flood(); n != 0 {
		t.Errorf("third day: %d mails", n)
	}
}

// Threat: one stranger uses up all mails of the day, and nobody can sign in any more.
func TestMailsOfTheDayAreShared(t *testing.T) {
	i := start(t, open, proxied, func(c *config.Config) { c.Limits.MailsPerDay = 20 })
	i.account("ada@example.org")
	i.account("bob@example.org")
	ownerExec(i, `update accounts set created_at = created_at - interval '31 days'`)
	i.account("new@example.org")
	bob := i.browser()
	bob.ask("203.0.113.9", "bob@example.org")
	bob.from("203.0.113.9", "POST", "/sign-in/link", "token="+token(i.nextMail()))
	for n := range 40 {
		i.browser().ask(fmt.Sprintf("198.%d.100.7", 20+n), fmt.Sprintf("made-up-%d@example.org", n))
	}
	i.settled()
	if len(i.mail) != 9 {
		t.Errorf("%d mails to strangers after the first one, want half of 20 in all", len(i.mail))
	}
	i.mailed("")
	flood := func(email string, want int) {
		t.Helper()
		for n := range 12 {
			i.browser().ask(fmt.Sprintf("198.%d.100.7", 80+n), email)
		}
		if n := i.mailed(email); n != want {
			t.Errorf("%d mails to %s, want %d", n, email, want)
		}
	}
	flood("new@example.org", 4) // up to 14 of 20 for accounts that anybody can make
	flood("ada@example.org", 2) // up to 16 for the others
	if bob.ask("192.0.2.1", "bob@example.org"); i.mailed("bob@example.org") != 1 {
		t.Error("nothing left for somebody in a browser they have used before")
	}
	if page := i.signInQuietly("admin@example.org").get("/admin").Body; !strings.Contains(page, "Nearly at the limit") {
		t.Error("the administration does not warn")
	}
}

// Threat: one network makes accounts, and their sign-ins use up what is there for new addresses.
func TestNewAccountsLeaveMailsForNewAddresses(t *testing.T) {
	for networks, want := range map[int]int{1: 5, 10: 20} { // a twentieth of 100 for one network, a fifth for all
		leaveMails(t, networks, want)
	}
}

func leaveMails(t *testing.T, networks, want int) {
	t.Helper()
	i := start(t, open, proxied, func(c *config.Config) { c.Limits.MailsPerDay = 100 })
	var known []*browser
	for n := range 10 {
		known = append(known, i.signInQuietly(fmt.Sprintf("m%d@example.org", n)))
	}
	for range 3 {
		for n, b := range known {
			email := fmt.Sprintf("m%d@example.org", n)
			ip := fmt.Sprintf("198.%d.100.7", 20+n%networks)
			b.ask(ip, email)
			i.browser().ask(ip, email)
		}
	}
	i.settled()
	if n := len(i.mail); n != want {
		t.Errorf("%d mails for new accounts in %d networks, want %d", n, networks, want)
	}
	i.mailed("")
	if i.browser().ask("203.0.113.9", "new@example.org"); i.mailed("new@example.org") != 1 {
		t.Error("no mail for a new address")
	}
}

// Threat: so many requests that the mails of all others wait behind them.
func TestTheQueueStaysShort(t *testing.T) {
	i := start(t, open, proxied, func(c *config.Config) { c.Limits.MailsPerNetwork = 4 }) // 10 an hour, 50 for the area
	got := 0
	for n := range 60 {
		if i.browser().ask(fmt.Sprintf("2001:db8:%x::1", n), fmt.Sprintf("a%d@example.org", n)) == 303 {
			got++
		}
	}
	if got != 50 {
		t.Errorf("%d requests of one area in an hour, want 50", got)
	}
	i.settled()
	i.mailed("")
	queue := func(to, onlyFrom string, urgent bool) {
		if err := i.Store.As(t.Context(), store.System, func(tx *store.Tx) error {
			return tx.Queue(t.Context(), store.Mail{Kind: store.MailSignIn, Recipient: to, OnlyFrom: onlyFrom, Urgent: urgent}, time.Hour)
		}); err != nil {
			t.Fatal(err)
		}
	}
	queue("last@example.org", store.OnlyAccounts, false)
	queue("second@example.org", "", false)
	queue("first@example.org", "", true)
	for _, want := range []string{"first@example.org", "second@example.org", "last@example.org"} {
		var m *store.Mail
		if err := i.Store.As(t.Context(), store.System, func(tx *store.Tx) (err error) {
			m, err = tx.ClaimMail(t.Context())
			return err
		}); err != nil || m == nil || m.Recipient != want {
			t.Fatalf("%+v %v, want %s", m, err, want)
		}
	}
}

// signInQuietly signs in without a mail.
func (i *instance) signInQuietly(email string) *browser {
	i.t.Helper()
	link, err := i.auth.ConsoleLink(context.Background(), email)
	if err != nil {
		i.t.Fatal(err)
	}
	b := i.browser()
	b.post("/sign-in/link", "token", linkPattern.FindStringSubmatch(link)[1])
	return b
}

// Threat: one network asks for mails to ever new addresses.
func TestOneNetworkCannotAskForever(t *testing.T) {
	i := start(t, open, proxied)
	refused := 0
	i.account("ada@example.org")
	for n := range 60 {
		email := fmt.Sprintf("a%d@example.org", n)
		b := i.browser()
		b.ask("198.51.100.7", email)
		if i.mailed(email) == 0 {
			refused++
		}
		if n%10 == 9 {
			ownerExec(i, `update rate_events set at = at - interval '61 minutes'`)
		}
	}
	if refused != 20 {
		t.Errorf("%d of 60 in six hours get no mail, want 20", refused)
	}
	b := i.browser()
	a := b.from("198.51.100.7", "POST", "/sign-in", "email=z@example.org")
	if a.Location != "/sign-in/code?crowded=1" || !strings.Contains(b.get(a.Location).Body, "from your network") {
		t.Errorf("nobody is told why no mail comes: %s", a.Location)
	}
	if i.browser().ask("198.51.100.7", "ada@example.org"); i.mailed("ada@example.org") != 1 {
		t.Error("neighbours lock somebody out who has an account")
	}
	// a whole block of IPv6 addresses is many networks, but one area
	i = start(t, open, proxied)
	got := 0
	for n := range 260 {
		if i.browser().ask(fmt.Sprintf("2001:db8:%x::1", n), fmt.Sprintf("b%d@example.org", n)) == 303 {
			got++
		}
	}
	if got != 260 { // refusing would lock out everybody who shares a provider with the attacker
		t.Errorf("%d requests from one area are answered, want all", got)
	}
	i.settled()
	if len(i.mail) != 200 {
		t.Errorf("%d mails for one area, want 200", len(i.mail))
	}
	// people of that area with an account still get in where they have been before
	i.mailed("")
	ada := i.account("ada@example.org")
	ownerExec(i, `insert into audit_log (id, actor_kind, actor_id, action, network) values (gen_random_uuid(), 'auth', '`+ada+`', 'session.create', '2001:db8:7700::/56')`)
	if i.browser().ask("2001:db8:7700::9", "ada@example.org"); i.mailed("ada@example.org") != 1 {
		t.Error("no mail for an account in its own network")
	}
}

// Threat: one account makes ever more browsers known, each with a share of its own, until no mail of the day is left.
func TestKnownBrowsersAreNoWayAround(t *testing.T) {
	i := start(t, open, proxied, func(c *config.Config) { c.Limits.MailsPerDay = 100 })
	i.account("mallory@example.org")
	i.account("ada@example.org")
	ownerExec(i, `update accounts set created_at = created_at - interval '31 days'`)
	ada := i.browser()
	ada.ask("203.0.113.9", "ada@example.org")
	ada.from("203.0.113.9", "POST", "/sign-in/link", "token="+token(i.nextMail()))
	sent := 0
	b := i.browser()
	for n := range 300 {
		ip := fmt.Sprintf("198.51.100.%d", n%200)
		if b.ask(ip, "mallory@example.org") == 303 {
			i.settled()
			if len(i.mail) > 0 {
				sent++
				link := token(i.nextMail())
				b.forget("known") // and signs in as if in one more browser
				if a := b.from(ip, "POST", "/sign-in/link", "token="+link); a.Status != 303 {
					t.Fatalf("sign in: %d", a.Status)
				}
			}
		}
		if n%5 == 4 {
			ownerExec(i, `update rate_events set at = at - interval '16 minutes'`)
		}
	}
	if sent < 5 || sent > 22 { // 10 as anybody and 12 in browsers it is known in
		t.Errorf("one account got %d mails in a day", sent)
	}
	if ada.ask("192.0.2.1", "ada@example.org"); i.mailed("ada@example.org") != 1 {
		t.Error("nothing left for others")
	}
	// even when all others together have used up theirs, administrators get in
	ownerExec(i, `insert into rate_events (bucket) select 'mail-instance' from generate_series(1, 90 - (select count(*) from rate_events where bucket = 'mail-instance'))`)
	if i.browser().ask("192.0.2.1", "admin@example.org"); i.mailed("admin@example.org") != 1 {
		t.Error("nothing left for administrators")
	}
}

func TestNewAccountsAreLimited(t *testing.T) {
	i := start(t, open, proxied, func(c *config.Config) { c.Limits.NewAccountsOwn, c.Limits.NewAccounts = 2, 3 })
	join := func(ip, email string) answer {
		t.Helper()
		b := i.browser()
		if status := b.ask(ip, email); status != 303 {
			t.Fatalf("%s: %d", email, status)
		}
		return b.from(ip, "POST", "/sign-in/link", "token="+token(i.nextMail()))
	}
	for n, want := range []int{303, 303, 429} {
		if a := join("198.51.100.7", fmt.Sprintf("a%d@example.org", n)); a.Status != want {
			t.Errorf("account %d of a network: %d", n, a.Status)
		} else if want == 429 && !strings.Contains(a.Body, "No more new accounts today") {
			t.Error(a.Body)
		}
	}
	if a := join("203.0.113.9", "b@example.org"); a.Status != 303 {
		t.Errorf("another network: %d", a.Status)
	}
	if a := join("192.0.2.1", "c@example.org"); a.Status != 429 {
		t.Errorf("the fourth one of the instance: %d", a.Status)
	}
	if a := join("198.51.100.7", "a0@example.org"); a.Status != 303 {
		t.Errorf("somebody who has an account: %d", a.Status)
	}
	if n := i.count(`select count(*) from accounts`); n != 3 {
		t.Errorf("%d accounts", n)
	}
	// invited people are nobody's strangers
	ada := i.signInQuietly("a0@example.org")
	house, _ := ada.create("House")
	ada.post("/buildings/"+house+"/invitations", "email", "d@example.org", "role", "viewer")
	i.nextMail()
	if a := join("192.0.2.1", "d@example.org"); a.Status != 303 {
		t.Errorf("somebody invited: %d", a.Status)
	}
}

// Threat: accounts that cost nothing fill the disk.
func TestStorageOfNewAccounts(t *testing.T) {
	i := start(t, open)
	ada := i.signIn("ada@example.org")
	ada.create("House")
	size := i.count(`select instance_bytes()`)
	if size == 0 || i.count(`select taken_up(id) from buildings`) != size {
		t.Fatalf("%d bytes", size)
	}
	limited := func(own, all int) *instance {
		return start(t, open, func(c *config.Config) { c.Limits.NewAccountBytes, c.Limits.AllBytes = int64(own), int64(all) })
	}
	try := func(b *browser) string {
		return b.api("POST", "/buildings?name=More", archive(t, "detached-house", nil), "Content-Type", "application/zip").Body
	}
	i = limited(size*5, 1<<30) // a fifth of it on the first day; results are counted once they are there
	ada = i.signIn("ada@example.org")
	ada.create("House")
	if body := try(ada); !strings.Contains(body, "In the first 30 days") {
		t.Errorf("a second building: %.500s", body)
	}
	ownerExec(i, `update accounts set created_at = created_at - interval '15 days'`)
	ada.create("More")
	ownerExec(i, `update accounts set created_at = created_at - interval '16 days'`)
	ada.create("Second-house")

	i = limited(1<<30, size*5/2) // two are four fifths
	ada = i.signIn("ada@example.org")
	bob := i.signIn("bob@example.org")
	ownerExec(i, `update accounts set created_at = created_at - interval '31 days' where email = 'bob@example.org'`)
	ada.create("One")
	ada.create("Two")
	if body := try(ada); !strings.Contains(body, "running out of storage") {
		t.Errorf("a new account in the last fifth: %.500s", body)
	}
	bob.create("Three")
	if body := try(bob); !strings.Contains(body, "running out of storage") {
		t.Errorf("an old account beyond the limit: %.500s", body)
	}
}

// Threat: six accounts hold all places for uploads.
func TestNewAccountsLeavePlaces(t *testing.T) {
	i := start(t, open, proxied, func(c *config.Config) {
		c.Limits.Transfers, c.Limits.TransfersOwn, c.Limits.Stall, c.Limits.BytesPerSecond = 8, 3, 5*time.Second, 1<<10
	})
	hold := func(b *browser, ip string) { // refused ones end at once
		b.slow("POST", "/api/v1/buildings", zipType+"X-Forwarded-For: "+ip+"\r\nContent-Length: 1000000\r\n", make([]byte, 1000))
	}
	for n := range 6 {
		b := i.signInQuietly(fmt.Sprintf("a%d@example.org", n))
		for range 3 {
			hold(b, fmt.Sprintf("198.%d.100.7", 20+n))
		}
	}
	if !i.transfers("4") {
		t.Fatalf("new accounts hold more or less than half of the places: %s", regexp.MustCompile(`nosquare\.transfers \d+`).FindString(i.metrics()))
	}
	old := i.signInQuietly("old@example.org")
	ownerExec(i, `update accounts set created_at = created_at - interval '31 days' where email = 'old@example.org'`)
	hold(old, "203.0.113.9")
	if !i.transfers("5") {
		t.Error("no place for an old account")
	}
	hold(old, "203.0.113.9")
	time.Sleep(100 * time.Millisecond)
	if !i.transfers("5") {
		t.Error("two places for one account although half of them are taken")
	}
}

// What the invitation of the closed time has left behind falls when everybody may join, what an administrator has set stays.
func TestInvitedPeopleGetBuildingsWhenItOpens(t *testing.T) {
	i := start(t)
	ada, bob, carol := i.account("ada@example.org"), i.account("bob@example.org"), i.account("carol@example.org")
	ownerExec(i, `update accounts set building_limit = 0 where email in ('ada@example.org', 'bob@example.org')`)
	boss := i.signIn("admin@example.org")
	boss.post("/admin/accounts/"+bob, "step", "lock")
	boss.post("/admin/accounts/"+bob, "step", "unlock")
	boss.post("/admin/accounts/"+carol, "step", "limit", "limit", "0")
	if err := i.Store.As(t.Context(), store.System, func(tx *store.Tx) error { return tx.LiftInvitedLimits(t.Context()) }); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]int{ada: 1, bob: 1, carol: 0} {
		if n := i.count(`select count(*) from accounts where id = $1 and building_limit is null`, id); n != want {
			t.Errorf("%s: %d", id, n)
		}
	}
}

// Administration ---------------------------------------------------------------------------------------------------------

func TestAdministration(t *testing.T) {
	i := start(t, func(c *config.Config) { c.AdminEmails = []string{"admin@example.org", "second@example.org"} })
	boss, second := i.signIn("admin@example.org"), i.signIn("second@example.org")
	ada := i.person("ada@example.org")
	alone, _ := ada.create("Secret-alone")
	shared, _ := ada.create("Secret-shared")
	i.join(ada, alone, "bob@example.org", "viewer")
	bob := i.join(ada, shared, "bob@example.org", "editor")
	id := func(email string) string { return i.account(email) }

	page := boss.get("/admin").Body
	if !strings.Contains(page, "2 Buildings") && !strings.Contains(page, "2 buildings") {
		t.Errorf("no number of buildings: %s", page)
	}
	if !strings.Contains(page, "Accounts in use: 4 in 24 hours, 4 in 7 days, 4 in 30 days · Buildings: 2 changed in 7 days, 2 shared · Open invitations: 0 · Accounts with an AI: 0") {
		t.Error("no line of figures, or a wrong one")
	}
	for n := range 30 {
		i.account(fmt.Sprintf("many%d@example.com", n))
	}
	if page = boss.get("/admin").Body; !strings.Contains(page, "1–25 of 34") || !strings.Contains(page, `href="/admin?page=2"`) {
		t.Error("no second page")
	}
	if page = boss.get("/admin?page=2").Body; !strings.Contains(page, "26–34 of 34") || !strings.Contains(page, "ada@example.org") {
		t.Error("the second page")
	}
	if page = boss.get("/admin?q=ADA&status=active").Body; !strings.Contains(page, "ada@example.org") || strings.Contains(page, "bob@example.org") {
		t.Error("the search")
	}
	if page = boss.get("/admin?q=%25").Body; !strings.Contains(page, "No account matches") {
		t.Error("a search for % finds something")
	}

	account := "/admin/accounts/" + id("ada@example.org")
	for _, path := range []string{"/admin", account, account + "/delete", "/admin/log"} {
		if a := boss.get(path); a.Status != 200 || strings.Contains(a.Body, "Secret") || strings.Contains(a.Body, alone) {
			t.Errorf("%s: %d, or it tells about a building", path, a.Status)
		}
		if a := ada.get(path); a.Status != 404 {
			t.Errorf("%s for somebody else: %d", path, a.Status)
		}
	}
	for _, step := range []string{"lock", "unlock", "sessions", "limit"} {
		if a := ada.post("/admin/accounts/"+id("bob@example.org"), "step", step); a.Status != 404 {
			t.Errorf("%s by somebody else: %d", step, a.Status)
		}
	}
	if a := ada.post("/admin/people", "email", "x@example.org"); a.Status != 404 {
		t.Errorf("letting in by somebody else: %d", a.Status)
	}

	// sign out everywhere
	if boss.post(account, "step", "sessions"); ada.signedIn() {
		t.Error("still signed in")
	}
	ada = i.signIn("ada@example.org")

	// neither oneself nor another administrator
	for _, email := range []string{"admin@example.org", "second@example.org"} {
		other := "/admin/accounts/" + id(email)
		if a := boss.post(other, "step", "lock"); a.Status != 409 {
			t.Errorf("locking %s: %d", email, a.Status)
		}
		if a := boss.post(other+"/delete", "email", email); a.Status != 409 {
			t.Errorf("deleting %s: %d", email, a.Status)
		}
		if a := boss.get(other + "/delete"); a.Status != 409 {
			t.Errorf("page for deleting %s: %d", email, a.Status)
		}
	}
	if !boss.signedIn() || !second.signedIn() {
		t.Error("an administrator is out")
	}

	// delete
	bobs := i.count(`select count(*) from building_members where account_id = $1`, id("bob@example.org"))
	if page = boss.get(account + "/delete").Body; !strings.Contains(page, "deleted with the account: 2") || !strings.Contains(page, "lose them: 1") {
		t.Errorf("consequences: %s", page)
	}
	if a := boss.post(account+"/delete", "email", "wrong@example.org"); a.Status != 400 || !ada.signedIn() {
		t.Errorf("a wrong address: %d", a.Status)
	}
	if a := boss.post(account+"/delete", "email", "Ada@example.org"); a.Status != 303 || ada.signedIn() || bob.get("/buildings/"+alone).Status != 404 {
		t.Errorf("delete: %d", a.Status)
	}
	if m := i.nextMail(); m.To != "ada@example.org" {
		t.Errorf("mail to %s", m.To)
	}
	if a := boss.post(account+"/delete", "email", "ada@example.org"); a.Status != 404 {
		t.Errorf("a second time: %d", a.Status)
	}
	ada = i.signIn("ada@example.org") // back again, and with it what was theirs
	ada.post("/buildings/" + alone + "/restore")
	if ada.get("/buildings/"+alone).Status != 200 || i.count(`select count(*) from building_members where account_id = $1`, id("bob@example.org")) != bobs {
		t.Error("the building does not come back")
	}

	// let in
	if a := boss.post("/admin/people", "email", "not an address"); a.Status != 400 || !strings.Contains(a.Body, `value="not an address"`) {
		t.Errorf("no address: %d", a.Status)
	}
	i.browser().post("/request-access", "email", "eve@example.org", "name", "Eve")
	if a := boss.post("/admin/people", "email", "Eve@example.org"); !strings.HasSuffix(a.Location, "?done=let_in") {
		t.Errorf("let in: %d %s", a.Status, a.Location)
	}
	i.nextMail()
	if n := i.count(`select count(*) from access_requests where status = 'pending'`); n != 0 {
		t.Error("the request still waits")
	}
	eve := i.signIn("eve@example.org")
	eve.create("House")
	boss.post("/admin/accounts/"+id("eve@example.org"), "step", "lock")
	if a := boss.post("/admin/people", "email", "eve@example.org"); a.Status != 409 || eve.signedIn() {
		t.Errorf("letting a locked account in: %d", a.Status)
	}
	if n := i.count(`select count(*) from mail_outbox where recipient = 'eve@example.org' and kind = 'approval'`); n != 1 {
		t.Errorf("%d mails", n)
	}

	page = boss.get("/admin/log").Body
	for _, want := range []string{"Signed out everywhere", "Account deleted", "Let in", "Account locked", "ada@example.org", "eve@example.org"} {
		if !strings.Contains(page, want) {
			t.Errorf("the log does not know %q", want)
		}
	}
	if strings.Contains(page, "session.create") || strings.Contains(page, "Secret") {
		t.Error("the log shows what is none of its business")
	}
}

// The database refuses too, whatever the pages do.
// Threat: somebody fills the storage, and the administration cannot free it for 30 days.
func TestEraseAtOnce(t *testing.T) {
	i := start(t, open)
	mallory, bob := i.signIn("mallory@example.org"), i.signIn("bob@example.org")
	mallory.create("Rubbish")
	shared, _ := mallory.create("Shared")
	id := i.account("mallory@example.org")
	ownerExec(i, `insert into building_members (building_id, account_id, role) values ('`+shared+`', '`+i.account("bob@example.org")+`', 'owner')`)
	boss := i.signIn("admin@example.org")
	path := "/admin/accounts/" + id + "/erase"
	if a := boss.get(path); a.Status != 200 || !strings.Contains(a.Body, "Nobody can bring them back") || !strings.Contains(a.Body, "deleted with the account: 1") {
		t.Fatalf("page: %d %s", a.Status, a.Body)
	}
	if a := boss.post(path, "email", "bob@example.org"); a.Status != 400 {
		t.Errorf("wrong address: %d", a.Status)
	}
	if a := bob.post(path, "email", "mallory@example.org"); a.Status != 404 {
		t.Errorf("not an administrator: %d", a.Status)
	}
	if a := boss.post("/admin/accounts/"+i.account("admin@example.org")+"/erase", "email", "admin@example.org"); a.Status != 409 {
		t.Errorf("an administrator: %d", a.Status)
	}
	if a := boss.post(path, "email", "mallory@example.org"); a.Location != "/admin?done=erase" {
		t.Fatalf("erase: %d %s", a.Status, a.Body)
	}
	if n := i.count(`select count(*) from buildings`); n != 1 {
		t.Errorf("%d buildings are left, want the shared one", n)
	}
	if a := bob.get("/buildings/" + shared); a.Status != 200 {
		t.Errorf("the shared building: %d", a.Status)
	}
	if i.count(`select count(*) from accounts where email = 'mallory@example.org'`) != 0 || i.count(`select instance_bytes()`) != i.count(`select taken_up(id) from buildings`) {
		t.Error("something is left")
	}
	if page := boss.get("/admin/log").Body; !strings.Contains(page, "Account erased for good") {
		t.Error("the log does not say so")
	}
	// also after the person has deleted the account
	bob.post("/account/close", "email", "bob@example.org")
	if a := boss.post("/admin/accounts/"+i.account("bob@example.org")+"/erase", "email", "bob@example.org"); a.Status != 303 || i.count(`select count(*) from buildings`) != 0 {
		t.Errorf("a deleted account: %d", a.Status)
	}
}

func TestAdministrationInTheDatabase(t *testing.T) {
	i := start(t, func(c *config.Config) { c.AdminEmails = []string{"admin@example.org", "second@example.org"} })
	i.signIn("admin@example.org")
	i.signIn("second@example.org")
	ada, boss, second := i.account("ada@example.org"), i.account("admin@example.org"), i.account("second@example.org")
	try := func(who store.Actor, step func(tx *store.Tx) error) error {
		return i.Store.As(t.Context(), who, step)
	}
	for name, step := range map[string]func(string) func(*store.Tx) error{
		"lock": func(id string) func(*store.Tx) error {
			return func(tx *store.Tx) error { return tx.Lock(t.Context(), id, true) }
		},
		"close": func(id string) func(*store.Tx) error {
			return func(tx *store.Tx) error { return tx.CloseAccountOf(t.Context(), id) }
		},
	} {
		if try(store.Account(boss), step(second)) == nil {
			t.Errorf("%s: another administrator", name)
		}
		if try(store.Account(ada), step(second)) == nil || try(store.Auth, step(ada)) == nil || try(store.System, step(ada)) == nil || try(store.Anonymous, step(ada)) == nil {
			t.Errorf("%s: without the right to", name)
		}
	}
	if try(store.Account(ada), func(tx *store.Tx) error { return tx.SignOutEverywhere(t.Context(), boss) }) == nil {
		t.Error("anybody can sign others out")
	}
	for _, who := range []store.Actor{store.Account(ada), store.Auth, store.System, store.Anonymous, store.Client(boss, "")} {
		if err := try(who, func(tx *store.Tx) error {
			list, err := tx.Accounts(t.Context(), store.AccountSearch{Limit: 10})
			if len(list) > 0 {
				t.Errorf("%s sees accounts", who.Kind())
			}
			if f, err := tx.FarewellOf(t.Context(), boss); err != nil || f != (store.Farewell{}) {
				t.Errorf("%s: %v %v", who.Kind(), f, err)
			}
			if log, _ := tx.AdminLog(t.Context(), 10, 0); len(log) > 0 {
				t.Errorf("%s sees the log", who.Kind())
			}
			return err
		}); err != nil {
			t.Error(err)
		}
	}
	if n := i.count(`select count(*) from accounts where status = 'active'`); n != 3 {
		t.Errorf("%d active accounts", n)
	}
}

// Threat: an account fills the log.
func TestStepsOfADay(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	house, _ := ada.create("House")
	stolen := i.signInQuietly("ada@example.org")
	ownerExec(i, `insert into audit_log (id, actor_kind, actor_id, action) select gen_random_uuid(), 'account', a.id, 'x' from accounts a, generate_series(1, 3000) where a.email = 'ada@example.org'`)
	if a := ada.post("/buildings/"+house+"/name", "name", "Other"); a.Status != http.StatusForbidden {
		t.Errorf("one more: %d", a.Status)
	}
	// a thief who fills the log is not safe behind it
	ada.post("/account/sessions/others/revoke")
	steps := i.count(`select count(*) from audit_log`)
	if ada.post("/account/sessions/others/revoke"); i.count(`select count(*) from audit_log`) != steps {
		t.Error("ending nothing fills the log")
	}
	if a := stolen.get("/buildings"); a.Status == 200 {
		t.Error("the other session is still signed in")
	}
	if a := ada.post("/account/close", "email", "ada@example.org"); a.Status != 200 {
		t.Errorf("leaving: %d", a.Status)
	}
	i.nextMail() // about that
	i.signIn("ada@example.org")
}
