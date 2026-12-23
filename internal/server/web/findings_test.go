package web_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/internal/server/config"
)

// The threats in this file were found in a security review of the finished steps.

var invitationPath = regexp.MustCompile(`/invitations/[0-9a-f-]{36}`)

func (b *browser) invite(building, email, role string) answer {
	return b.api("POST", "/buildings/"+building+"/invitations", []byte(`{"email": "`+email+`", "role": "`+role+`"}`), "Content-Type", jsonType)
}

// Threat: a member who was removed comes back with a second invitation.
func TestRemovedMemberStaysOut(t *testing.T) {
	i := start(t)
	owner := i.signIn("admin@example.org")
	building, _ := owner.create("House")
	path := "/buildings/" + building
	editor := i.join(owner, building, "editor@example.org", "editor")
	if a := owner.invite(building, "grace@example.org", "editor"); a.Status != 201 {
		t.Fatal(a.Status, a.Body)
	}
	i.nextMail()
	if a := editor.invite(building, "grace@example.org", "viewer"); a.Status != 409 || field(t, a, "code") != "E_INVITED" {
		t.Errorf("an editor invites beside the owner: %d %s", a.Status, a.Body)
	}
	if n := i.count(`select count(*) from invitations where email = 'grace@example.org' and accepted_at is null and revoked_at is null`); n != 1 {
		t.Errorf("%d open invitations, want 1", n)
	}
	guest := i.signIn("grace@example.org")
	if a := guest.post(invitationPath.FindString(guest.get("/buildings").Body), "action", "accept"); a.Status != 303 {
		t.Fatal(a.Status)
	}
	// an offer that is still open when the member is removed
	grace := i.account("grace@example.org")
	if a := owner.api("PATCH", path+"/members/"+grace, []byte(`{"role": "owner"}`), "Content-Type", jsonType); a.Status != 202 {
		t.Fatal(a.Status, a.Body)
	}
	offer := invitationPath.FindString(guest.get("/buildings").Body)
	if a := owner.api("DELETE", path+"/members/"+grace, nil); a.Status != 204 {
		t.Fatal(a.Status, a.Body)
	}
	if a := guest.post(offer, "action", "accept"); a.Status != 404 {
		t.Errorf("the offer still works: %d", a.Status)
	}
	if a := guest.api("GET", path, nil); a.Status != 404 {
		t.Errorf("the removed member is in again: %d", a.Status)
	}
}

// Threat: somebody is made the owner of a building without asking, which uses up their limit.
func TestOwnershipNeedsConsent(t *testing.T) {
	i := start(t, func(c *config.Config) { c.Limits.Buildings = 1 })
	owner := i.signIn("admin@example.org")
	building, _ := owner.create("House")
	i.person("grace@example.org")
	grace := i.join(owner, building, "grace@example.org", "viewer")
	role := []byte(`{"role": "owner"}`)
	if a := owner.api("PATCH", "/buildings/"+building+"/members/"+i.account("grace@example.org"), role, "Content-Type", jsonType); a.Status != 202 {
		t.Fatal(a.Status, a.Body)
	}
	if a := grace.api("GET", "/buildings/"+building, nil); field(t, a, "role") != "viewer" {
		t.Errorf("before they agree: %s", a.Body)
	}
	if a := grace.api("POST", "/buildings?name=Own", archive(t, "detached-house", nil), "Content-Type", "application/zip"); a.Status != 201 {
		t.Errorf("a building of their own: %d %s", a.Status, a.Body)
	}
	if a := grace.post(invitationPath.FindString(grace.get("/buildings").Body), "action", "accept"); a.Status != 403 {
		t.Errorf("one building more than the limit: %d", a.Status)
	}
	if a := grace.api("GET", "/buildings/"+building, nil); field(t, a, "role") != "viewer" {
		t.Errorf("after the refusal: %s", a.Body)
	}
}

// Threat: an invitation leads around the approval of accounts.
func TestInvitedPeopleOwnNothingUntilApproved(t *testing.T) {
	i := start(t)
	owner := i.signIn("admin@example.org")
	building, _ := owner.create("House")
	guest := i.join(owner, building, "grace@example.org", "editor")
	create := func() answer {
		return guest.api("POST", "/buildings?name=Own", archive(t, "detached-house", nil), "Content-Type", "application/zip")
	}
	if a := create(); a.Status != 403 || field(t, a, "code") != "E_NO_OWN_BUILDINGS" {
		t.Errorf("a building of their own: %d %s", a.Status, a.Body)
	}
	if a := guest.get("/buildings/new"); a.Status != 403 {
		t.Errorf("the form: %d", a.Status)
	}
	if a := guest.post("/buildings/"+building+"/new", "head", "x"); a.Status == 404 {
		t.Errorf("work on the building they were invited to: %d", a.Status)
	}
	page := guest.get("/buildings").Body
	if !strings.Contains(page, `action="/buildings/ask"`) || strings.Contains(page, `href="/buildings/new"`) {
		t.Error("the page does not offer to ask, or offers to add a building")
	}
	if a := guest.post("/buildings/ask"); a.Status != 303 {
		t.Fatalf("ask: %d", a.Status)
	}
	if page := guest.get("/buildings").Body; strings.Contains(page, `action="/buildings/ask"`) || !strings.Contains(page, "We have your request") {
		t.Error("the page does not say that the request is there")
	}
	request := regexp.MustCompile(`/admin/requests/[0-9a-f-]{36}`).FindString(owner.get("/admin").Body)
	if a := owner.post(request, "decision", "approve"); a.Status != 303 {
		t.Fatalf("approve: %d", a.Status)
	}
	if a := create(); a.Status != 201 {
		t.Errorf("after the approval: %d %s", a.Status, a.Body)
	}
}

// Threat: a stranger uses up the invitations of an address, so that nobody else can invite it.
func TestAddressIsNotBlockedForOthers(t *testing.T) {
	i := start(t)
	owner := i.signIn("admin@example.org")
	building, _ := owner.create("House")
	mallory := i.person("mallory@example.org")
	hers, _ := mallory.create("M")
	for n, want := range []int{201, 201, 201, 429} {
		if a := mallory.invite(hers, "grace@example.org", "viewer"); a.Status != want {
			t.Errorf("invitation %d: %d, want %d", n+1, a.Status, want)
		}
	}
	if a := owner.invite(building, "grace@example.org", "viewer"); a.Status != 201 {
		t.Errorf("somebody else invites: %d %s", a.Status, a.Body)
	}
}

// Threat: answers kept for repeated requests fill the database.
func TestSavedAnswersHaveALimit(t *testing.T) {
	i := start(t, func(c *config.Config) { c.Limits.Answers = 5; c.Limits.AnswerBytes = 300_000 })
	owner := i.signIn("admin@example.org")
	files := map[string]string{}
	for n := range 450 {
		files[fmt.Sprintf("observations/2026-01-01-%s%03d.jsonl", strings.Repeat("x", 60), n)] = ""
	}
	data := archive(t, "detached-house", files)
	a := owner.api("POST", "/buildings?name=H", data, "Content-Type", "application/zip")
	if a.Status != 201 {
		t.Fatalf("%d %.300s", a.Status, a.Body)
	}
	building, head := field(t, a, "building"), field(t, a, "id")
	again := func(n int) answer {
		return owner.api("POST", "/buildings/"+building+"/versions", data, "Content-Type", "application/zip", "If-Match", head, "Idempotency-Key", fmt.Sprintf("key-%08d", n))
	}
	for n := range 6 { // some 90 kB each
		if a := again(n); a.Status != 200 {
			t.Fatalf("%d %.300s", a.Status, a.Body)
		}
	}
	if kept := i.count(`select sum(length(response))::int from idempotency_keys`); kept > 300_000 || kept < 200_000 {
		t.Errorf("%d bytes of saved answers, want at most 300,000", kept)
	}
	if a := again(5); a.Status != 200 {
		t.Errorf("the latest answer again: %d", a.Status)
	}
	for n := range 8 {
		if a := owner.api("POST", "/buildings/"+building+"/invitations", []byte(`{"email": "nobody", "role": "viewer"}`), "Content-Type", jsonType, "Idempotency-Key", fmt.Sprintf("bad-%08d", n)); a.Status != 400 {
			t.Fatal(a.Status)
		}
		i.account(fmt.Sprintf("p%d@example.org", n))
		if a := owner.api("POST", "/buildings/"+building+"/invitations", fmt.Appendf(nil, `{"email": "p%d@example.org", "role": "viewer"}`, n), "Content-Type", jsonType, "Idempotency-Key", fmt.Sprintf("new-%08d", n)); a.Status != 201 {
			t.Fatal(a.Status, a.Body)
		}
	}
	if n := i.count(`select count(*) from idempotency_keys`); n != 5 {
		t.Errorf("%d saved answers, want 5", n)
	}
}
