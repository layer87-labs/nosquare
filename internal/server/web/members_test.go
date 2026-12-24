package web_test

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/internal/server/config"
	"github.com/layer87-labs/nosquare/internal/server/mail"
)

var invitationLink = regexp.MustCompile(`/invitation#(\S+)`)

// open does what a browser does with the link of an invitation: what stands behind the "#" goes into a form.
func (b *browser) open(m mail.Message) answer {
	b.i.t.Helper()
	if page := b.get("/invitation"); !strings.Contains(page.Body, `action="/invitation" data-unwrap`) {
		b.i.t.Errorf("a page without the form: %d", page.Status)
	}
	b.post("/invitation", "token", invitationLink.FindStringSubmatch(m.Body)[1])
	return b.get("/invitation")
}

const jsonType = "application/json"

// join invites an address over the pages and accepts, the way people do it.
func (i *instance) join(owner *browser, building, email, role string) *browser {
	i.t.Helper()
	if a := owner.post("/buildings/"+building+"/invitations", "email", email, "role", role); a.Status != 303 {
		i.t.Fatalf("invite: %d %s", a.Status, a.Body)
	}
	i.nextMail()
	guest := i.signIn(email)
	accept := regexp.MustCompile(`/invitations/[0-9a-f-]{36}`).FindString(guest.get("/buildings").Body)
	if a := guest.post(accept, "action", "accept"); a.Location != "/buildings/"+building {
		i.t.Fatalf("accept: %d %s", a.Status, a.Location)
	}
	return guest
}

func TestInvitation(t *testing.T) {
	i := start(t)
	owner := i.signIn("admin@example.org")
	building, _ := owner.create("Secret%20House")
	if a := owner.post("/buildings/"+building+"/invitations", "email", " Grace@Example.org ", "role", "viewer"); a.Status != 303 {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	m := i.nextMail()
	// names are chosen freely: the building is named in the text, not in the subject, and mail.Name keeps links out of it
	if m.To != "grace@example.org" || strings.Contains(m.Subject, "Secret House") || !strings.Contains(m.Body, "Secret House") ||
		!strings.Contains(m.Body, "You can look at the building.") || !strings.Contains(m.Body, "admin@example.org") || m.HTML == "" {
		t.Errorf("mail to %s: %s", m.To, m.Body)
	}
	if page := i.browser().open(m); page.Status != 200 || !strings.Contains(page.Body, "Secret House") {
		t.Errorf("page of the link: %d", page.Status)
	}
	if page := i.browser().get("/invitation?token=" + invitationLink.FindStringSubmatch(m.Body)[1]); !strings.Contains(page.Body, "Secret House") {
		t.Errorf("a link as in mails before 0.5.0: %d", page.Status)
	}
	// threat: a stolen link. It shows what it is about and gives nothing to another account.
	thief := i.person("thief@example.org")
	id := field(t, thief.api("GET", "/invitations", nil), "none") // decodes, has no such field
	if id != "" || strings.Contains(thief.get("/buildings").Body, "Secret House") {
		t.Error("the invitation is offered to somebody else")
	}
	grace := i.signIn("grace@example.org") // has no account and never asked for one: the invitation is enough
	offer := regexp.MustCompile(`/invitations/[0-9a-f-]{36}`).FindString(grace.get("/buildings").Body)
	if a := thief.post(offer, "action", "accept"); a.Status != 404 {
		t.Errorf("the thief accepts: %d", a.Status)
	}
	if a := thief.get("/buildings/" + building); a.Status != 404 {
		t.Errorf("the thief sees the building: %d", a.Status)
	}
	if a := grace.get("/buildings/" + building); a.Status != 404 {
		t.Errorf("before accepting: %d", a.Status)
	}
	if a := grace.post(offer, "action", "accept"); a.Location != "/buildings/"+building {
		t.Errorf("accept: %d", a.Status)
	}
	if a := grace.get("/buildings/" + building); a.Status != 200 {
		t.Errorf("after accepting: %d", a.Status)
	}
	// whoever invited hears of it; grace signed in with a mail of her own before
	told := i.nextMail()
	for told.To != "admin@example.org" {
		told = i.nextMail()
	}
	if !strings.Contains(told.Body, "grace@example.org has accepted") || !strings.Contains(told.Body, "/buildings/"+building) {
		t.Errorf("told: %s", told.Body)
	}
	if a := grace.post(offer, "action", "accept"); a.Status != 404 {
		t.Errorf("a second time: %d", a.Status)
	}
	if a := i.browser().open(m); a.Status != 410 || strings.Contains(a.Body, "House") {
		t.Errorf("the used link: %d", a.Status)
	}
}

// Whoever signs in from the page of an invitation has accepted it. Nothing else that leads through a sign-in does that.
func TestSigningInAcceptsTheInvitation(t *testing.T) {
	i := start(t)
	owner := i.signIn("admin@example.org")
	building, _ := owner.create("House")
	invite := func(email string) (id, next string) {
		a := owner.api("POST", "/buildings/"+building+"/invitations", []byte(`{"email": "`+email+`", "role": "viewer"}`), "Content-Type", jsonType)
		page := i.browser().open(i.nextMail()).Body
		return field(t, a, "id"), regexp.MustCompile(`name="next" value="([^"]+)"`).FindStringSubmatch(page)[1]
	}
	enter := func(email, next string) (*browser, string) {
		ownerExec(i, `delete from rate_events`) // the limit of mails to one address is not what this is about
		b := i.browser()
		b.post("/sign-in", "email", email, "next", next)
		return b, b.post("/sign-in/link", "token", token(i.signInMail())).Location
	}
	_, next := invite("grace@example.org")
	grace, to := enter("grace@example.org", next)
	if to != "/buildings/"+building || grace.get(to).Status != http.StatusOK {
		t.Errorf("after signing in: %s", to)
	}
	if _, to := enter("grace@example.org", next); to != "/buildings" {
		t.Errorf("a second time: %s", to)
	}
	// threat: whoever has invited knows the number of the invitation and sends a link that signs in and accepts
	id, next := invite("hedy@example.org")
	for _, made := range []string{"/invitation/accepted?by=" + id, "/invitation/accepted?by=", "/invitations/" + id} {
		if _, to := enter("hedy@example.org", made); strings.HasPrefix(to, "/buildings/") {
			t.Errorf("%s leads to %s", made, to)
		}
	}
	// threat: a stolen invitation, used with an account of one's own
	i.person("thief@example.org")
	if thief, to := enter("thief@example.org", next); to != "/buildings" || thief.get("/buildings/"+building).Status != http.StatusNotFound {
		t.Errorf("the thief gets to %s", to)
	}
	if hedy, _ := enter("hedy@example.org", ""); hedy.get("/buildings/"+building).Status != http.StatusNotFound {
		t.Error("accepted without a word")
	}
	if a := grace.get(next); a.Location != "/buildings" {
		t.Errorf("opened by hand: %d %s", a.Status, a.Location)
	}
}

func TestWithdrawnInvitation(t *testing.T) {
	i := start(t)
	owner := i.signIn("admin@example.org")
	building, _ := owner.create("House")
	a := owner.api("POST", "/buildings/"+building+"/invitations", []byte(`{"email": "grace@example.org", "role": "editor"}`), "Content-Type", jsonType)
	id, m := field(t, a, "id"), i.nextMail()
	if a := owner.api("DELETE", "/buildings/"+building+"/invitations/"+id, nil); a.Status != 204 {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if a := i.browser().open(m); a.Status != 410 || strings.Contains(a.Body, "House") {
		t.Errorf("link: %d", a.Status)
	}
	i.browser().post("/sign-in", "email", "grace@example.org")
	i.settled()
	if n := i.count(`select count(*) from mail_outbox where kind = 'sign_in' and recipient = 'grace@example.org' and result = 'refused'`); n != 1 {
		t.Error("the address may still sign in")
	}
}

// TestRoles tries every step as every role. 204, 200 and 201 mean allowed, 403 not in this role, 404 no member.
func TestRoles(t *testing.T) {
	i := start(t)
	owner := i.signIn("admin@example.org")
	building, first := owner.create("House")
	path := "/buildings/" + building
	editor, viewer := i.join(owner, building, "editor@example.org", "editor"), i.join(owner, building, "viewer@example.org", "viewer")
	other := i.join(owner, building, "other@example.org", "viewer")
	people := map[string]*browser{"owner": owner, "editor": editor, "viewer": viewer, "stranger": i.person("stranger@example.org")}
	otherID := i.account("other@example.org")
	n := 0
	for _, step := range []struct {
		name, method, path string
		body               func() []byte
		kind               string
		want               map[string]int
	}{
		{"read", "GET", path, nil, "", map[string]int{"viewer": 200, "editor": 200, "owner": 200, "stranger": 404}},
		{"geometry", "GET", path + "/versions/" + first + "/geometry", nil, "", map[string]int{"viewer": 200, "editor": 200, "owner": 200, "stranger": 404}},
		{"members", "GET", path + "/members", nil, "", map[string]int{"viewer": 200, "editor": 200, "owner": 200, "stranger": 404}},
		{"rename", "PATCH", path, func() []byte { return []byte(`{"name": "X"}`) }, jsonType, map[string]int{"viewer": 403, "editor": 200, "owner": 200, "stranger": 404}},
		{"upload", "POST", path + "/versions", func() []byte {
			n++
			return archive(t, "detached-house", map[string]string{fmt.Sprintf("observations/2026-12-22-%c.jsonl", 'p'+n): ""})
		}, "application/zip", map[string]int{"viewer": 403, "editor": 201, "owner": 201, "stranger": 404}},
		{"pin", "PUT", path + "/versions/" + first + "/pin", nil, "", map[string]int{"viewer": 403, "editor": 204, "owner": 204, "stranger": 404}},
		{"invite a viewer", "POST", path + "/invitations", func() []byte { return []byte(`{"email": "a@example.org", "role": "viewer"}`) }, jsonType, map[string]int{"viewer": 403, "editor": 201, "owner": 201, "stranger": 404}},
		{"invite an editor", "POST", path + "/invitations", func() []byte { return []byte(`{"email": "b@example.org", "role": "editor"}`) }, jsonType, map[string]int{"viewer": 403, "editor": 403, "owner": 201, "stranger": 404}},
		{"see invitations", "GET", path + "/invitations", nil, "", map[string]int{"viewer": 403, "editor": 200, "owner": 200, "stranger": 404}},
		{"see the log", "GET", path + "/audit", nil, "", map[string]int{"viewer": 403, "editor": 403, "owner": 200, "stranger": 404}},
		{"change a role", "PATCH", path + "/members/" + otherID, func() []byte { return []byte(`{"role": "editor"}`) }, jsonType, map[string]int{"viewer": 403, "editor": 403, "owner": 204, "stranger": 404}},
		{"remove somebody", "DELETE", path + "/members/" + otherID, nil, "", map[string]int{"viewer": 403, "editor": 403, "owner": 204, "stranger": 404}},
		{"delete", "DELETE", path, nil, "", map[string]int{"viewer": 403, "editor": 403, "stranger": 404}},
	} {
		for _, who := range []string{"stranger", "viewer", "editor", "owner"} {
			want, tested := step.want[who]
			if !tested {
				continue
			}
			var body []byte
			if step.body != nil {
				body = step.body()
			}
			head := strings.Trim(owner.api("GET", path, nil).Header.Get("ETag"), `"`)
			if a := people[who].api(step.method, step.path, body, "Content-Type", step.kind, "If-Match", head); a.Status != want {
				t.Errorf("%s as %s: %d, want %d %.200s", step.name, who, a.Status, want, a.Body)
			}
		}
	}
	if a := other.get("/buildings/" + building); a.Status != 404 {
		t.Errorf("a removed member still gets %d", a.Status)
	}
	// nobody becomes an owner by invitation, and nobody raises their own role
	if a := owner.api("POST", path+"/invitations", []byte(`{"email": "c@example.org", "role": "owner"}`), "Content-Type", jsonType); a.Status != 400 {
		t.Errorf("invite an owner: %d", a.Status)
	}
	if a := editor.api("PATCH", path+"/members/"+i.account("editor@example.org"), []byte(`{"role": "owner"}`), "Content-Type", jsonType); a.Status != 403 {
		t.Errorf("an editor makes themselves owner: %d", a.Status)
	}
}

func TestLastOwnerStaysAndEveryStepIsLogged(t *testing.T) {
	i := start(t)
	owner := i.signIn("admin@example.org")
	building, _ := owner.create("House")
	path := "/buildings/" + building
	me := i.account("admin@example.org")
	if a := owner.post(path+"/members/"+me, "action", "remove"); a.Status != http.StatusConflict {
		t.Errorf("the last owner leaves: %d", a.Status)
	}
	i.account("grace@example.org") // approved, so that they may own a building
	guest := i.join(owner, building, "grace@example.org", "viewer")
	grace := i.account("grace@example.org")
	if a := owner.post(path+"/members/"+grace, "role", "owner"); a.Status != 303 {
		t.Fatalf("make owner: %d", a.Status)
	}
	if a := guest.get(path); strings.Contains(a.Body, path+"/delete") {
		t.Error("an owner before they have agreed")
	}
	offer := invitationPath.FindString(guest.get("/buildings").Body)
	if a := guest.post(offer, "action", "accept"); a.Location != path {
		t.Fatalf("accept to be owner: %d", a.Status)
	}
	if a := owner.post(path+"/members/"+me, "action", "remove"); a.Location != "/buildings" {
		t.Errorf("leave: %d %s", a.Status, a.Location)
	}
	if a := owner.get(path); a.Status != 404 {
		t.Errorf("after leaving: %d", a.Status)
	}
	log := guest.api("GET", path+"/audit", nil)
	var actions []string
	for _, m := range regexp.MustCompile(`"action":"([^"]+)"`).FindAllStringSubmatch(log.Body, -1) {
		actions = append(actions, m[1])
	}
	slices.Reverse(actions)
	if got := strings.Join(actions, " "); got != "building.create version.create invitation.create invitation.accept invitation.create invitation.accept member.leave" {
		t.Errorf("log: %s", got)
	}
	if page := guest.get(path + "/log"); page.Status != 200 || strings.Contains(page.Body, "log.") {
		t.Errorf("page of the log: %d, or a text is missing", page.Status)
	}
}

// Threat: invitations as a way to send mail to strangers.
func TestInvitationLimits(t *testing.T) {
	i := start(t, func(c *config.Config) { c.Limits.InvitationsPerDay = 5 })
	owner := i.signIn("admin@example.org")
	building, _ := owner.create("House")
	invite := func(email string) answer {
		return owner.api("POST", "/buildings/"+building+"/invitations", []byte(`{"email": "`+email+`", "role": "viewer"}`), "Content-Type", jsonType)
	}
	for n, want := range []int{201, 201, 429} {
		if a := invite("grace@example.org"); a.Status != want {
			t.Errorf("invitation %d of one address: %d, want %d", n+1, a.Status, want)
		}
	}
	for n, want := range []int{201, 201, 201, 429} {
		if a := invite(fmt.Sprintf("p%d@example.org", n)); a.Status != want {
			t.Errorf("invitation %d of the account: %d, want %d %s", n+3, a.Status, want, a.Body)
		}
	}
	if n := i.count(`select count(*) from mail_outbox where kind = 'invitation'`); n != 5 {
		t.Errorf("%d mails, want 5", n)
	}
	if n := i.count(`select count(*) from invitations where email = 'grace@example.org' and revoked_at is null`); n != 1 {
		t.Errorf("%d open invitations to one address, want 1", n)
	}
}
