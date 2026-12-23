package store_test

// Cases found by a security review. Each one failed before it was fixed, or guards a protection no other test did.

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/layer87-labs/nosquare/internal/server/store"
)

// deleting a building frees its place at once but keeps its bytes, and nothing ever erases them.
func TestDeletedBuildingsCountUntilTheyAreErased(t *testing.T) {
	w := newWorld(t)
	owner := w.account("owner@example.org")
	round := func() error {
		noise := make([]byte, 1<<20)
		_, _ = rand.Read(noise)
		return w.as(owner, func(ctx context.Context, tx *store.Tx) error {
			id, err := tx.CreateBuilding(ctx, "House", 1)
			if err != nil {
				return err
			}
			if _, _, err := tx.AddVersion(ctx, version(id, "", map[string][]byte{"a": noise}),
				store.VersionLimits{StoredBytes: 5 << 19, PerDay: 5, Versions: 500, Buildings: 1}); err != nil {
				return err
			}
			return tx.DeleteBuilding(ctx, id)
		})
	}
	if err := errors.Join(round(), round()); err != nil {
		t.Fatal(err)
	}
	var quota *store.QuotaError
	if err := round(); !errors.As(err, &quota) || quota.Quota != "account_bytes" {
		t.Errorf("a third megabyte at a limit of 2.5: %v", err)
	}
	sweep := func() {
		w.must(store.System, func(ctx context.Context, tx *store.Tx) error { return tx.Sweep(ctx) })
	}
	w.owner(`update buildings set deleted_at = now() - interval '29 days'`)
	sweep()
	if n := w.count(`select count(*) from buildings`); n != 2 {
		t.Errorf("%d buildings after 29 days, want 2", n)
	}
	w.owner(`update buildings set deleted_at = now() - interval '31 days'`)
	sweep()
	if n := w.count(`select (select count(*) from buildings) + (select count(*) from blobs) + (select count(*) from versions)`); n != 0 {
		t.Errorf("%d rows after 31 days", n)
	}
	if err := round(); err != nil {
		t.Errorf("after erasing: %v", err)
	}
}

// restoring ignores the limit.
func TestRestoreKeepsTheLimit(t *testing.T) {
	w := newWorld(t)
	owner := w.account("owner@example.org")
	var first string
	err := w.as(owner, func(ctx context.Context, tx *store.Tx) (err error) {
		if first, err = tx.CreateBuilding(ctx, "A", 1); err != nil {
			return err
		}
		if err = tx.DeleteBuilding(ctx, first); err != nil {
			return err
		}
		if _, err = tx.CreateBuilding(ctx, "B", 1); err != nil {
			return err
		}
		return tx.RestoreBuilding(ctx, first, 1)
	})
	var quota *store.QuotaError
	if !errors.As(err, &quota) || quota.Quota != "buildings" {
		t.Errorf("restored over the limit: %v", err)
	}
}

// Results do not count as stored bytes, so there must not be many of them, whatever is pinned.
func TestABuildingKeepsSixResultsAtMost(t *testing.T) {
	w := newWorld(t)
	owner := w.account("owner@example.org")
	head := ""
	var id string
	w.must(owner, func(ctx context.Context, tx *store.Tx) (err error) {
		id, err = tx.CreateBuilding(ctx, "A", 1)
		return err
	})
	for n := range 20 {
		noise := make([]byte, 1<<19)
		_, _ = rand.Read(noise)
		w.must(owner, func(ctx context.Context, tx *store.Tx) error {
			nv := version(id, head, map[string][]byte{"a": []byte(fmt.Sprint(n))})
			v, _, err := tx.AddVersion(ctx, nv, store.VersionLimits{StoredBytes: 1 << 20, PerDay: 200, Versions: 500, Buildings: 10})
			if err != nil {
				return err
			}
			head = v.ID
			if err := tx.Pin(ctx, id, v.ID, true); err != nil {
				return err
			}
			return tx.PutGeometry(ctx, id, v.InputHash, "1", noise, []byte("{}"), "")
		})
	}
	if n := w.count(`select count(*) from geometries`); n > 6 {
		t.Errorf("%d results of 20 pinned versions are kept", n)
	}
}

func rawAs(w world, kind, account, sql string) error {
	conn, err := pgx.Connect(context.Background(), w.ServerURL)
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	return pgx.BeginFunc(context.Background(), conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(context.Background(), `select set_config('app.actor_kind', $1, true), set_config('app.account_id', $2, true)`, kind, account); err != nil {
			return err
		}
		_, err := tx.Exec(context.Background(), sql)
		return err
	})
}

// sync_admins asks nobody who is calling.
func TestOnlyTheServerMakesAdmins(t *testing.T) {
	w := newWorld(t)
	person := w.account("person@example.org")
	_ = rawAs(w, "account", person.AccountID(), `select sync_admins(array['person@example.org'])`)
	if n := w.count(`select count(*) from accounts where is_admin`); n != 0 {
		t.Error("a transaction of an ordinary account made it an administrator")
	}
}

// a revoked invitation can be opened again by whoever sent it.
func TestRevokedInvitationStaysRevoked(t *testing.T) {
	w := newWorld(t)
	owner := w.account("owner@example.org")
	id, _ := w.building(owner, map[string][]byte{"a": []byte("a")})
	w.must(owner, func(ctx context.Context, tx *store.Tx) error {
		inv, err := tx.Invite(ctx, id, "x@example.org", store.Viewer, store.Hash("x"), 3600e9, 20)
		if err != nil {
			return err
		}
		return tx.RevokeInvitation(ctx, id, inv)
	})
	_ = rawAs(w, "account", owner.AccountID(), `update invitations set revoked_at = null`)
	if n := w.count(`select count(*) from invitations where revoked_at is null`); n != 0 {
		t.Error("open again")
	}
}

// Actors do not leak over the pool, also after errors.
func TestNoActorLeaksOverThePool(t *testing.T) {
	w := newWorld(t)
	owner := w.account("owner@example.org")
	w.building(owner, map[string][]byte{"a": []byte("a")})
	for n := range 60 {
		_ = w.as(owner, func(ctx context.Context, tx *store.Tx) error {
			if b, err := tx.Buildings(ctx); err != nil || len(b) != 1 {
				t.Errorf("owner: %d %v", len(b), err)
			}
			if n%2 == 0 {
				return errors.New("rolled back")
			}
			return nil
		})
		for _, other := range []store.Actor{store.Anonymous, {}, store.Auth, store.System, store.Account("")} {
			_ = w.as(other, func(ctx context.Context, tx *store.Tx) error {
				if _, err := tx.Building(ctx, "00000000-0000-7000-8000-000000000000"); !errors.Is(err, store.ErrNotFound) {
					t.Error(err)
				}
				if v, _ := tx.DeletedBuildings(ctx); len(v) != 0 {
					t.Error("leak")
				}
				return nil
			})
		}
	}
}

// Every SECURITY DEFINER function fixes its search_path and none is open to PUBLIC.
func TestDefinerFunctions(t *testing.T) {
	w := newWorld(t)
	if n := w.count(`select count(*) from pg_proc p join pg_namespace n on n.oid = p.pronamespace where n.nspname = 'public' and p.prosecdef
		and not coalesce(array_to_string(p.proconfig, ',') like '%search_path=public, pg_temp%', false)`); n != 0 {
		t.Errorf("%d without search_path", n)
	}
	if n := w.count(`select count(*) from pg_proc p join pg_namespace n on n.oid = p.pronamespace where n.nspname = 'public'
		and has_function_privilege('public', p.oid, 'execute')`); n != 0 {
		t.Errorf("%d open to PUBLIC", n)
	}
	if n := w.count(`select count(*) from pg_namespace where nspname='public' and has_schema_privilege('public', oid, 'create')`); n != 0 {
		t.Error("PUBLIC may create in schema public")
	}
}

// Fails when the admin check is removed from administer_account.
func TestAdministerNeedsAnAdministrator(t *testing.T) {
	w := newWorld(t)
	person, other := w.account("person@example.org"), w.account("other@example.org")
	if err := w.as(person, func(ctx context.Context, tx *store.Tx) error {
		return tx.Administer(ctx, other.AccountID(), "disabled", nil)
	}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("%v", err)
	}
	if n := w.count(`select count(*) from accounts where status = 'disabled'`); n != 0 {
		t.Error("an ordinary account disabled another one")
	}
}

// The actor must end with the transaction, not with the connection: behind a transaction pooler the next one to use the
// connection may be somebody else.
func TestActorEndsWithTheTransaction(t *testing.T) {
	w := newWorld(t)
	w.must(w.account("owner@example.org"), func(ctx context.Context, tx *store.Tx) error { return nil })
	for _, conn := range w.Store.Pool().AcquireAllIdle(t.Context()) {
		var kind, account string
		if err := conn.QueryRow(t.Context(), `select coalesce(current_setting('app.actor_kind', true), ''),
			coalesce(current_setting('app.account_id', true), '')`).Scan(&kind, &account); err != nil || kind != "" || account != "" {
			t.Errorf("a pooled connection still acts as %q %q (%v)", kind, account, err)
		}
		conn.Release()
	}
}

// Many versions with hardly any change: what grows is the list of files each one has.
func TestListsOfFilesCountAsStored(t *testing.T) {
	w := newWorld(t)
	owner := w.account("owner@example.org")
	files := map[string][]byte{}
	for n := range 500 {
		files[fmt.Sprintf("observations/%04d.jsonl", n)] = []byte(fmt.Sprint(n))
	}
	var id, head string
	w.must(owner, func(ctx context.Context, tx *store.Tx) (err error) {
		id, err = tx.CreateBuilding(ctx, "A", 1)
		return err
	})
	for n := range 50 {
		files["observations/0000.jsonl"] = []byte(fmt.Sprint("x", n))
		w.must(owner, func(ctx context.Context, tx *store.Tx) error {
			v, _, err := tx.AddVersion(ctx, version(id, head, files), store.VersionLimits{StoredBytes: 20 << 20, PerDay: 200, Versions: 500, Buildings: 1})
			head = v.ID
			return err
		})
	}
	real, counted := w.count(`select sum(pg_column_size(manifest)) from versions`), w.count(`select stored_bytes from buildings`)
	t.Logf("50 versions: manifests take %d bytes, stored_bytes says %d", real, counted)
	if counted < real {
		t.Error("the lists of files are outside the quota")
	}
}

// The next attempt must not begin while a slow relay is still busy with this one, which may take 30 seconds.
func TestClaimedMailIsNotDueAgainSoon(t *testing.T) {
	w := newWorld(t)
	w.must(store.System, func(ctx context.Context, tx *store.Tx) error {
		if err := tx.Queue(ctx, store.Mail{Kind: store.MailApproval, Recipient: "ada@example.org"}, 24*time.Hour); err != nil {
			return err
		}
		_, err := tx.ClaimMail(ctx)
		return err
	})
	if n := w.count(`select count(*) from mail_outbox where send_after > now() + interval '45 seconds'`); n != 1 {
		t.Error("the mail is due again too early")
	}
}

func TestOldestVersionsGoFirst(t *testing.T) {
	w := newWorld(t)
	owner := w.account("owner@example.org")
	id, v1 := w.building(owner, map[string][]byte{"a": []byte("1")})
	head := v1.ID
	add := func(content string) error {
		return w.as(owner, func(ctx context.Context, tx *store.Tx) error {
			v, _, err := tx.AddVersion(ctx, version(id, head, map[string][]byte{"a": []byte(content)}),
				store.VersionLimits{StoredBytes: 1 << 20, PerDay: 200, Versions: 3, Buildings: 1})
			if err == nil {
				head = v.ID
			}
			return err
		})
	}
	pin := func(seq string) { w.owner(`update versions set pinned = true where seq in (` + seq + `)`) }
	pin("1")
	for _, content := range []string{"2", "3", "4", "5"} {
		if err := add(content); err != nil {
			t.Fatal(err)
		}
	}
	// 1 is pinned, 4 and 5 are the latest; the files of 2 and 3 went with them
	if n := w.count(`select sum(case when seq in (1, 4, 5) then 1 else 100 end) + (select count(*) * 1000 from blobs) from versions`); n != 3003 {
		t.Errorf("versions and files: %d, want 3003", n)
	}
	pin("4, 5")
	var quota *store.QuotaError
	if err := add("6"); !errors.As(err, &quota) || quota.Quota != "versions" {
		t.Errorf("everything is pinned: %v", err)
	}
}

// Threat: an AI client that writes a lot pushes out what people have made.
func TestAutomaticVersionsGoFirst(t *testing.T) {
	w := newWorld(t)
	owner := w.account("owner@example.org")
	id, v1 := w.building(owner, map[string][]byte{"a": []byte("1")})
	head := v1.ID
	add := func(content string, automatic bool) error {
		return w.as(owner, func(ctx context.Context, tx *store.Tx) error {
			n := version(id, head, map[string][]byte{"a": []byte(content)})
			if n.Automatic = automatic; automatic {
				n.Via = "mcp"
			}
			v, _, err := tx.AddVersion(ctx, n, store.VersionLimits{StoredBytes: 1 << 20, PerDay: 200, Clients: 150, Automatic: 4, Versions: 4, Buildings: 1})
			if err == nil {
				head = v.ID
			}
			return err
		})
	}
	for n, automatic := range []bool{false, true, true, true, false, true} { // versions 2 to 7
		if err := add(strconv.Itoa(n+2), automatic); err != nil {
			t.Fatal(err)
		}
	}
	// 1, 2 and 6 are by people; of the automatic ones only the latest is left
	if n := w.count(`select sum(case when seq in (1, 2, 6, 7) then 1 else 100 end) from versions`); n != 4 {
		t.Errorf("versions: %d, want 4", n)
	}
	// those that are gone still count for the day
	var quota *store.QuotaError
	if err := add("8", true); !errors.As(err, &quota) || quota.Quota != "automatic_per_day" {
		t.Errorf("a fifth automatic version: %v", err)
	}
	if err := add("8", false); err != nil {
		t.Errorf("a person: %v", err)
	}
	// 1, 2, 6 and 8 are by people now, and none of them makes room for an automatic one
	w.owner(`update buildings set automatic_day = automatic_day - 1`)
	if err := add("9", true); !errors.As(err, &quota) || quota.Quota != "versions" {
		t.Errorf("an automatic version pushes out one of a person: %v", err)
	}
	w.owner(`update versions set automatic = true, via = 'mcp' where seq = 2`)
	if err := add("9", true); err != nil {
		t.Errorf("the next day: %v", err)
	}
}
