package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/layer87-labs/nosquare/internal/server/store"
)

// connect gives an AI client access to a building and returns it as an actor, with a preview that waits for an answer.
func (w world) connect(owner store.Actor, building string, write bool) store.Actor {
	w.t.Helper()
	code := []byte(store.NewID())
	w.must(owner, func(ctx context.Context, tx *store.Tx) error {
		_, err := tx.CreateGrant(ctx, store.Grant{ClientID: "c", ClientName: "AI", RedirectURI: "http://127.0.0.1/", Resource: "http://x/mcp", MayWrite: write,
			Buildings: []string{building}}, code, "challenge", time.Minute)
		return err
	})
	var grant store.Grant
	w.must(store.Auth, func(ctx context.Context, tx *store.Tx) (err error) {
		var ok bool
		grant, ok, err = tx.TakeCode(ctx, code, func(store.Grant, string) bool { return true },
			store.Tokens{Access: []byte(store.NewID()), Refresh: []byte(store.NewID()), AccessValid: time.Hour, RefreshValid: time.Hour})
		if !ok {
			w.t.Error("the code does not work")
		}
		return err
	})
	client := store.Client(owner.AccountID(), grant.ID)
	w.must(client, func(ctx context.Context, tx *store.Tx) error {
		return tx.AskConfirmation(ctx, []byte(store.NewID()), []byte("request"), time.Minute)
	})
	return client
}

// Threat: an AI client gets hold of more than the content of its buildings, even with SQL of its own.
func TestAClientReachesOnlyItsBuildings(t *testing.T) {
	w := newWorld(t)
	owner := w.account("owner@example.org")
	mine, _ := w.building(owner, map[string][]byte{"nosquare.yaml": []byte("one")})
	other, _ := w.building(owner, map[string][]byte{"nosquare.yaml": []byte("two")})
	w.must(owner, func(ctx context.Context, tx *store.Tx) error {
		_, err := tx.Invite(ctx, mine, "friend@example.org", store.Viewer, store.Hash("x"), time.Hour, 20)
		return err
	})
	w.join(owner, mine, "member@example.org", store.Viewer)
	reader, writer := w.connect(owner, mine, false), w.connect(owner, mine, true)

	conn, err := pgx.Connect(t.Context(), w.ServerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	as := func(a store.Actor, sql string) (n int, err error) {
		tx, err := conn.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(t.Context()) }()
		if _, err := tx.Exec(t.Context(), `select set_config('app.actor_kind', 'grant', true), set_config('app.account_id', $1, true), set_config('app.grant_id', $2, true)`,
			a.AccountID(), a.GrantID()); err != nil {
			t.Fatal(err)
		}
		tag, err := tx.Exec(t.Context(), sql)
		return int(tag.RowsAffected()), err
	}
	for sql, want := range map[string]int{
		`select 1 from buildings`: 1, `select 1 from versions`: 1, `select 1 from blobs`: 1,
		`select 1 from versions where building_id = '` + other + `'`: 0,
		`select 1 from accounts where email = 'member@example.org'`:  0,
		`select 1 from invitations`:                                  0, `select 1 from sessions`: 0, `select 1 from grant_tokens`: 0, `select 1 from audit_log`: 0,
	} {
		for _, client := range []store.Actor{reader, writer} {
			if n, err := as(client, sql); err != nil || n != want {
				t.Errorf("%s: %d rows, want %d (%v)", sql, n, want, err)
			}
		}
	}
	for _, sql := range []string{`delete from versions`, `delete from building_members`, `update building_members set role = 'owner'`, `update buildings set deleted_at = now()`,
		`update grants set revoked_at = null`, `insert into grant_buildings (grant_id, building_id) values ('` + writer.GrantID() + `', '` + other + `')`} {
		if n, err := as(writer, sql); err == nil && n != 0 {
			t.Errorf("%s changes %d rows", sql, n)
		}
	}
	change := func(a store.Actor) error {
		return w.Store.As(t.Context(), a, func(tx *store.Tx) error {
			b, err := tx.Building(t.Context(), mine)
			if err != nil {
				return err
			}
			n := version(mine, b.HeadID, map[string][]byte{"nosquare.yaml": []byte("new")})
			n.Via, n.Client = "mcp", "AI"
			_, _, err = tx.AddVersion(t.Context(), n, limits)
			return err
		})
	}
	if err := change(reader); !errors.Is(err, store.ErrForbidden) {
		t.Errorf("a client that may only read writes: %v", err)
	}
	if err := change(writer); err != nil {
		t.Errorf("a client that may write: %v", err)
	}

	// Threat: an AI client in a loop pushes out the history that a person could go back to.
	small := limits
	small.Versions = 3
	add := func(a store.Actor, text string) error {
		return w.Store.As(t.Context(), a, func(tx *store.Tx) error {
			b, err := tx.Building(t.Context(), mine)
			if err != nil {
				return err
			}
			n := version(mine, b.HeadID, map[string][]byte{"nosquare.yaml": []byte(text)})
			if a.Kind() == "grant" {
				n.Via, n.Client = "mcp", "AI"
			}
			_, _, err = tx.AddVersion(t.Context(), n, small)
			return err
		})
	}
	for _, text := range []string{"3", "4", "5", "6"} {
		if err := add(writer, text); err != nil {
			t.Errorf("version %s: %v", text, err)
		}
	}
	if n := w.count(`select count(*) from versions where building_id = '` + mine + `' and via = 'web'`); n != 1 {
		t.Errorf("%d versions of the person are left, want 1", n)
	}
	if err := add(owner, "7"); err != nil {
		t.Error(err)
	}
	if n := w.count(`select count(*) from versions where building_id = '` + mine + `'`); n != 3 {
		t.Errorf("%d versions, want 3", n)
	}
}

// Threat: a client creates buildings although the person has not allowed that.
func TestOnlyAPermittedClientCreates(t *testing.T) {
	w := newWorld(t)
	ada := w.account("ada@example.org")
	id, _ := w.building(ada, map[string][]byte{"nosquare.yaml": []byte("x")})
	client := w.connect(ada, id, true)
	if err := w.as(client, func(ctx context.Context, tx *store.Tx) error { _, err := tx.CreateBuilding(ctx, "X", 10); return err }); !errors.Is(err, store.ErrForbidden) {
		t.Errorf("created: %v", err)
	}
	if err := w.as(client, func(ctx context.Context, tx *store.Tx) error {
		may, err := tx.MayOwnMore(ctx, 10)
		if may {
			t.Error("may own more")
		}
		return err
	}); err != nil {
		t.Error(err)
	}
	if n := w.count(`select count(*) from buildings`); n != 1 {
		t.Errorf("%d buildings", n)
	}
}
