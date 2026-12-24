// Package store holds all SQL of the server. Every access runs in a transaction that is bound to an actor; the
// database itself refuses rows the actor has no right to (row-level security, see migrations).
package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/layer87-labs/nosquare/internal/server/obs"
	"github.com/layer87-labs/nosquare/internal/server/product"
	"go.opentelemetry.io/otel/attribute"
)

var (
	// ErrNotFound also covers everything the actor may not know about.
	ErrNotFound = errors.New("not found")
	// ErrForbidden means the actor sees the object but has not the role for this step.
	ErrForbidden = errors.New("not allowed with this role")
	// ErrConflict means that a building has changed since the caller looked at it.
	ErrConflict = errors.New("the building has a newer version")
	// ErrMember means that the invited person is a member already.
	ErrMember = errors.New("already a member")
	// ErrInvited means that somebody else has invited this address, which an editor cannot change.
	ErrInvited = errors.New("already invited")
	// ErrLastOwner protects a building from losing its last owner.
	ErrLastOwner = errors.New("a building needs an owner")
)

// QuotaError names the limit that was reached.
type QuotaError struct {
	Quota string // stable name
	Limit int64
	Again time.Time // when there is room again, if that is known
}

func (e *QuotaError) Error() string { return fmt.Sprintf("limit reached: %s (%d)", e.Quota, e.Limit) }

// Actor is on whose behalf a transaction runs.
type Actor struct {
	kind    string
	account string
	grant   string
}

var (
	Anonymous = Actor{kind: "anonymous"} // sees nothing, may ask for access
	Auth      = Actor{kind: "auth"}      // the sign-in procedure: tokens, sessions and accounts, never a building
	System    = Actor{kind: "system"}    // background jobs: mail and expiry, never a building
)

// Account is a signed-in person.
func Account(id string) Actor { return Actor{kind: "account", account: id} }

// Client is an AI client that acts for a person, within what the person has allowed it.
func Client(account, grant string) Actor { return Actor{kind: "grant", account: account, grant: grant} }

// Kind is the name used in logs and in the audit log.
func (a Actor) Kind() string {
	if a.kind == "" {
		return Anonymous.kind
	}
	return a.kind
}

// AccountID is empty unless the actor is a signed-in person.
func (a Actor) AccountID() string { return a.account }

// GrantID is the connection an AI client works over, empty for people.
func (a Actor) GrantID() string { return a.grant }

// Store is the database of one instance.
type Store struct{ pool *pgxpool.Pool }

// Tx is a transaction bound to an actor.
type Tx struct {
	tx    pgx.Tx
	actor Actor
}

// Open connects and refuses a role that row-level security would not bind.
func Open(ctx context.Context, url string) (*Store, error) {
	pool, err := connect(ctx, url)
	if err != nil {
		return nil, err
	}
	var free bool
	err = pool.QueryRow(ctx, `
		select rolsuper or rolbypassrls or exists (
			select from pg_class c join pg_namespace n on n.oid = c.relnamespace
			where n.nspname = 'public' and c.relkind = 'r' and pg_has_role(current_user, c.relowner, 'member'))
		from pg_roles where rolname = current_user`).Scan(&free)
	if err == nil && free {
		err = errors.New("the server must connect as a role that owns no tables, is no superuser and cannot bypass row-level security")
	}
	if err != nil {
		pool.Close()
		return nil, err
	}
	return &Store{pool}, nil
}

func connect(ctx context.Context, url string) (*pgxpool.Pool, error) {
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, errors.New("the database URL is not valid") // the original message may repeat the password
	}
	if config.MaxConns > 10 {
		config.MaxConns = 10
	}
	config.MaxConnIdleTime = 5 * time.Minute
	config.ConnConfig.RuntimeParams["application_name"] = product.Name
	config.ConnConfig.RuntimeParams["timezone"] = "UTC"
	config.ConnConfig.RuntimeParams["statement_timeout"] = "15000"
	config.ConnConfig.RuntimeParams["idle_in_transaction_session_timeout"] = "30000"
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connect to the database: %w", err)
	}
	return pool, nil
}

// Close waits for running transactions.
func (s *Store) Close() { s.pool.Close() }

// Connections returns how many connections are in use and how many wait for something to do.
func (s *Store) Connections() (used, idle int32) {
	stat := s.pool.Stat()
	return stat.AcquiredConns(), stat.IdleConns()
}

// Ready fails when the database is not reachable or has another schema than this binary needs.
func (s *Store) Ready(ctx context.Context) error {
	var version int
	if err := s.pool.QueryRow(ctx, `select coalesce(max(version), 0) from schema_migrations`).Scan(&version); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && (pgErr.Code == "42P01" || pgErr.Code == "42501") {
			return errors.New("the database is not migrated, run nosquare db migrate")
		}
		return errors.New("the database does not answer")
	}
	if want := latest(); version < want {
		return fmt.Errorf("the database has schema %d, this binary needs %d, run nosquare db migrate", version, want)
	}
	return nil
}

// As runs fn in one transaction on behalf of an actor. An error rolls everything back.
func (s *Store) As(ctx context.Context, actor Actor, fn func(*Tx) error) error {
	ctx, end := obs.Step(ctx, "transaction", attribute.String("db.system.name", "postgresql")) // and never what is asked
	defer end()
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select set_config('app.actor_kind', $1, true), set_config('app.account_id', $2, true), set_config('app.grant_id', $3, true)`,
			actor.Kind(), actor.account, actor.grant); err != nil {
			return err
		}
		return translate(fn(&Tx{tx, actor}))
	})
}

func translate(err error) error {
	var pgErr *pgconn.PgError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ErrNotFound
	case errors.As(err, &pgErr) && pgErr.ConstraintName == "building_keeps_an_owner":
		return ErrLastOwner
	case errors.As(err, &pgErr) && pgErr.Code == "42501":
		return ErrForbidden
	}
	return err
}

// one runs a statement that has to change exactly one row.
func (t *Tx) one(ctx context.Context, sql string, args ...any) error {
	tag, err := t.tx.Exec(ctx, sql, args...)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (t *Tx) exec(ctx context.Context, sql string, args ...any) error {
	_, err := t.tx.Exec(ctx, sql, args...)
	return err
}

func collect[T any](ctx context.Context, t *Tx, sql string, args ...any) ([]T, error) {
	rows, err := t.tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[T])
}

func single[T any](ctx context.Context, t *Tx, sql string, args ...any) (T, error) {
	rows, err := t.tx.Query(ctx, sql, args...)
	if err != nil {
		var zero T
		return zero, err
	}
	row, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[T])
	return row, translate(err) // callers inside the transaction tell "no row" from a failure too
}

// NewID returns a UUIDv7: random, but in the order of creation.
func NewID() string {
	var id [16]byte
	rand.Read(id[:]) // never fails
	ms := uint64(time.Now().UnixMilli())
	for i := range 6 {
		id[i] = byte(ms >> (40 - 8*i))
	}
	id[6] = id[6]&0x0f | 0x70
	id[8] = id[8]&0x3f | 0x80
	h := hex.EncodeToString(id[:])
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// IsID tells whether a text can be an id at all.
func IsID(text string) bool {
	if len(text) != 36 {
		return false
	}
	for i, c := range []byte(text) {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
		} else if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
