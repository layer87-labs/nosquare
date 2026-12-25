package store

import (
	"context"
	"slices"
	"strings"
	"time"
)

// AccessRequest is what somebody without an account sent.
type AccessRequest struct {
	ID, Email, Name, Company, Message, Locale, Status string
	CreatedAt                                         time.Time
	HasAccount                                        bool
}

const requestColumns = `r.id, r.email, r.name, r.company, r.message, r.locale, r.status, r.created_at,
	exists (select from accounts a where a.email = r.email)`

// AskForAccess stores a request. A second one from the same address changes nothing and is not reported.
// Its time is that of storing it, not that at which the transaction began: under the lock of the counters nobody can be
// told of requests in between, so NewRequests finds it afterwards.
func (t *Tx) AskForAccess(ctx context.Context, r AccessRequest) error {
	if err := t.lockRates(ctx); err != nil {
		return err
	}
	return t.exec(ctx, `insert into access_requests (id, email, name, company, message, locale, created_at)
		values ($1, $2, $3, $4, $5, $6, clock_timestamp()) on conflict do nothing`, NewID(), r.Email, r.Name, r.Company, r.Message, r.Locale)
}

// AccessRequests returns the open ones first, then what was decided lately.
func (t *Tx) AccessRequests(ctx context.Context) ([]AccessRequest, error) {
	return collect[AccessRequest](ctx, t, `select `+requestColumns+` from access_requests r
		order by r.status <> 'pending', coalesce(r.decided_at, r.created_at) desc limit 200`)
}

// Asked tells whether a request of the current account waits for a decision.
func (t *Tx) Asked(ctx context.Context, email string) (asked bool, err error) {
	err = t.tx.QueryRow(ctx, `select exists (select from access_requests where status = 'pending' and email = $1)`, email).Scan(&asked)
	return asked, err
}

// OpenRequests counts the requests that wait for a decision.
func (t *Tx) OpenRequests(ctx context.Context) (count int, err error) {
	err = t.tx.QueryRow(ctx, `select count(*) from access_requests where status = 'pending'`).Scan(&count)
	return count, err
}

// NewRequests counts the open requests that have come since a counter was last raised, a day at most.
func (t *Tx) NewRequests(ctx context.Context, bucket string) (count int, err error) {
	err = t.tx.QueryRow(ctx, `select count(*) from access_requests where status = 'pending' and created_at >
		coalesce((select max(at) from rate_events where bucket = $1), now() - interval '24 hours')`, bucket).Scan(&count)
	return count, err
}

// LocaleOf is the language of an account, empty when there is none with that address.
func (t *Tx) LocaleOf(ctx context.Context, email string) (locale string, err error) {
	err = t.tx.QueryRow(ctx, `select coalesce((select locale from accounts where email = $1), '')`, email).Scan(&locale)
	return locale, err
}

// Decide closes an open request.
func (t *Tx) Decide(ctx context.Context, id string, approve bool) (AccessRequest, error) {
	status := "rejected"
	if approve {
		status = "approved"
	}
	return single[AccessRequest](ctx, t, `update access_requests r set status = $2, decided_at = now(), decided_by = $3
		where r.id = $1 and r.status = 'pending' returning `+requestColumns, id, status, t.actor.account)
}

// Granted closes an open request of an address that has been let in without it.
func (t *Tx) Granted(ctx context.Context, email string) error {
	return t.exec(ctx, `update access_requests set status = 'approved', decided_at = now(), decided_by = $2
		where email = $1 and status = 'pending'`, email, t.actor.account)
}

// Counts describe the size of the instance and how much it is used. They say nothing about whom.
type Counts struct {
	Accounts, Buildings, StoredBytes, AllBytes int64
	Active, Disabled, Closed                   int64 // accounts by status
	Used1, Used7, Used30                       int64 // active accounts used within so many days
	WithAI                                     int64 // active accounts with a connected AI client
	Changed7, Changed30                        int64 // buildings changed within so many days
	Shared                                     int64 // buildings with more than one member
	Invitations                                int64 // that are open
}

// InstanceCounts are for the metrics and the administration, nobody else gets them.
func (t *Tx) InstanceCounts(ctx context.Context) (Counts, error) {
	return single[Counts](ctx, t, `select c.accounts, c.buildings, c.stored_bytes, instance_bytes(), u.* from instance_counts() c, instance_usage() u`)
}

// AuditEntry is one line of the audit log.
type AuditEntry struct {
	At                             time.Time
	Actor, Action, Target, TraceID string
	Details                        map[string]string
}

// Taking rights away is always possible: a thief who fills the log must not be safe behind it. None of these can be
// repeated without a step that counts, except for what an administrator does.
var alwaysPossible = []string{"account.close", "session.revoke", "connection.revoke", "connection.misuse", "member.remove", "member.leave",
	"invitation.revoke", "invitation.decline"}

const maxSteps = 3000 // of an account in a day, so that nobody fills the log; more than all versions of ten buildings

// Audit records what the actor of this transaction did. The entry exists if and only if the step itself is committed.
func (t *Tx) Audit(ctx context.Context, origin Origin, building, action, target string, details map[string]string) error {
	if details == nil {
		details = map[string]string{}
	}
	account := t.actor.account
	if account == "" {
		account = origin.Account
	}
	if t.actor.kind == "account" && !slices.Contains(alwaysPossible, action) && !strings.HasPrefix(action, "administer.") {
		limit := maxSteps
		if action == "connection.change" { // can take rights away as well as give them, and has no end
			limit += maxSteps / 10
		}
		var count int
		if err := t.tx.QueryRow(ctx, `select count(*) from (select from audit_log where actor_id = $1 and at > now() - interval '1 day' limit $2) l`,
			t.actor.account, limit).Scan(&count); err != nil {
			return err
		}
		if count >= limit {
			return &QuotaError{Quota: "steps_per_day", Limit: int64(limit)}
		}
	}
	return t.exec(ctx, `insert into audit_log (id, actor_kind, actor_id, building_id, action, target, trace_id, network, details)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		NewID(), t.actor.Kind(), null(account), null(building), action, target, origin.TraceID, origin.Network, details)
}

// Origin is where a request came from. The network is shortened, so it does not identify a person.
type Origin struct {
	TraceID, Network string
	Account          string // only for the sign-in procedure, which has no account yet
}

// AuditLog returns the latest entries of a building; owners only.
func (t *Tx) AuditLog(ctx context.Context, building string, limit int) ([]AuditEntry, error) {
	return collect[AuditEntry](ctx, t, `select l.at, coalesce(nullif(a.name, ''), a.email, ''), l.action, l.target, l.trace_id, l.details
		from audit_log l left join accounts a on a.id = l.actor_id where l.building_id = $1 order by l.at desc, l.id desc limit $2`,
		building, limit)
}

// OwnLog returns everything in the log that the current account has done.
func (t *Tx) OwnLog(ctx context.Context) ([]AuditEntry, error) {
	return collect[AuditEntry](ctx, t, `select l.at, '', l.action, l.target, l.trace_id, l.details
		from audit_log l where l.actor_id = $1 order by l.at desc, l.id desc`, t.actor.account)
}

func null(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}
