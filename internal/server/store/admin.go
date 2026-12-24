package store

import (
	"context"
	"time"
)

// AccountSummary is an account as an administrator sees it: numbers, and nothing about what its buildings are.
type AccountSummary struct {
	ID, Email, Name, Status string
	ClosedAt                *time.Time
	IsAdmin                 bool
	BuildingLimit           *int // nil: the limit of the instance
	CreatedAt               time.Time
	LastSignIn              *time.Time // nil: never, or longer ago than the log is kept
	Buildings               int64      // owned, without deleted ones
	Bytes                   int64      // of all owned ones until they are erased
	Sessions                int64
	Found                   int64 // accounts that the search has found, on all pages
}

// Label is what other people see.
func (a AccountSummary) Label() string { return Person{Name: a.Name, Email: a.Email}.Label() }

// AccountSearch chooses accounts by a part of address or name, and by status; empty: all.
type AccountSearch struct {
	Text, Status string
	Limit, Skip  int
}

const administered = `select * from administered($1, $2, $3, $4, $5)`

// Accounts lists accounts for an administrator, the latest first.
func (t *Tx) Accounts(ctx context.Context, s AccountSearch) ([]AccountSummary, error) {
	return collect[AccountSummary](ctx, t, administered, s.Text, s.Status, nil, s.Limit, s.Skip)
}

// AccountOf returns one of them.
func (t *Tx) AccountOf(ctx context.Context, id string) (AccountSummary, error) {
	return single[AccountSummary](ctx, t, administered, "", "", id, 1, 0)
}

// Farewell says what happens to buildings when an account is deleted.
type Farewell struct {
	Gone   int64 // buildings nobody else owns
	Losing int64 // other people who work on those
	Stays  int64 // buildings that somebody else owns too
}

// FarewellOf looks before an administrator deletes an account.
func (t *Tx) FarewellOf(ctx context.Context, id string) (Farewell, error) {
	return single[Farewell](ctx, t, `select * from administered_farewell($1)`, id)
}

// Administer changes status and limit of an account. Administrators cannot be disabled.
func (t *Tx) SetLimit(ctx context.Context, account string, limit *int) error {
	return t.done(ctx, `select administer_account($1, null, $2)`, account, limit)
}

// Lock locks an account, with all its sessions and AI connections, or unlocks it. Not that of an administrator.
func (t *Tx) Lock(ctx context.Context, account string, locked bool) error {
	return t.done(ctx, `select lock_account($1, $2)`, account, locked)
}

// Erase removes an account that has been deleted, with its buildings, before the 30 days are over. Only the system may.
func (t *Tx) Erase(ctx context.Context, email string) error {
	var id *string
	if err := t.tx.QueryRow(ctx, `select erase_account($1)`, email).Scan(&id); err != nil {
		return err
	}
	if id == nil {
		return ErrNotFound
	}
	return t.Audit(ctx, Origin{}, "", "account.erase", *id, nil)
}

// SignOutEverywhere ends all sessions and AI connections of an account.
func (t *Tx) SignOutEverywhere(ctx context.Context, account string) error {
	return t.done(ctx, `select administer_sessions($1)`, account)
}

// CloseAccountOf deletes the account of somebody else, with the same 30 days to come back. Not that of an administrator.
func (t *Tx) CloseAccountOf(ctx context.Context, account string) error {
	return t.done(ctx, `select close_account_of($1)`, account)
}

// done calls a function that answers whether it has done something.
func (t *Tx) done(ctx context.Context, sql string, args ...any) error {
	var done bool
	if err := t.tx.QueryRow(ctx, sql, args...).Scan(&done); err != nil {
		return translate(err)
	}
	if !done {
		return ErrNotFound
	}
	return nil
}

// AdminEntry is one line of the log of the administration.
type AdminEntry struct {
	At                               time.Time
	Actor, Action, Target, TargetWho string // names or addresses; empty when the account is gone
	Details                          map[string]string
}

// AdminLog returns what administrators and the operator have done to accounts, the latest first.
func (t *Tx) AdminLog(ctx context.Context, limit, skip int) ([]AdminEntry, error) {
	return collect[AdminEntry](ctx, t, `select l.at, coalesce(nullif(a.name, ''), a.email, ''), l.action, l.target, coalesce(o.email, r.email, ''), l.details
		from audit_log l left join accounts a on a.id = l.actor_id
		left join accounts o on o.id::text = case when l.action = 'login_link.create' then l.actor_id::text else l.target end
		left join access_requests r on l.action in ('access.approve', 'access.reject') and r.id::text = l.target
		where l.building_id is null and app_is_admin() and (l.action like 'administer.%' or l.action in ('account.administer', 'access.approve', 'access.reject', 'login_link.create', 'account.erase'))
		order by l.at desc, l.id desc limit $1 offset $2`, limit, skip)
}
