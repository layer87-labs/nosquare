package web_test

import (
	"archive/zip"
	"context"
	"encoding/json"
	"io"
	"regexp"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/internal/server/config"
	"github.com/layer87-labs/nosquare/internal/server/store"
)

func unzip(t testing.TB, data string) map[string]string {
	t.Helper()
	archive, err := zip.NewReader(strings.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range archive.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(r) // checks the checksum too
		if err != nil {
			t.Fatalf("%s: %v", f.Name, err)
		}
		files[f.Name] = string(content)
	}
	return files
}

func TestDownloadEverything(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	mine, first := ada.create("detached-house")
	i.join(ada, mine, "bob@example.org", "viewer")
	if a := ada.post("/buildings/"+mine+"/name", "name", "My ../ house"); a.Status != 303 {
		t.Fatal(a.Status)
	}
	row := `{"session": "2026-12-23-a", "observations": [{"kind": "distance", "from": "p-living-1", "to": "p-living-2", "value": 6402, "instrument": "laser"}]}`
	if a := ada.api("POST", "/buildings/"+mine+"/observations", []byte(row), "Content-Type", jsonType, "If-Match", `"`+first+`"`); a.Status != 201 {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	i.person("eve@example.org").create("terraced-house")

	a := ada.get("/account/export")
	if a.Status != 200 || a.Header.Get("Content-Type") != "application/zip" || !strings.Contains(a.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("%d %v", a.Status, a.Header)
	}
	files := unzip(t, a.Body)
	var account struct {
		Email string
		Log   []struct{ Action string }
	}
	if err := json.Unmarshal([]byte(files["account.json"]), &account); err != nil || account.Email != "ada@example.org" || len(account.Log) < 4 {
		t.Errorf("account: %v %+v", err, account)
	}
	const dir = "buildings/01-My-house/"
	var one, two struct{ Files map[string]string }
	_ = json.Unmarshal([]byte(files[dir+"history/0001.json"]), &one)
	_ = json.Unmarshal([]byte(files[dir+"history/0002.json"]), &two)
	if len(one.Files) == 0 || len(two.Files) != len(one.Files)+1 {
		t.Errorf("%d files in version 1, %d in version 2", len(one.Files), len(two.Files))
	}
	for path, hash := range two.Files {
		if files[dir+"building/"+path] == "" || files[dir+"history/files/"+hash] != files[dir+"building/"+path] {
			t.Errorf("%s is missing or differs", path)
		}
	}
	if !strings.Contains(files[dir+"building.json"], "bob@example.org") {
		t.Error("the members are missing")
	}
	for name, content := range files {
		if strings.Contains(name, "..") || strings.Contains(content, "eve@example.org") {
			t.Errorf("%s has something in it that does not belong to this person", name)
		}
	}
}

func TestCloseAnAccount(t *testing.T) {
	i := start(t, func(c *config.Config) { c.BackupDays = 14 })
	i.publish()
	ada := i.person("ada@example.org")
	alone, _ := ada.create("detached-house")
	shared, _ := ada.create("terraced-house")
	bob := i.join(ada, alone, "bob@example.org", "viewer")
	carol := i.join(ada, shared, "carol@example.org", "viewer")
	id := i.account("carol@example.org")
	i.count(`with o as (update accounts set building_limit = 5 returning 1) select count(*) from o`)
	if a := ada.post("/buildings/"+shared+"/members/"+id, "role", "owner"); a.Status != 303 {
		t.Fatal(a.Status)
	}
	i.nextMail()
	carol.post(regexp.MustCompile(`/invitations/[0-9a-f-]{36}`).FindString(carol.get("/buildings").Body), "action", "accept")
	token := i.exchange(ada.allow(i.ask(), true, alone)).Access

	if a := ada.get("/buildings/" + alone + "/delete"); a.Status != 200 || !strings.Contains(a.Body, "bob@example.org") || !strings.Contains(a.Body, "gone 14 days later") {
		t.Errorf("what is said before a building is deleted: %d", a.Status)
	}
	if a := bob.get("/buildings/" + alone + "/delete"); a.Status != 403 {
		t.Errorf("a viewer sees the page to delete: %d", a.Status)
	}
	page := ada.get("/account/close").Body
	for _, want := range []string{"is deleted for everybody, 1 other members lose it", "stays for the others", "gone 14 days later"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not say %q", want)
		}
	}
	if a := ada.post("/account/close", "email", "bob@example.org"); a.Status != 400 || !ada.signedIn() {
		t.Errorf("without the right address: %d", a.Status)
	}
	other := i.signIn("ada@example.org")
	if a := ada.post("/account/close", "email", " Ada@example.org"); a.Status != 200 || !strings.Contains(a.Body, "Your account is closed") {
		t.Fatalf("close: %d", a.Status)
	}
	if m := i.nextMail(); m.To != "ada@example.org" || !strings.Contains(m.Body, "copies in backups 14 days later") {
		t.Errorf("mail: %+v", m)
	}
	if ada.signedIn() || other.signedIn() || i.rpc("/mcp", token, `{}`).Status != 401 {
		t.Error("something still has access")
	}
	if bob.get("/buildings/"+alone).Status != 404 || carol.get("/buildings/"+shared).Status != 200 {
		t.Error("the wrong building is gone")
	}
	admin := i.signIn("admin@example.org")
	admin.post("/admin/accounts/"+i.account("ada@example.org"), "step", "limit", "limit", "3")
	admin.post("/admin/accounts/"+i.account("ada@example.org"), "step", "lock")
	if n := i.count(`select count(*) from accounts where status = 'disabled' and closed_at is not null and building_limit = 3`); n != 1 {
		t.Error("an administrator keeps a closed account from being erased")
	}
	// disabled by an administrator: the person cannot open it again
	if err := i.Store.As(context.Background(), store.Auth, func(tx *store.Tx) error {
		if known, may, err := tx.MaySignIn(context.Background(), "ada@example.org"); !known || may || err != nil {
			t.Errorf("sign in to a disabled account: %v %v %v", known, may, err)
		}
		if reopened, err := tx.ReopenAccount(context.Background(), "ada@example.org"); reopened || err != nil {
			t.Errorf("reopen a disabled account: %v %v", reopened, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	admin.post("/admin/accounts/"+i.account("ada@example.org"), "step", "unlock")
	if n := i.count(`select count(*) from accounts where status = 'closed' and closed_at is not null`); n != 1 {
		t.Error("enabling opens an account that its owner has closed")
	}

	ada = i.signIn("ada@example.org")
	if !ada.signedIn() || !strings.Contains(ada.get("/buildings").Body, "/buildings/"+alone+"/restore") {
		t.Fatal("the account does not come back")
	}
	if a := ada.post("/buildings/" + alone + "/restore"); a.Status != 303 || bob.get("/buildings/"+alone).Status != 200 {
		t.Errorf("bring the building back: %d", a.Status)
	}
	if ada.get("/buildings/"+shared).Status != 404 {
		t.Error("the building of somebody else came back too")
	}

	ada.post("/account/close", "email", "ada@example.org")
	i.count(`with a as (update accounts set closed_at = closed_at - interval '31 days' where status = 'closed' returning 1),
		b as (update buildings set deleted_at = deleted_at - interval '31 days' where deleted_at is not null returning 1) select count(*) from a, b`)
	if err := i.Store.As(context.Background(), store.System, func(tx *store.Tx) error { return tx.Sweep(context.Background()) }); err != nil {
		t.Fatal(err)
	}
	if n := i.count(`select count(*) from accounts where email = 'ada@example.org'`) + i.count(`select count(*) from buildings where id = '`+alone+`'`) +
		i.count(`select count(*) from blobs where building_id = '`+alone+`'`) + i.count(`select count(*) from access_requests where email = 'ada@example.org'`) +
		i.count(`select count(*) from audit_log where details::text like '%ada@example.org%'`); n != 0 {
		t.Errorf("%d rows are left after 30 days", n)
	}
	if carol.get("/buildings/"+shared).Status != 200 {
		t.Error("the shared building went too")
	}
}
