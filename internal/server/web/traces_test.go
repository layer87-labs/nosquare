package web_test

// What becomes of an invitation, as whoever invited sees it.

import (
	"context"
	"fmt"
	"net/textproto"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/internal/server/config"
	"github.com/layer87-labs/nosquare/internal/server/jobs"
	"github.com/layer87-labs/nosquare/internal/server/mail"
	"github.com/layer87-labs/nosquare/internal/server/obs"
	"github.com/layer87-labs/nosquare/internal/server/store"
)

// state is the line about an address on the page of a building.
func (b *browser) state(building, email string) string {
	b.i.t.Helper()
	page := b.get("/buildings/" + building).Body
	at := strings.LastIndex(page, "<strong>"+email+"</strong>") // members come first
	if at < 0 {
		return ""
	}
	item, _, _ := strings.Cut(page[at:], "</li>")
	for _, state := range []string{"Waiting to be sent", "Handed to the mail server", "Refused by the mail server", "Not sent", "Invitation opened", "Accepted", "Declined", "Withdrawn", "Expired"} {
		if strings.Contains(item, ">"+state+", ") {
			return state
		}
	}
	return "?"
}

func TestStatesOfAnInvitation(t *testing.T) {
	i := start(t)
	owner := i.signIn("admin@example.org")
	building, _ := owner.create("House")
	invite := func(email, role string) mail.Message {
		t.Helper()
		ownerExec(i, `delete from rate_events`)
		if a := owner.post("/buildings/"+building+"/invitations", "email", email, "role", role); a.Status != 303 {
			t.Fatalf("%d %s", a.Status, a.Body)
		}
		m := i.nextMail()
		for !invitationLink.MatchString(m.Body) {
			m = i.nextMail()
		}
		return m
	}
	is := func(email, want string) {
		t.Helper()
		if got := owner.state(building, email); got != want {
			t.Errorf("%s: %q, want %q", email, got, want)
		}
	}
	m := invite("grace@example.org", "viewer")
	i.settled()
	is("grace@example.org", "Handed to the mail server")

	// what fetches pages out of mails is nobody
	scanner := i.browser()
	scanner.get("/invitation?token=" + invitationLink.FindStringSubmatch(m.Body)[1])
	scanner.open(m)
	is("grace@example.org", "Handed to the mail server")
	i.browser().post("/invitation/opened") // without the link
	is("grace@example.org", "Handed to the mail server")

	person := i.browser()
	if page := person.open(m).Body; !strings.Contains(page, "sees whether you have opened and accepted") || !strings.Contains(page, `data-opened="/invitation/opened"`) {
		t.Errorf("the page does not say what is seen: %s", page)
	}
	person.post("/invitation/opened")
	is("grace@example.org", "Invitation opened")
	if n := i.count(`select count(*) from building_members where building_id = $1`, building); n != 1 {
		t.Error("opening has accepted it")
	}
	grace := i.signIn("grace@example.org")
	grace.post(invitationPath.FindString(grace.get("/buildings").Body), "action", "accept")
	is("grace@example.org", "Accepted")
	if strings.Contains(grace.get("/buildings/"+building).Body, "Accepted, ") {
		t.Error("a viewer sees the states")
	}

	// the button that asks for the sign-in is pressed by somebody
	m = invite("hedy@example.org", "viewer")
	next := strings.Split(strings.Split(i.browser().open(m).Body, `name="next" value="`)[1], `"`)[0]
	i.browser().post("/sign-in", "email", "hedy@example.org", "next", next)
	is("hedy@example.org", "Invitation opened")
	i.signInMail()
	hedy := i.signIn("hedy@example.org")
	hedy.post(invitationPath.FindString(hedy.get("/buildings").Body), "action", "decline")
	is("hedy@example.org", "Declined")

	invite("ida@example.org", "viewer")
	_, rest, _ := strings.Cut(owner.get("/buildings/"+building).Body, "<strong>ida@example.org</strong>")
	owner.post("/buildings/" + building + "/invitations/" + invitationID(rest) + "/revoke")
	is("ida@example.org", "Withdrawn")

	invite("jo@example.org", "viewer")
	i.settled()
	ownerExec(i, `update invitations set expires_at = now() - interval '1 hour' where email = 'jo@example.org'`)
	is("jo@example.org", "Expired")
}

func invitationID(page string) string {
	_, rest, _ := strings.Cut(page, "/invitations/")
	return rest[:36]
}

func TestSendAgain(t *testing.T) {
	i := start(t)
	owner := i.signIn("admin@example.org")
	building, _ := owner.create("House")
	owner.post("/buildings/"+building+"/invitations", "email", "grace@example.org", "role", "editor")
	first := i.nextMail()
	again := func(b *browser) int {
		_, rest, _ := strings.Cut(owner.get("/buildings/"+building).Body, "<strong>grace@example.org</strong>")
		return b.post("/buildings/" + building + "/invitations/" + invitationID(rest) + "/again").Status
	}
	ann := i.join(owner, building, "ann@example.org", "editor")
	bob := i.person("bob@example.org")
	for name, b := range map[string]*browser{"an editor, somebody else's": ann, "a stranger": bob, "nobody": i.browser()} {
		if got := again(b); got == 303 && name != "nobody" {
			t.Errorf("%s sends it again", name)
		}
	}
	for len(i.mail) > 0 {
		<-i.mail
	}
	if got := again(owner); got != 303 {
		t.Fatalf("again: %d", got)
	}
	second := i.nextMail()
	for second.To != "grace@example.org" {
		second = i.nextMail()
	}
	if a := i.browser().open(first); a.Status != 410 || strings.Contains(a.Body, "House") || strings.Contains(a.Body, "admin@") || !strings.Contains(a.Body, "/invitation/stop") {
		t.Errorf("the old link: %d %s", a.Status, a.Body)
	}
	if a := i.browser().get("/invitation?token=" + strings.Repeat("a", 43)); a.Status != 404 {
		t.Errorf("a made-up link: %d", a.Status)
	}
	if a := i.browser().open(second); a.Status != 200 || !strings.Contains(a.Body, "House") {
		t.Errorf("the new link: %d", a.Status)
	}
	if n := strings.Count(owner.get("/buildings/"+building).Body, "<strong>grace@example.org</strong>"); n != 1 {
		t.Errorf("listed %d times", n)
	}
	// threat: a button that floods somebody
	if got := again(owner); got != 429 {
		t.Errorf("the third mail of a day: %d", got)
	}
	// after a no there is no button, and no way around it
	grace := i.signIn("grace@example.org")
	grace.post(invitationPath.FindString(grace.get("/buildings").Body), "action", "decline")
	ownerExec(i, `delete from rate_events`)
	_, rest, _ := strings.Cut(owner.get("/buildings/"+building).Body, "<strong>grace@example.org</strong>")
	if item, _, _ := strings.Cut(rest, "</li>"); strings.Contains(item, "/again") {
		t.Error("a button after a no")
	}
}

// refusing is a relay that turns addresses down.
type refusing map[string]error

func (r refusing) Send(_ context.Context, m mail.Message) error { return r[m.To] }

func TestRefusedMails(t *testing.T) {
	i := start(t)
	owner := i.signIn("admin@example.org")
	building, _ := owner.create("House")
	i.settled()
	answers := refusing{
		"none@example.net": &textproto.Error{Code: 550, Msg: "5.1.1 <none@example.net>: Recipient address rejected at mx.example.net"},
		"full@example.net": &textproto.Error{Code: 552, Msg: "5.2.2 mailbox full"},
		"spam@example.net": &textproto.Error{Code: 554, Msg: "5.7.1 blocked"},
		"auth@example.net": &textproto.Error{Code: 535, Msg: "5.7.8 authentication failed"},
	}
	i.auth.Kick = func() {}
	for email := range answers {
		if a := owner.post("/buildings/"+building+"/invitations", "email", email, "role", "viewer"); a.Status != 303 {
			t.Fatalf("%d %s", a.Status, a.Body)
		}
	}
	ctx, stop := context.WithCancel(t.Context())
	outbox := jobs.NewOutbox(jobs.Outbox{Store: i.Store, Sender: answers, Standing: i.auth.Standing, PerDay: 100, Log: obs.NewLogger(i.Log), Mails: i.seen.Meter.Counter("mails_refused", "mail", "", "kind", "result")})
	go outbox.Run(ctx)
	i.settled()
	stop()
	page := owner.get("/buildings/" + building).Body
	for email, want := range map[string]string{"none@example.net": "There is no such address", "full@example.net": "The mailbox is full",
		"spam@example.net": "takes the mail for unwanted", "auth@example.net": "This server has a problem with sending mail"} {
		_, rest, _ := strings.Cut(page, "<strong>"+email+"</strong>")
		if item, _, _ := strings.Cut(rest, "</li>"); !strings.Contains(item, want) {
			t.Errorf("%s: %s", email, item)
		}
	}
	mails := owner.get("/admin/mails").Body
	if strings.Contains(page+mails, "mx.example.net") {
		t.Error("the answer of the server is shown")
	}
	if !strings.Contains(mails, "example.net") || strings.Contains(mails, "none@") || !strings.Contains(mails, "Refused by the mail server") {
		t.Errorf("the list for administrators: %s", mails)
	}
}

// Whoever wants no invitations gets none, and whoever invites cannot tell this from a limit.
func TestNoMoreInvitations(t *testing.T) {
	i := start(t)
	owner := i.signIn("admin@example.org")
	building, _ := owner.create("House")
	send := func(email string) {
		t.Helper()
		ownerExec(i, `delete from rate_events`)
		if a := owner.post("/buildings/"+building+"/invitations", "email", email, "role", "viewer"); a.Status != 303 {
			t.Fatalf("%d %s", a.Status, a.Body)
		}
	}
	send("grace@example.org")
	person := i.browser()
	person.open(i.nextMail())
	if a := person.post("/invitation/stop"); a.Location != "/invitation?stopped" || !strings.Contains(person.get(a.Location).Body, "gets no more invitations") {
		t.Errorf("%d %s", a.Status, a.Location)
	}
	if n := i.count(`select count(*) from no_invitations where encode(hash, 'escape') like '%grace%'`); n != 0 || i.count(`select count(*) from no_invitations`) != 1 {
		t.Error("the list holds something else than one hash")
	}
	send("grace@example.org")
	if n := i.mailed("grace@example.org"); n != 0 || owner.state(building, "grace@example.org") != "Not sent" {
		t.Errorf("%d mails, %s", n, owner.state(building, "grace@example.org"))
	}
	// signing in still works, the invitation is there, and the account can take it back
	grace := i.signIn("grace@example.org")
	if !invitationPath.MatchString(grace.get("/buildings").Body) || !strings.Contains(grace.get("/account").Body, "You do not get invitations by mail") {
		t.Error("the account does not show it")
	}
	grace.post("/account/invitations", "wanted", "yes")
	send("grace@example.org")
	if n := i.mailed("grace@example.org"); n != 1 {
		t.Errorf("%d mails after taking it back", n)
	}
	i.browser().post("/invitation/stop") // without a link
	if n := i.count(`select count(*) from no_invitations`); n != 0 {
		t.Error("somebody without a link has stopped something")
	}
}

// Threat: somebody invites, waits for the mail and withdraws, so that nobody can stop it.
func TestStopAfterWithdrawal(t *testing.T) {
	i := start(t)
	owner := i.signIn("admin@example.org")
	building, _ := owner.create("House")
	owner.post("/buildings/"+building+"/invitations", "email", "grace@example.org", "role", "viewer")
	m := i.nextMail()
	ownerExec(i, `update invitations set revoked_at = now()`)
	person := i.browser()
	person.open(m)
	if a := person.post("/invitation/stop"); a.Location != "/invitation?stopped" || !strings.Contains(person.get(a.Location).Body, "gets no more invitations") {
		t.Errorf("%d %s", a.Status, a.Location)
	}
	if i.count(`select count(*) from no_invitations`) != 1 {
		t.Error("not stopped")
	}
}

// Threat: one account invites an address so often that the invitations of all others are held back.
func TestOneInviterLeavesRoom(t *testing.T) {
	i := start(t, open)
	bad, good := i.signInQuietly("bad@example.org"), i.signInQuietly("good@example.org")
	hers, _ := bad.create("Hers")
	house, _ := good.create("House")
	for day := range 5 {
		for range 3 {
			bad.post("/buildings/"+hers+"/invitations", "email", "victim@example.org", "role", "viewer")
		}
		if day == 0 || day == 3 {
			good.post("/buildings/"+house+"/invitations", "email", "victim@example.org", "role", "viewer")
			i.settled()
			if got := good.state(house, "victim@example.org"); got != "Handed to the mail server" {
				t.Errorf("day %d: %s", day+1, got)
			}
		}
		i.settled()
		ownerExec(i, `update rate_events set at = at - interval '25 hours'`)
	}
}

// Threat: the address of somebody who was erased for good stays in the list of mails.
func TestEraseTakesTheMails(t *testing.T) {
	i := start(t)
	boss := i.signIn("admin@example.org")
	boss.post("/admin/people", "email", "eve@example.org")
	i.settled()
	if n := i.count(`select count(*) from mail_outbox where recipient = 'eve@example.org'`); n == 0 {
		t.Fatal("no mail to begin with")
	}
	boss.post("/admin/accounts/"+i.account("eve@example.org")+"/erase", "email", "eve@example.org")
	if n := i.count(`select count(*) from mail_outbox where recipient = 'eve@example.org'`); n != 0 || strings.Contains(boss.get("/admin/mails").Body, "eve@example.org") {
		t.Errorf("%d mails are left", n)
	}
}

// Threat: whoever invites learns from the state which addresses have an account.
func TestStateDoesNotTellAccounts(t *testing.T) {
	i := start(t, open, proxied, func(c *config.Config) { c.Limits.MailsPerDay = 1000 })
	i.account("known@example.org")
	var seen [2][]string
	for n, email := range []string{"known@example.org", "other@example.org"} {
		for k := range 5 {
			b := i.signInQuietly(fmt.Sprintf("p%d-%d@example.org", n, k))
			house, _ := b.create("House")
			b.post("/buildings/"+house+"/invitations", "email", email, "role", "viewer")
			i.settled()
			seen[n] = append(seen[n], b.state(house, email))
		}
	}
	if a, b := strings.Join(seen[0], ","), strings.Join(seen[1], ","); a != b || seen[0][2] != "Handed to the mail server" || seen[0][3] != "Not sent" {
		t.Errorf("known %s\nother %s", a, b)
	}
}

func TestLetInMailsAreFollowed(t *testing.T) {
	i := start(t)
	boss := i.signIn("admin@example.org")
	boss.post("/admin/people", "email", "eve@example.org")
	i.nextMail()
	i.settled()
	page := boss.get("/admin/mails").Body
	if !strings.Contains(page, "eve@example.org") || !strings.Contains(page, "Has not signed in yet") || !strings.Contains(page, `action="/admin/people"`) {
		t.Errorf("the approval is not followed: %s", page)
	}
	i.signIn("eve@example.org")
	if page = boss.get("/admin/mails").Body; !strings.Contains(page, "Has signed in since") || strings.Contains(page, `action="/admin/people"`) {
		t.Error("the sign-in is not seen")
	}
	if a := i.person("bob@example.org").get("/admin/mails"); a.Status != 404 {
		t.Errorf("somebody else sees the mails: %d", a.Status)
	}
	if err := i.Store.As(t.Context(), store.Account(i.account("bob@example.org")), func(tx *store.Tx) error {
		if mails, err := tx.MailRecords(t.Context(), 10, 0); len(mails) > 0 || err != nil {
			t.Errorf("%v %v", mails, err)
		}
		if no, err := tx.WantsNoInvitations(t.Context(), "eve@example.org"); no || err != nil {
			t.Error("the list can be asked for others")
		}
		return nil
	}); err != nil {
		t.Error(err)
	}
}
