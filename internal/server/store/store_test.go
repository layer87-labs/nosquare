package store_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/testdb"
)

var limits = store.VersionLimits{StoredBytes: 20 << 20, PerDay: 200, Clients: 150, Versions: 500, Buildings: 10}

type world struct {
	*testdb.DB
	t testing.TB
}

func newWorld(t testing.TB) world { return world{testdb.New(t), t} }

func (w world) as(actor store.Actor, fn func(context.Context, *store.Tx) error) error {
	w.t.Helper()
	ctx := context.Background()
	return w.Store.As(ctx, actor, func(tx *store.Tx) error { return fn(ctx, tx) })
}

func (w world) must(actor store.Actor, fn func(context.Context, *store.Tx) error) {
	w.t.Helper()
	if err := w.as(actor, fn); err != nil {
		w.t.Fatal(err)
	}
}

// account returns the actor of a new account.
func (w world) account(email string) store.Actor {
	w.t.Helper()
	var p store.Person
	w.must(store.Auth, func(ctx context.Context, tx *store.Tx) (err error) {
		p, err = tx.EnsureAccount(ctx, email, "", "", "en", nil)
		return err
	})
	return store.Account(p.ID)
}

func (w world) building(owner store.Actor, files map[string][]byte) (id string, head store.Version) {
	w.t.Helper()
	w.must(owner, func(ctx context.Context, tx *store.Tx) (err error) {
		if id, err = tx.CreateBuilding(ctx, "House", 10); err != nil {
			return err
		}
		head, _, err = tx.AddVersion(ctx, version(id, "", files), limits)
		if err != nil {
			return err
		}
		return tx.PutGeometry(ctx, id, head.InputHash, "1", []byte(`{"format":"x"}`), []byte("{}"), "")
	})
	return id, head
}

func version(building, expected string, files map[string][]byte) store.NewVersion {
	return store.NewVersion{Building: building, Expected: expected, Files: files, InputHash: "in-" + expected, CoreVersion: "1",
		Summary: map[string]int{"rooms": 1}, Via: "web"}
}

func (w world) join(owner store.Actor, building, email, role string) store.Actor {
	w.t.Helper()
	member := w.account(email)
	if role == store.Owner { // owners are made of members
		w.join(owner, building, email, store.Viewer)
	}
	var id string
	w.must(owner, func(ctx context.Context, tx *store.Tx) (err error) {
		id, err = tx.Invite(ctx, building, email, role, store.Hash(email+role), time.Hour, 20)
		return err
	})
	w.must(member, func(ctx context.Context, tx *store.Tx) error {
		_, err := tx.AnswerInvitation(ctx, id, true, 10)
		return err
	})
	return member
}

func TestVersionsKeepEveryByte(t *testing.T) {
	w := newWorld(t)
	owner := w.account("owner@example.org")
	first := map[string][]byte{"nosquare.yaml": []byte("schema: 1\r\n\x00ü"), "observations/a.jsonl": []byte("{}\n"), "observations/b.jsonl": []byte("{}\n")}
	id, v1 := w.building(owner, first)
	second := map[string][]byte{"nosquare.yaml": first["nosquare.yaml"], "observations/a.jsonl": []byte("{}\n{}\n")}
	w.must(owner, func(ctx context.Context, tx *store.Tx) error {
		v2, created, err := tx.AddVersion(ctx, version(id, v1.ID, second), limits)
		if err != nil || !created || v2.Seq != 2 || v2.ParentID != v1.ID {
			t.Errorf("second version %+v, created %v, %v", v2, created, err)
		}
		for v, want := range map[*store.Version]map[string][]byte{&v1: first, &v2: second} {
			got, err := tx.Files(ctx, *v)
			if err != nil {
				return err
			}
			if len(got) != len(want) {
				t.Errorf("version %d has %d files, want %d", v.Seq, len(got), len(want))
			}
			for path := range want {
				if !bytes.Equal(got[path], want[path]) {
					t.Errorf("version %d, %s: %q, want %q", v.Seq, path, got[path], want[path])
				}
			}
		}
		return nil
	})
	// nosquare.yaml twice, two equal session files: three different contents
	if got := w.count(`select count(*) from blobs`); got != 3 {
		t.Errorf("%d blobs, want 3", got)
	}
	verified, err := store.Verify(t.Context(), w.OwnerURL)
	if err != nil || len(verified.Problems) != 0 || verified.Blobs != 3 || verified.Versions != 2 || verified.Geometries != 1 {
		t.Errorf("verify: %+v, %v", verified, err)
	}
	w.owner(`update blobs set data = (select data from blobs where raw_size = 3) where raw_size > 10`)
	if verified, err = store.Verify(t.Context(), w.OwnerURL); err != nil || len(verified.Problems) != 1 {
		t.Errorf("damaged content is not found: %+v, %v", verified, err)
	}
	w.owner(`update versions set manifest = jsonb_set(manifest, '{lost.yaml}', '{"hash": "ab", "size": 1}') where seq = 2`)
	if verified, err = store.Verify(t.Context(), w.OwnerURL); err != nil || len(verified.Problems) != 2 ||
		!strings.Contains(verified.Problems[1], "building "+id+", version 2 (") || !strings.Contains(verified.Problems[1], "the content ab of lost.yaml is missing") {
		t.Errorf("a missing content is not named: %+v, %v", verified, err)
	}
}

func (w world) count(sql string) (n int) {
	w.t.Helper()
	conn, err := pgx.Connect(context.Background(), w.OwnerURL)
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	if err := conn.QueryRow(context.Background(), sql).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

func (w world) owner(sql string) {
	w.t.Helper()
	conn, err := pgx.Connect(context.Background(), w.OwnerURL)
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	if _, err := conn.Exec(context.Background(), sql); err != nil {
		w.t.Fatal(err)
	}
}

func TestSecondWriterGetsAConflict(t *testing.T) {
	w := newWorld(t)
	owner := w.account("owner@example.org")
	id, head := w.building(owner, map[string][]byte{"a": []byte("1")})
	results := make(chan error, 2)
	for _, content := range []string{"2", "3"} {
		go func() {
			results <- w.as(owner, func(ctx context.Context, tx *store.Tx) error {
				_, _, err := tx.AddVersion(ctx, version(id, head.ID, map[string][]byte{"a": []byte(content)}), limits)
				return err
			})
		}()
	}
	a, b := <-results, <-results
	if (a == nil) == (b == nil) || !errors.Is(errors.Join(a, b), store.ErrConflict) {
		t.Errorf("results %v and %v, want one success and one conflict", a, b)
	}
}

func TestSameContentIsNoNewVersion(t *testing.T) {
	w := newWorld(t)
	owner := w.account("owner@example.org")
	files := map[string][]byte{"a": []byte("1")}
	id, head := w.building(owner, files)
	w.must(owner, func(ctx context.Context, tx *store.Tx) error {
		v, created, err := tx.AddVersion(ctx, version(id, head.ID, files), limits)
		if created || v.ID != head.ID {
			t.Errorf("version %s, created %v", v.ID, created)
		}
		return err
	})
}

// Row-level security has to hold when a query forgets its scope. The statements here have none on purpose.
func TestStrangerSeesNothingWithUnscopedSQL(t *testing.T) {
	w := newWorld(t)
	owner := w.account("owner@example.org")
	id, _ := w.building(owner, map[string][]byte{"nosquare.yaml": []byte("secret")})
	w.must(owner, func(ctx context.Context, tx *store.Tx) error {
		if err := tx.Audit(ctx, store.Origin{}, id, "building.create", "", nil); err != nil {
			return err
		}
		_, err := tx.Invite(ctx, id, "friend@example.org", store.Viewer, store.Hash("x"), time.Hour, 20)
		return err
	})
	w.must(store.Auth, func(ctx context.Context, tx *store.Tx) error {
		if err := tx.CreateLoginToken(ctx, store.LoginToken{Email: "owner@example.org", TokenHash: store.Hash("t"),
			CodeHash: store.Hash("c"), BrowserHash: store.Hash("b"), Valid: time.Hour}); err != nil {
			return err
		}
		return tx.CreateSession(ctx, owner.AccountID(), store.Hash("s"), "", time.Hour)
	})
	w.must(store.Anonymous, func(ctx context.Context, tx *store.Tx) error {
		if err := tx.AskForAccess(ctx, store.AccessRequest{Email: "new@example.org", Name: "New", Locale: "en"}); err != nil {
			return err
		}
		if err := tx.AddOAuthClient(ctx, store.OAuthClient{ID: store.NewID(), Name: "AI", RedirectURIs: []string{"http://127.0.0.1/"}}); err != nil {
			return err
		}
		return tx.Queue(ctx, store.Mail{Kind: store.MailSignIn, Recipient: "x@example.org"}, time.Hour)
	})
	w.connect(owner, id, true)
	w.must(owner, func(ctx context.Context, tx *store.Tx) error {
		return tx.SaveSheet(ctx, id, "0123abcd", []byte("{}"), limits)
	})
	stranger := w.account("stranger@example.org")

	conn, err := pgx.Connect(t.Context(), w.ServerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	as := func(kind, account, sql string) (n int, err error) {
		err = pgx.BeginFunc(t.Context(), conn, func(tx pgx.Tx) error {
			if _, err := tx.Exec(t.Context(), `select set_config('app.actor_kind', $1, true), set_config('app.account_id', $2, true)`,
				kind, account); err != nil {
				return err
			}
			if strings.HasPrefix(sql, "select") {
				return tx.QueryRow(t.Context(), sql).Scan(&n)
			}
			tag, err := tx.Exec(t.Context(), sql)
			n = int(tag.RowsAffected())
			if err == nil {
				err = tx.Rollback(t.Context())
			}
			return err
		})
		if errors.Is(err, pgx.ErrTxClosed) {
			err = nil
		}
		return n, err
	}

	tables := []string{"buildings", "building_members", "invitations", "blobs", "versions", "geometries", "audit_log",
		"access_requests", "login_tokens", "sessions", "mail_outbox", "oauth_clients", "grants", "grant_buildings", "grant_tokens", "confirmations", "sheets"}
	if got := w.count(`select count(*) from pg_class c join pg_namespace n on n.oid = c.relnamespace where n.nspname = 'public'
		and c.relkind = 'r' and not c.relrowsecurity and c.relname not in ('schema_migrations', 'rate_events')`); got != 0 {
		t.Errorf("%d tables have no row-level security", got)
	}
	for _, table := range tables {
		if all := w.count(`select count(*) from ` + table); all == 0 {
			t.Errorf("%s is empty, the test proves nothing", table)
		}
		for _, actor := range []struct{ kind, account string }{{"account", stranger.AccountID()}, {"anonymous", ""}, {"", ""},
			{"anonymous", owner.AccountID()}} {
			if table == "oauth_clients" && actor.kind == "account" {
				continue // whoever is asked for consent has to see the name; there is nothing of a person in it
			}
			if n, err := as(actor.kind, actor.account, `select count(*) from `+table); err != nil || n != 0 {
				t.Errorf("%q sees %d rows of %s (%v)", actor.kind, n, table, err)
			}
		}
	}
	if n, err := as("account", stranger.AccountID(), `select count(*) from accounts`); err != nil || n != 1 {
		t.Errorf("a stranger sees %d accounts, want only the own one (%v)", n, err)
	}
	for _, sql := range []string{`update buildings set name = 'x'`, `update buildings set deleted_at = now()`, `delete from building_members`,
		`update building_members set role = 'owner'`, `delete from versions`, `delete from blobs`, `delete from geometries`,
		`update versions set pinned = true`, `update invitations set revoked_at = now()`, `delete from sessions`,
		`update sessions set revoked_at = now()`, `update grants set revoked_at = now()`, `delete from grant_buildings`, `delete from sheets`, `update sheets set created_at = now()`} {
		if n, err := as("account", stranger.AccountID(), sql); err != nil || n != 0 {
			t.Errorf("%s: %d rows, %v", sql, n, err)
		}
		if n, err := as("account", owner.AccountID(), sql); err == nil && n == 0 && !strings.HasPrefix(sql, "delete from building_members") {
			t.Errorf("%s changes nothing for the owner either, the test proves nothing", sql)
		}
	}
	// steps that no actor of the server may take
	for _, sql := range []string{`update accounts set is_admin = true`, `update accounts set building_limit = 1000`,
		`update audit_log set action = 'x'`, `delete from audit_log`, `insert into buildings (id, name) values (gen_random_uuid(), 'x')`,
		`insert into building_members (building_id, account_id, role) select '` + id + `', '` + stranger.AccountID() + `', 'owner'`,
		`update versions set manifest = '{}'`, `update blobs set data = ''`, `alter table blobs disable row level security`,
		`update invitations set email = 'stranger@example.org'`, `update grants set may_write = true`, `update grants set may_create = true`, `update grant_buildings set building_id = building_id`,
		`update sheets set record = ''`, `insert into sheets (building_id, id, account_id, record, raw_size) values ('` + id + `', '0123abce', '` + stranger.AccountID() + `', '', 0)`} {
		for _, kind := range []string{"account", "auth", "system"} {
			if _, err := as(kind, stranger.AccountID(), sql); err == nil || !strings.Contains(err.Error(), "42501") {
				t.Errorf("%s as %s: %v, want no permission", sql, kind, err)
			}
		}
	}
}

func TestServerRefusesAPowerfulRole(t *testing.T) {
	db := testdb.New(t)
	if s, err := store.Open(t.Context(), db.OwnerURL); err == nil {
		s.Close()
		t.Error("the owner of the tables was accepted")
	}
	if s, err := store.Open(t.Context(), os.Getenv("NOSQUARE_TEST_DATABASE_URL")); err == nil {
		s.Close()
		t.Error("a superuser was accepted")
	}
}

func TestMigrateTwiceAndReady(t *testing.T) {
	db := testdb.Empty(t)
	s, err := store.Open(t.Context(), db.ServerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Ready(t.Context()); err == nil || !strings.Contains(err.Error(), "nosquare db migrate") {
		t.Errorf("ready without tables: %v", err)
	}
	for i, want := range []int{1, 0} {
		applied, err := store.Migrate(t.Context(), db.OwnerURL, db.ServerURL)
		if err != nil || (len(applied) > 0) != (want > 0) {
			t.Errorf("run %d applied %v, %v", i, applied, err)
		}
	}
	if err := s.Ready(t.Context()); err != nil {
		t.Error(err)
	}
	if _, err := store.Migrate(t.Context(), db.OwnerURL, db.OwnerURL); err == nil {
		t.Error("the owner was accepted as the role of the server")
	}
}

func TestRoles(t *testing.T) {
	w := newWorld(t)
	owner := w.account("owner@example.org")
	id, head := w.building(owner, map[string][]byte{"a": []byte("1")})
	editor := w.join(owner, id, "editor@example.org", store.Editor)
	viewer := w.join(owner, id, "viewer@example.org", store.Viewer)

	type step struct {
		name                    string
		do                      func(context.Context, *store.Tx) error
		viewer, editor, ownerIs error
	}
	rollback := errors.New("rolled back")
	for _, s := range []step{
		{"read", func(ctx context.Context, tx *store.Tx) error { _, err := tx.Files(ctx, head); return err }, nil, nil, nil},
		{"write", func(ctx context.Context, tx *store.Tx) error {
			_, _, err := tx.AddVersion(ctx, version(id, head.ID, map[string][]byte{"a": []byte("2")}), limits)
			return err
		}, store.ErrForbidden, nil, nil},
		{"rename", func(ctx context.Context, tx *store.Tx) error { return tx.RenameBuilding(ctx, id, "x") }, store.ErrForbidden, nil, nil},
		{"pin", func(ctx context.Context, tx *store.Tx) error { return tx.Pin(ctx, id, head.ID, true) }, store.ErrForbidden, nil, nil},
		{"delete", func(ctx context.Context, tx *store.Tx) error { return tx.DeleteBuilding(ctx, id) }, store.ErrForbidden, store.ErrForbidden, nil},
		{"invite a viewer", func(ctx context.Context, tx *store.Tx) error {
			_, err := tx.Invite(ctx, id, "n@example.org", store.Viewer, store.Hash("n"), time.Hour, 20)
			return err
		}, store.ErrForbidden, nil, nil},
		{"invite an editor", func(ctx context.Context, tx *store.Tx) error {
			_, err := tx.Invite(ctx, id, "n@example.org", store.Editor, store.Hash("n"), time.Hour, 20)
			return err
		}, store.ErrForbidden, store.ErrForbidden, nil},
		{"change a role", func(ctx context.Context, tx *store.Tx) error {
			return tx.SetRole(ctx, id, viewer.AccountID(), store.Editor)
		}, store.ErrForbidden, store.ErrForbidden, nil},
		{"make an owner without asking", func(ctx context.Context, tx *store.Tx) error {
			return tx.SetRole(ctx, id, viewer.AccountID(), store.Owner)
		}, store.ErrForbidden, store.ErrForbidden, store.ErrForbidden},
	} {
		for _, who := range []struct {
			name  string
			actor store.Actor
			want  error
		}{{"viewer", viewer, s.viewer}, {"editor", editor, s.editor}, {"owner", owner, s.ownerIs},
			{"stranger", w.account("stranger@example.org"), store.ErrNotFound}} {
			if s.name == "read" && who.name == "stranger" {
				continue // reading blobs directly gives an empty result, checked elsewhere
			}
			err := w.as(who.actor, func(ctx context.Context, tx *store.Tx) error { return errors.Join(s.do(ctx, tx), rollback) })
			if who.want == nil && err.Error() != rollback.Error() || who.want != nil && !errors.Is(err, who.want) {
				t.Errorf("%s as %s: %v, want %v", s.name, who.name, err, who.want)
			}
		}
	}

	remove := func(actor, target store.Actor) error {
		return w.as(actor, func(ctx context.Context, tx *store.Tx) error { return tx.RemoveMember(ctx, id, target.AccountID()) })
	}
	if err := remove(editor, viewer); !errors.Is(err, store.ErrForbidden) {
		t.Errorf("an editor removes a viewer: %v", err)
	}
	if err := remove(owner, owner); !errors.Is(err, store.ErrLastOwner) {
		t.Errorf("the last owner leaves: %v", err)
	}
	if err := remove(viewer, viewer); err != nil {
		t.Errorf("a viewer leaves: %v", err)
	}
	if err := remove(owner, editor); err != nil {
		t.Errorf("the owner removes an editor: %v", err)
	}
}

func TestTwoOwnersCannotRemoveEachOther(t *testing.T) {
	w := newWorld(t)
	a := w.account("a@example.org")
	id, _ := w.building(a, map[string][]byte{"a": []byte("1")})
	b := w.join(a, id, "b@example.org", store.Owner)
	var ready, done sync.WaitGroup
	ready.Add(2)
	errs := make([]error, 2)
	for i, pair := range [][2]store.Actor{{a, b}, {b, a}} {
		done.Go(func() {
			errs[i] = w.as(pair[0], func(ctx context.Context, tx *store.Tx) error {
				_, err := tx.Building(ctx, id)
				ready.Done()
				ready.Wait()
				return errors.Join(err, tx.RemoveMember(ctx, id, pair[1].AccountID()))
			})
		})
	}
	done.Wait()
	if owners := w.count(`select count(*) from building_members where role = 'owner'`); owners != 1 {
		t.Errorf("%d owners are left, want 1 (%v)", owners, errs)
	}
}

func TestInvitationNeedsTheInvitedAddressAndAnInviterWithRights(t *testing.T) {
	w := newWorld(t)
	owner := w.account("owner@example.org")
	id, _ := w.building(owner, map[string][]byte{"a": []byte("1")})
	editor := w.join(owner, id, "editor@example.org", store.Editor)
	var invitation string
	w.must(editor, func(ctx context.Context, tx *store.Tx) (err error) {
		invitation, err = tx.Invite(ctx, id, "friend@example.org", store.Viewer, store.Hash("secret"), time.Hour, 20)
		return err
	})
	answer := func(who store.Actor) error {
		return w.as(who, func(ctx context.Context, tx *store.Tx) error {
			_, err := tx.AnswerInvitation(ctx, invitation, true, 10)
			return err
		})
	}
	if err := answer(w.account("thief@example.org")); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("another address accepts: %v", err)
	}
	w.must(owner, func(ctx context.Context, tx *store.Tx) error { return tx.RemoveMember(ctx, id, editor.AccountID()) })
	if err := answer(w.account("friend@example.org")); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("an invitation of a removed editor still works: %v", err)
	}
}

func TestQuotas(t *testing.T) {
	w := newWorld(t)
	owner := w.account("owner@example.org")
	id, head := w.building(owner, map[string][]byte{"a": []byte("1")})
	quota := func(err error) string {
		var q *store.QuotaError
		if errors.As(err, &q) {
			return q.Quota
		}
		return ""
	}
	add := func(l store.VersionLimits) error {
		return w.as(owner, func(ctx context.Context, tx *store.Tx) error {
			_, _, err := tx.AddVersion(ctx, version(id, head.ID, map[string][]byte{"a": []byte("22222222")}), l)
			return err
		})
	}
	if got := quota(add(store.VersionLimits{StoredBytes: 50, PerDay: 200, Versions: 500, Buildings: 10})); got != "stored_bytes" {
		t.Errorf("stored bytes: %q", got)
	}
	if got := quota(add(store.VersionLimits{StoredBytes: 1 << 20, PerDay: 1, Versions: 500, Buildings: 10})); got != "versions_per_day" {
		t.Errorf("versions per day: %q", got)
	}
	// ten at the same time with room for two more
	var group sync.WaitGroup
	for range 10 {
		group.Go(func() {
			_ = w.as(owner, func(ctx context.Context, tx *store.Tx) error { _, err := tx.CreateBuilding(ctx, "x", 3); return err })
		})
	}
	group.Wait()
	if got := w.count(`select count(*) from buildings`); got != 3 {
		t.Errorf("%d buildings, want 3", got)
	}
}

func TestDeletedVersionGivesItsSpaceBack(t *testing.T) {
	w := newWorld(t)
	owner := w.account("owner@example.org")
	id, v1 := w.building(owner, map[string][]byte{"a": []byte("only in one"), "b": []byte("in both")})
	var v2 store.Version
	w.must(owner, func(ctx context.Context, tx *store.Tx) (err error) {
		v2, _, err = tx.AddVersion(ctx, version(id, v1.ID, map[string][]byte{"b": []byte("in both")}), limits)
		return err
	})
	remove := func(v store.Version) error {
		return w.as(owner, func(ctx context.Context, tx *store.Tx) error { return tx.DeleteVersion(ctx, id, v.ID) })
	}
	if err := remove(v2); !errors.Is(err, store.ErrConflict) {
		t.Errorf("the head was deleted: %v", err)
	}
	if err := remove(v1); err != nil {
		t.Fatal(err)
	}
	if got := w.count(`select count(*) from blobs`); got != 1 {
		t.Errorf("%d blobs are left, want 1", got)
	}
	if got, want := w.count(`select stored_bytes - (select sum(pg_column_size(manifest) + pg_column_size(summary) + length(message)) from versions) from buildings`), len(store.Pack([]byte("in both"))); got != want {
		t.Errorf("stored bytes %d, want %d", got, want)
	}
}

func TestDeletedBuildingIsGoneForMembersAndCanComeBack(t *testing.T) {
	w := newWorld(t)
	owner := w.account("owner@example.org")
	id, head := w.building(owner, map[string][]byte{"a": []byte("1")})
	viewer := w.join(owner, id, "viewer@example.org", store.Viewer)
	w.must(owner, func(ctx context.Context, tx *store.Tx) error { return tx.DeleteBuilding(ctx, id) })
	for name, actor := range map[string]store.Actor{"owner": owner, "viewer": viewer} {
		if err := w.as(actor, func(ctx context.Context, tx *store.Tx) error { _, err := tx.Version(ctx, id, head.ID); return err }); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s still reads it: %v", name, err)
		}
	}
	if err := w.as(viewer, func(ctx context.Context, tx *store.Tx) error { return tx.RestoreBuilding(ctx, id, 10) }); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a viewer restores it: %v", err)
	}
	w.must(owner, func(ctx context.Context, tx *store.Tx) error { return tx.RestoreBuilding(ctx, id, 10) })
	w.must(viewer, func(ctx context.Context, tx *store.Tx) error { _, err := tx.Version(ctx, id, head.ID); return err })
}

// The plan (docs/server.md, Growth) promises these sizes.
func TestExamplesNeedLittleSpace(t *testing.T) {
	w := newWorld(t)
	owner := w.account("owner@example.org")
	for _, name := range []string{"detached-house", "terraced-house", "office"} {
		root := filepath.Join("..", "..", "..", "examples", name)
		files := map[string][]byte{}
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || strings.Contains(path, "derived") {
				return err
			}
			data, err := os.ReadFile(path)
			relative, _ := filepath.Rel(root, path)
			files[filepath.ToSlash(relative)] = data
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		geometry, err := os.ReadFile(filepath.Join(root, "derived", "geometry.json"))
		if err != nil {
			t.Fatal(err)
		}
		id, _ := w.building(owner, files)
		w.must(owner, func(ctx context.Context, tx *store.Tx) error {
			b, err := tx.Building(ctx, id)
			t.Logf("%s: %d files, %d kB input, %d kB geometry", name, len(files), b.StoredBytes/1000, len(store.Pack(geometry))/1000)
			if limit := map[string]int64{"office": 400_000}[name]; b.StoredBytes > max(limit, 60_000) {
				t.Errorf("%s takes %d bytes", name, b.StoredBytes)
			}
			return err
		})
	}
}

func unpacked(t *testing.T, packed []byte) []byte {
	t.Helper()
	reader, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// Printing is allowed to people who may only look, so it must cost nobody else a sheet and count as storage.
func TestSheetsOfOthersStayAndCount(t *testing.T) {
	w := newWorld(t)
	ada := w.account("ada@example.org")
	id, _ := w.building(ada, map[string][]byte{"nosquare.yaml": []byte("x")})
	save := func(who store.Actor, sheet string, record []byte, allowed store.VersionLimits) error {
		return w.Store.As(t.Context(), who, func(tx *store.Tx) error { return tx.SaveSheet(t.Context(), id, sheet, record, allowed) })
	}
	stored := func() int { return w.count(`select stored_bytes from buildings`) }
	before := stored()
	if err := save(ada, "0000000a", []byte("mine"), limits); err != nil {
		t.Fatal(err)
	}
	for v := range 3 {
		viewer := w.join(ada, id, fmt.Sprintf("viewer%d@example.org", v), store.Viewer)
		for n := range 25 {
			if err := save(viewer, fmt.Sprintf("%07d%d", n, v), []byte("theirs"), limits); err != nil {
				t.Fatal(err)
			}
		}
	}
	w.must(ada, func(ctx context.Context, tx *store.Tx) error {
		all, err := tx.Sheets(ctx, id)
		if err != nil || len(all) != 1+3*20 || string(unpacked(t, all["0000000a"])) != "mine" {
			t.Errorf("%d sheets, %v", len(all), err)
		}
		return nil
	})
	if got, want := stored()-before, w.count(`select sum(length(record)) from sheets`); got != want || want == 0 {
		t.Errorf("%d bytes counted, %d stored", got, want)
	}
	noise := make([]byte, 300<<10)
	_, _ = rand.Read(noise)
	full := stored()
	var quota *store.QuotaError
	if err := save(ada, "0000000b", noise, store.VersionLimits{StoredBytes: int64(full) + 1000, Buildings: 10}); !errors.As(err, &quota) || stored() != full {
		t.Errorf("a full building: %v, %d bytes more", err, stored()-full)
	}
	for _, sheet := range []string{"0000000b", "0000000c", "0000000d"} { // one person takes half a megabyte at most
		if err := save(ada, sheet, noise, limits); err != nil {
			t.Fatal(err)
		}
	}
	if n := w.count(`select count(*) from sheets where length(record) > 100000`); n != 1 {
		t.Errorf("%d large records are kept", n)
	}
	w.must(ada, func(ctx context.Context, tx *store.Tx) error {
		b, err := tx.Building(ctx, id)
		if err != nil {
			return err
		}
		_, _, err = tx.AddVersion(ctx, version(id, b.HeadID, map[string][]byte{"nosquare.yaml": []byte("y")}), limits)
		return err
	})
	if got, want := stored(), w.count(`select sum(length(record)) from sheets`); got < want {
		t.Errorf("after a new version %d bytes are counted, sheets alone take %d", got, want)
	}
}

func TestSheetsAreKeptForAWhile(t *testing.T) {
	w := newWorld(t)
	ada, bob := w.account("ada@example.org"), w.account("bob@example.org")
	id, _ := w.building(ada, map[string][]byte{"nosquare.yaml": []byte("x")})
	w.must(ada, func(ctx context.Context, tx *store.Tx) error {
		return tx.SaveSheet(ctx, id, "00000000", []byte("first"), limits)
	})
	w.must(ada, func(ctx context.Context, tx *store.Tx) error {
		return tx.SaveSheet(ctx, id, "00000001", []byte("again"), limits)
	})
	for n := 2; n <= 20; n++ {
		w.must(ada, func(ctx context.Context, tx *store.Tx) error {
			return tx.SaveSheet(ctx, id, fmt.Sprintf("%08d", n), []byte("x"), limits)
		})
	}
	w.must(ada, func(ctx context.Context, tx *store.Tx) error {
		return tx.SaveSheet(ctx, id, "00000001", []byte("again"), limits)
	}) // is the latest now
	w.must(ada, func(ctx context.Context, tx *store.Tx) error {
		return tx.SaveSheet(ctx, id, "00000021", []byte("x"), limits)
	})
	w.must(ada, func(ctx context.Context, tx *store.Tx) error {
		all, err := tx.Sheets(ctx, id)
		if err != nil || len(all) != 20 || string(unpacked(t, all["00000001"])) != "again" || all["00000000"] != nil || all["00000021"] == nil {
			t.Errorf("%d sheets: %v, %v", len(all), slices.Sorted(maps.Keys(all)), err)
		}
		return nil
	})
	if err := w.Store.As(t.Context(), bob, func(tx *store.Tx) error { return tx.SaveSheet(t.Context(), id, "00000099", nil, limits) }); !errors.Is(err, store.ErrForbidden) {
		t.Errorf("a stranger remembers a sheet: %v", err)
	}
}
