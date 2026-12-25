package web_test

import (
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/internal/server/auth"
	"github.com/layer87-labs/nosquare/internal/server/store"
)

// Addresses with characters that nobody sees.
var unseen = []string{"a\u200bda@example.org", "ada\u3164@example.org", "\u202eada@example.org", "a\u2800da@example.org", "ada\ufffc@example.org"}

func TestNewAddressesAreReadable(t *testing.T) {
	i := start(t)
	i.auth.Rates.RequestsPerNetwork = 100
	i.account(unseen[0])
	boss := i.signIn("admin@example.org")
	house, _ := boss.create("House")
	for _, address := range append([]string{"no address"}, unseen...) { // the same answer for all, with an account or without
		for way, a := range map[string]answer{
			"request": i.browser().post("/request-access", "email", address, "name", "Ada"),
			"let in":  boss.post("/admin/people", "email", address),
			"invite":  boss.post("/buildings/"+house+"/invitations", "email", address, "role", "viewer"),
			"api":     boss.invite(house, address, "viewer"),
		} {
			if a.Status != http.StatusBadRequest || !strings.Contains(a.Body, "This is not an e-mail address") || !strings.Contains(a.Body, "Type it in by hand") {
				t.Errorf("%s of %+q: %d %s", way, address, a.Status, a.Body)
			}
		}
	}
	if _, err := i.auth.ConsoleLink(t.Context(), unseen[1]); !errors.Is(err, auth.ErrAddress) {
		t.Errorf("a link of the console: %v", err)
	}
	if _, err := i.auth.ConsoleLink(t.Context(), unseen[0]); err != nil {
		t.Errorf("a link of the console for an account: %v", err)
	}
	if n := i.count(`select count(*) from accounts`); n != 2 {
		t.Errorf("%d accounts", n)
	}
	if n := i.count(`select count(*) from invitations`) + i.count(`select count(*) from access_requests`); n != 0 {
		t.Errorf("%d invitations and requests", n)
	}
}

// Requests and invitations that are older than the rule make no account either.
func TestOldRequestsAndInvitationsOfUnreadableAddresses(t *testing.T) {
	i := start(t, open)
	boss := i.signIn("admin@example.org")
	house, _ := boss.create("House")
	const request = "01a2a393-c197-7eff-aeb1-5cd7d6f2b708"
	ownerExec(i, `insert into access_requests (id, email, name, locale) values ('`+request+`', '`+unseen[0]+`', 'Ada', 'en')`)
	if a := boss.post("/admin/requests/"+request, "decision", "approve"); a.Status != http.StatusBadRequest {
		t.Errorf("approve: %d %s", a.Status, a.Location)
	}
	if a := boss.post("/admin/requests/"+request, "decision", "reject"); a.Location != "/admin" {
		t.Errorf("reject: %d", a.Status)
	}
	if a := boss.post("/buildings/"+house+"/invitations", "email", "bob@example.org", "role", "viewer"); a.Status != http.StatusSeeOther {
		t.Fatalf("invite: %d", a.Status)
	}
	i.nextMail()
	ownerExec(i, `update invitations set email = '`+unseen[0]+`'`)
	again := regexp.MustCompile(`/buildings/[0-9a-f-]{36}/invitations/[0-9a-f-]{36}/again`).FindString(boss.get("/buildings/" + house).Body)
	if a := boss.post(again); again == "" || a.Status != http.StatusBadRequest {
		t.Errorf("sent once more: %d %q", a.Status, again)
	}
	i.browser().post("/sign-in", "email", unseen[0])
	i.settled()
	if len(i.mail) != 0 || i.count(`select count(*) from accounts`) != 1 {
		t.Errorf("%d mails, %d accounts", len(i.mail), i.count(`select count(*) from accounts`))
	}
}

// An account that has such an address already goes on working, and the pages do not tell that there is one.
func TestOldAccountsOfUnreadableAddressesSignIn(t *testing.T) {
	i := start(t, open)
	i.account(unseen[0])
	var pages []string
	for _, address := range unseen {
		b := i.browser()
		a := b.post("/sign-in", "email", address)
		i.settled()
		seen := strings.Join([]string{a.Location, b.get("/sign-in/code").Body, b.post("/sign-in/code", "code", "AAAA-AAAA").Body}, "\n")
		if strings.Count(seen, "We make no new account for it") != 2 || strings.Contains(seen, "We are sending a mail") {
			t.Errorf("%+q: %s", address, seen)
		}
		pages = append(pages, strings.ReplaceAll(tracePattern.ReplaceAllString(seen, ""), address, "ADDRESS"))
	}
	if len(slices.Compact(pages)) != 1 {
		t.Error("the answers differ")
	}
	if len(i.mail) != 1 || i.nextMail().To != unseen[0] {
		t.Error("a mail to somebody without an account, or none to the account")
	}
	if !i.signIn(unseen[0]).signedIn() {
		t.Error("the account cannot sign in")
	}
	if n := i.count(`select count(*) from accounts`); n != 1 {
		t.Errorf("%d accounts", n)
	}
	if page := i.browser().post("/sign-in", "email", "no address"); page.Status != http.StatusBadRequest {
		t.Errorf("no address: %d", page.Status)
	}
}

func TestTypedNamesHoldOnlyWhatIsSeen(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	name := func() (name string) {
		if err := i.Store.As(t.Context(), store.Auth, func(tx *store.Tx) error {
			p, err := tx.EnsureAccount(t.Context(), "ada@example.org", "", "", "en", nil)
			name = p.Name
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return name
	}
	for typed, want := range map[string]string{
		"A\u200bda\u202e \u3164 L.": "Ada L.", "م\u200cن 👩\u200d🚒": "م\u200cن 👩\u200d🚒", "\u3164\u200d": "",
		"\u2800": "", "\ufffc\ufe0f \u2800": "", "\u2801\u2800\u2803": "\u2801\u2800\u2803",
		strings.Repeat("x", 99) + "❤\u200d🔥": strings.Repeat("x", 99) + "❤", strings.Repeat("x", 98) + "❤\u200d🔥": strings.Repeat("x", 98) + "❤",
	} {
		ada.post("/account", "name", typed, "company", "", "language", "en")
		if got := name(); got != want {
			t.Errorf("%+q became %+q, not %+q", typed, got, want)
		}
	}
	if a := i.browser().post("/request-access", "email", "bob@example.org", "name", "\u3164\u200d"); a.Status != http.StatusBadRequest || !strings.Contains(a.Body, "Please enter a name") {
		t.Errorf("no name: %d", a.Status)
	}
	i.browser().post("/request-access", "email", "bob@example.org", "name", "Bob", "message", "one\n\ttwo\u200b")
	if i.count(`select count(*) from access_requests where message = E'one\n\ttwo'`) != 1 {
		t.Error("the message lost its lines")
	}
}
