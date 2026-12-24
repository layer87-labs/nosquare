package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/layer87-labs/nosquare/internal/server/obs/obstest"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/testdb"
)

func owner(t *testing.T, db *testdb.DB, sql ...string) {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), db.OwnerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	for _, s := range sql {
		if _, err := conn.Exec(t.Context(), s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

const (
	person = `insert into accounts (id, email, disabled, closed_at) values (('00000000-0000-4000-8000-00000000000'||`
	house  = `insert into buildings (id, name, updated_at, deleted_at) values (('00000000-0000-4000-9000-00000000000'||`
)

func TestFiguresOfUse(t *testing.T) {
	db := testdb.New(t)
	a, b := `'00000000-0000-4000-8000-00000000000`, `'00000000-0000-4000-9000-00000000000`
	session := func(account, used, revoked string) string {
		return `insert into sessions (id, account_id, token_hash, last_used_at, expires_at, revoked_at) values (gen_random_uuid(), ` + a + account + `',
			sha256(gen_random_uuid()::text::bytea), now() - interval '` + used + `', now() + interval '1 day', ` + revoked + `)`
	}
	grant := func(account, activated, revoked, used string) string {
		return `insert into grants (id, account_id, client_id, client_name, redirect_uri, resource, may_write, code_hash, code_challenge, code_expires_at, activated_at, revoked_at, last_used_at)
			values (gen_random_uuid(), ` + a + account + `', 'c', 'c', 'c', 'c', false, sha256(gen_random_uuid()::text::bytea), 'c', now(), ` + activated + `, ` + revoked + `, ` + used + `)`
	}
	invitation := func(email, expires string) string {
		return `insert into invitations (id, building_id, email, role, token_hash, invited_by, expires_at) values (gen_random_uuid(), ` + b + `1', '` + email + `',
			'viewer', sha256(gen_random_uuid()::text::bytea), ` + a + `1', now() + interval '` + expires + `')`
	}
	signedIn := func(account, ago string) string {
		return `insert into audit_log (id, at, actor_kind, actor_id, action) values (gen_random_uuid(), now() - interval '` + ago + `', 'auth', ` + a + account + `', 'session.create')`
	}
	owner(t, db,
		// 1 today; 2 has signed out, 3 days ago; 3 only by AI, 20 days ago; 4 long ago; 5 locked, 6 closed, both today; 7 never
		person+`1)::uuid, '1@example.org', false, null)`, person+`2)::uuid, '2@example.org', false, null)`, person+`3)::uuid, '3@example.org', false, null)`,
		person+`4)::uuid, '4@example.org', false, null)`, person+`5)::uuid, '5@example.org', true, null)`, person+`6)::uuid, '6@example.org', false, now())`,
		person+`7)::uuid, '7@example.org', false, null)`,
		session("1", "1 hour", "null"), session("1", "2 days", "null"), session("5", "1 hour", "now()"), session("6", "1 hour", "null"),
		signedIn("2", "3 days"), signedIn("4", "40 days"),
		grant("3", "now()", "null", "now() - interval '20 days'"), grant("3", "now()", "null", "null"), grant("1", "now()", "now()", "null"),
		grant("2", "null", "null", "null"), grant("5", "now()", "null", "now()"),
		// 1 new and shared, 2 last changed 10 days ago, 3 long ago, 4 deleted
		house+`1)::uuid, 'x', now(), null)`, house+`2)::uuid, 'x', now() - interval '10 days', null)`,
		house+`3)::uuid, 'x', now() - interval '100 days', null)`, house+`4)::uuid, 'x', now(), now())`,
		`insert into building_members (building_id, account_id, role) values (`+b+`1', `+a+`1', 'owner'), (`+b+`1', `+a+`2', 'viewer'),
			(`+b+`2', `+a+`1', 'owner'), (`+b+`3', `+a+`1', 'owner'), (`+b+`4', `+a+`1', 'owner'), (`+b+`4', `+a+`2', 'viewer')`,
		invitation("8@example.org", "1 day"), invitation("9@example.org", "-1 day"),
	)
	sent := obstest.New(t)
	gauges(sent.Meter, db.Store, 2_000_000)
	first := sent.Metrics()
	for _, want := range []string{
		`nosquare.accounts{status="active"} 5`, `nosquare.accounts{status="disabled"} 1`, `nosquare.accounts{status="closed"} 1`,
		`nosquare.accounts.used{days="1"} 1`, `nosquare.accounts.used{days="7"} 2`, `nosquare.accounts.used{days="30"} 3`,
		`nosquare.accounts.with_ai 1`, `nosquare.buildings 3`, `nosquare.buildings.changed{days="7"} 1`, `nosquare.buildings.changed{days="30"} 2`,
		`nosquare.buildings.shared 1`, `nosquare.invitations.open 1`, `nosquare.storage.used 0`, `nosquare.storage.limit 2000000`,
	} {
		if !strings.Contains(first, "\n"+want+"\n") {
			t.Errorf("%s is missing in %s", want, first)
		}
	}

	// asked again within a minute, the database is left alone
	owner(t, db, `delete from buildings`)
	if again := sent.Metrics(); !strings.Contains(again, "\nnosquare.buildings 3\n") {
		t.Errorf("read twice in a minute: %s", again)
	}

	// nobody but the server itself and administrators can count
	for _, actor := range []store.Actor{store.Anonymous, store.Auth, store.Account("00000000-0000-4000-8000-000000000001")} {
		if err := db.Store.As(t.Context(), actor, func(tx *store.Tx) error {
			_, err := tx.InstanceCounts(t.Context())
			return err
		}); err == nil {
			t.Errorf("%s can count", actor.Kind())
		}
	}
}

// Without a database there is a gap and no zero: an alert on "nobody is left" must not go off.
func TestFiguresWithoutADatabase(t *testing.T) {
	db := testdb.New(t)
	sent := obstest.New(t)
	gauges(sent.Meter, db.Store, 1)
	db.Store.Close()
	if got := sent.Metrics(); strings.Contains(got, "nosquare.accounts") || !strings.Contains(got, "nosquare.storage.limit 1") {
		t.Errorf("%s", got)
	}
}

// Names as Prometheus and Mimir write them: dots become underscores, a unit goes behind, and a counter ends in _total.
func TestTheDashboardAsksForWhatThereIs(t *testing.T) {
	there := []string{"http_server_request_duration_seconds", "db_client_connection_count", "go_memory_used_bytes", "go_goroutine_count"}
	declared := regexp.MustCompile(`(Counter|Timer|Level|gauge|one)\((?:product\.MetricPrefix\+)?"([\w.]+)", "([^"]*)"`)
	err := filepath.WalkDir(".", func(path string, _ os.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		code, err := os.ReadFile(path)
		for _, m := range declared.FindAllStringSubmatch(string(code), -1) {
			name := "nosquare_" + strings.ReplaceAll(m[2], ".", "_")
			switch {
			case m[1] == "Counter":
				name += "_total"
			case m[1] == "Timer":
				name += "_seconds"
			case m[3] == "By":
				name += "_bytes"
			}
			there = append(there, name)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(there) < 20 {
		t.Fatalf("only found %q", there)
	}
	dashboard, err := os.ReadFile("../../deploy/grafana/nosquare.json")
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(dashboard) {
		t.Error("the dashboard is not JSON")
	}
	docs, err := os.ReadFile("../../docs/operations.md")
	if err != nil {
		t.Fatal(err)
	}
	names := regexp.MustCompile(`\b(nosquare|http_server|db_client|go)_[a-z_]+[a-z]\b`)
	asked := names.FindAllString(string(dashboard), -1)
	if len(asked) < 20 {
		t.Errorf("the dashboard asks for %d metrics", len(asked))
	}
	for _, name := range append(asked, regexp.MustCompile("`nosquare_[a-z_]+[a-z]").FindAllString(string(docs), -1)...) {
		name = strings.TrimPrefix(name, "`")
		if name == "nosquare_server" || name == "db_client_connection_state" { // a role of the database, a label
			continue
		}
		if !slices.Contains(there, strings.TrimSuffix(strings.TrimSuffix(name, "_bucket"), "_count")) && !slices.Contains(there, name) {
			t.Errorf("there is no %s", name)
		}
	}
}
