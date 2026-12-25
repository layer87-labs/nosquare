package store

import (
	"context"
	"crypto/sha256"
	"time"
)

// Person is an account.
type Person struct {
	ID, Email, Name, Company, Locale, Status string
	BuildingLimit                            *int // nil: the limit of the instance
	IsAdmin                                  bool
	CreatedAt                                time.Time
}

// Label is what other people see.
func (p Person) Label() string {
	if p.Name != "" {
		return p.Name
	}
	return p.Email
}

const personColumns = `id, email, name, company, locale, status, building_limit, is_admin, created_at`

// Session is one signed-in browser.
type Session struct {
	ID, AccountID, ClientHint        string
	CreatedAt, LastUsedAt, ExpiresAt time.Time
}

// LoginToken is one attempt to sign in. Only hashes are stored.
type LoginToken struct {
	Email                            string
	Console                          bool // printed on the host, not bound to a browser
	TokenHash, CodeHash, BrowserHash []byte
	NextPath                         string
	Valid                            time.Duration
}

// Hash is the form in which secrets are stored. They are random and long, so no salt and no slow hash is needed.
func Hash(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

// Rate is one limit within a sliding window.
type Rate struct {
	Bucket string
	Limit  int
	Window time.Duration
}

// Weekly begins the names of counters whose window is longer than a day.
const Weekly = "week-"

// Allow counts an event against all limits and tells whether every one had room. When one is full, nothing is counted.
func (t *Tx) Allow(ctx context.Context, rates ...Rate) (bool, error) {
	if err := t.lockRates(ctx); err != nil {
		return false, err
	}
	for _, r := range rates {
		var count int
		if err := t.tx.QueryRow(ctx, `select count(*) from rate_events where bucket = $1 and at > now() - $2::interval`,
			r.Bucket, r.Window).Scan(&count); err != nil {
			return false, err
		}
		if count >= r.Limit {
			return false, nil
		}
	}
	seen := map[string]bool{}
	for _, r := range rates {
		if !seen[r.Bucket] {
			seen[r.Bucket] = true
			if err := t.exec(ctx, `insert into rate_events (bucket, at) values ($1, clock_timestamp())`, r.Bucket); err != nil {
				return false, err
			}
		}
	}
	return true, nil
}

// lockRates is one lock for all counters, until the end of the transaction: these events are rare, and a fixed order
// avoids deadlocks.
func (t *Tx) lockRates(ctx context.Context) error {
	return t.exec(ctx, `select pg_advisory_xact_lock(hashtext('nosquare rate'))`)
}

// Counted tells how many events a counter has seen.
func (t *Tx) Counted(ctx context.Context, bucket string, window time.Duration) (count int, err error) {
	err = t.tx.QueryRow(ctx, `select count(*) from rate_events where bucket = $1 and at > now() - $2::interval`, bucket, window).Scan(&count)
	return count, err
}

// CreateLoginToken stores an attempt to sign in.
func (t *Tx) CreateLoginToken(ctx context.Context, l LoginToken) error {
	purpose := "mail"
	if l.Console {
		purpose = "console"
	}
	return t.exec(ctx, `insert into login_tokens (id, email, purpose, token_hash, code_hash, browser_hash, next_path, expires_at)
		values ($1, $2, $3, $4, $5, $6, $7, now() + $8::interval)`,
		NewID(), l.Email, purpose, l.TokenHash, l.CodeHash, l.BrowserHash, l.NextPath, l.Valid)
}

const usable = `used_at is null and expires_at > now() and attempts < 5` // five attempts to enter the code

// LinkState says what a link is good for without using it up.
type LinkState struct {
	Usable      bool // not used, not expired
	SameBrowser bool // the caller may use it
}

// InspectLink has no effect, so mail scanners and previews may open a link as often as they like.
func (t *Tx) InspectLink(ctx context.Context, tokenHash, browserHash []byte) (LinkState, error) {
	states, err := collect[LinkState](ctx, t, `select `+usable+`, browser_hash is null or browser_hash is not distinct from $2
		from login_tokens where token_hash = $1`, tokenHash, browserHash)
	if err != nil || len(states) == 0 {
		return LinkState{}, err
	}
	return states[0], nil
}

// Redeemed is a used login token.
type Redeemed struct {
	Email, NextPath string
	Console         bool
}

// RedeemLink uses up a link. It works once and only in the browser that asked for it.
func (t *Tx) RedeemLink(ctx context.Context, tokenHash, browserHash []byte) (Redeemed, error) {
	return t.redeemed(ctx, `update login_tokens set used_at = now()
		where token_hash = $1 and (browser_hash is null or browser_hash = $2) and `+usable+` returning email, next_path, purpose = 'console'`,
		tokenHash, browserHash)
}

// TryCode counts an attempt to enter a code. After five of them the token is dead, also for the right code and for
// the link. The transaction must be committed when ok is false, or the attempt would not count.
func (t *Tx) TryCode(ctx context.Context, browserHash []byte, codeHash func(email string) []byte) (r Redeemed, ok bool, err error) {
	type attempt struct {
		ID, Email string
		CodeHash  []byte
	}
	attempts, err := collect[attempt](ctx, t, `update login_tokens set attempts = attempts + 1
		where browser_hash = $1 and `+usable+` returning id, email, code_hash`, browserHash)
	if err != nil || len(attempts) != 1 {
		return Redeemed{}, false, err
	}
	a := attempts[0]
	if string(codeHash(a.Email)) != string(a.CodeHash) { // compares hashes, so timing tells nothing about the code
		return Redeemed{}, false, nil
	}
	r, err = t.redeemed(ctx, `update login_tokens set used_at = now() where id = $1 returning email, next_path, purpose = 'console'`, a.ID)
	return r, err == nil, err
}

func (t *Tx) redeemed(ctx context.Context, sql string, args ...any) (Redeemed, error) {
	r, err := single[Redeemed](ctx, t, sql, args...)
	if err != nil {
		return Redeemed{}, err
	}
	// whoever is signed in needs no other open link for this address
	return r, t.exec(ctx, `update login_tokens set used_at = now() where email = $1 and used_at is null`, r.Email)
}

// MaySignIn tells whether an address has an account that is not switched off, or an open invitation.
func (t *Tx) MaySignIn(ctx context.Context, email string) (known, may bool, err error) {
	err = t.tx.QueryRow(ctx, `select exists (select from accounts where email = $1),
		coalesce((select status <> 'disabled' from accounts where email = $1), is_invited($1))`, email).Scan(&known, &may)
	return known, may, err
}

const maxKnownBrowsers = 20 // of an account; the one that was used longest ago goes first

// KnowsBrowser tells whether somebody has signed in to an account from this browser before.
func (t *Tx) KnowsBrowser(ctx context.Context, hash []byte) (known bool, err error) {
	err = t.tx.QueryRow(ctx, `select exists (select from known_browsers where hash = $1)`, hash).Scan(&known)
	return known, err
}

// RememberBrowser makes a browser known for an account.
func (t *Tx) RememberBrowser(ctx context.Context, account string, hash []byte) error {
	if err := t.exec(ctx, `insert into known_browsers (hash, account_id) values ($1, $2)
		on conflict (hash) do update set last_used_at = now()`, hash, account); err != nil {
		return err
	}
	return t.exec(ctx, `delete from known_browsers where account_id = $1 and hash not in
		(select hash from known_browsers where account_id = $1 order by last_used_at desc limit $2)`, account, maxKnownBrowsers)
}

// Settled tells whether the account of an address is older than those that count as new, see lacks_room.
func (t *Tx) Settled(ctx context.Context, email string) (settled bool, err error) {
	err = t.tx.QueryRow(ctx, `select exists (select from accounts where email = $1 and created_at < now() - interval '30 days')`, email).Scan(&settled)
	return settled, err
}

// SignedInFrom tells whether somebody has signed in to an address from a network before.
func (t *Tx) SignedInFrom(ctx context.Context, email, network string) (known bool, err error) {
	err = t.tx.QueryRow(ctx, `select signed_in_from($1, $2)`, email, network).Scan(&known)
	return known, err
}

// LiftInvitedLimits lets everybody have buildings of their own who could not because they were only invited.
func (t *Tx) LiftInvitedLimits(ctx context.Context) error {
	return t.exec(ctx, `select lift_invited_limits()`)
}

// EnsureAccount returns the account of an address and creates it when there is none. limit is the number
// of buildings a new account may own, nil for the limit of the instance.
func (t *Tx) EnsureAccount(ctx context.Context, email, name, company, locale string, limit *int) (Person, error) {
	if err := t.exec(ctx, `insert into accounts (id, email, name, company, locale, building_limit) values ($1, $2, $3, $4, $5, $6)
		on conflict (email) do nothing`, NewID(), email, name, company, locale, limit); err != nil {
		return Person{}, err
	}
	return single[Person](ctx, t, `select `+personColumns+` from accounts where email = $1`, email)
}

// CloseAccount deletes the current account, with 30 days to come back.
func (t *Tx) CloseAccount(ctx context.Context) error {
	var closed bool
	if err := t.tx.QueryRow(ctx, `select close_account()`).Scan(&closed); err != nil {
		return translate(err)
	}
	if !closed {
		return ErrNotFound
	}
	return nil
}

// ReopenAccount takes that back; false when the account was not closed.
func (t *Tx) ReopenAccount(ctx context.Context, email string) (reopened bool, err error) {
	err = t.tx.QueryRow(ctx, `select reopen_account($1)`, email).Scan(&reopened)
	return reopened, err
}

// SyncAdmins makes exactly the given addresses administrators.
func (t *Tx) SyncAdmins(ctx context.Context, emails []string) error {
	if emails == nil {
		emails = []string{}
	}
	return t.exec(ctx, `select sync_admins($1)`, emails)
}

// CreateSession signs a browser in.
func (t *Tx) CreateSession(ctx context.Context, account string, tokenHash []byte, hint string, valid time.Duration) error {
	return t.exec(ctx, `insert into sessions (id, account_id, token_hash, client_hint, expires_at)
		values ($1, $2, $3, $4, now() + $5::interval)`, NewID(), account, tokenHash, hint, valid)
}

// FindSession returns the session of a cookie and its account, if both are still good.
func (t *Tx) FindSession(ctx context.Context, tokenHash []byte, idle time.Duration) (Session, Person, error) {
	s, err := single[Session](ctx, t, `select id, account_id, client_hint, created_at, last_used_at, expires_at from sessions
		where token_hash = $1 and revoked_at is null and expires_at > now() and last_used_at > now() - $2::interval`,
		tokenHash, idle)
	if err != nil {
		return Session{}, Person{}, err
	}
	p, err := single[Person](ctx, t, `select `+personColumns+` from accounts where id = $1 and status = 'active'`, s.AccountID)
	if err != nil {
		return Session{}, Person{}, err
	}
	if time.Since(s.LastUsedAt) > 5*time.Minute {
		err = t.exec(ctx, `update sessions set last_used_at = now() where id = $1`, s.ID)
	}
	return s, p, err
}

// Sessions of an account, the latest first.
func (t *Tx) Sessions(ctx context.Context, account string, idle time.Duration) ([]Session, error) {
	return collect[Session](ctx, t, `select id, account_id, client_hint, created_at, last_used_at, expires_at from sessions
		where account_id = $1 and revoked_at is null and expires_at > now() and last_used_at > now() - $2::interval
		order by last_used_at desc, id desc`, account, idle)
}

// RevokeSession ends one session of an account.
func (t *Tx) RevokeSession(ctx context.Context, account, session string) error {
	return t.one(ctx, `update sessions set revoked_at = now() where id = $1 and account_id = $2 and revoked_at is null`,
		session, account)
}

// RevokeOtherSessions ends all sessions of an account but one.
func (t *Tx) RevokeOtherSessions(ctx context.Context, account, keep string) (ended bool, err error) {
	err = t.tx.QueryRow(ctx, `with ended as (update sessions set revoked_at = now() where account_id = $1 and id <> $2 and revoked_at is null returning id)
		select count(*) > 0 from ended`, account, keep).Scan(&ended)
	return ended, err
}

// UpdateAccount changes what a person says about themselves.
func (t *Tx) UpdateAccount(ctx context.Context, account, name, company, locale string) error {
	return t.one(ctx, `update accounts set name = $2, company = $3, locale = $4 where id = $1`, account, name, company, locale)
}

// Sweep deletes what is no longer needed.
func (t *Tx) Sweep(ctx context.Context) error {
	for _, sql := range []string{
		`delete from login_tokens where expires_at < now() - interval '24 hours'`,
		`delete from sessions where coalesce(revoked_at, expires_at) < now() - interval '24 hours'`,
		`delete from mail_outbox where done_at < now() - case kind when 'approval' then interval '30 days' else interval '24 hours' end`,
		`delete from rate_events where at < now() - case when starts_with(bucket, '` + Weekly + `') then interval '7 days' else interval '24 hours' end`,
		`delete from known_browsers where last_used_at < now() - interval '400 days'`,
		`delete from confirmations where expires_at < now()`,
		`delete from grant_tokens where expires_at < now()`,
		// a grant ends with its last token, or when nobody has fetched the first one
		`delete from grants g where g.revoked_at < now() - interval '24 hours' or (g.code_expires_at < now() - interval '1 hour'
			and not exists (select from grant_tokens t where t.grant_id = g.id))`,
		`delete from oauth_clients c where c.created_at < now() - interval '30 days' and not exists (select from grants g where g.client_id = c.id)`,
		`delete from idempotency_keys where created_at < now() - interval '24 hours'`,
		`delete from access_requests where coalesce(decided_at, created_at + interval '60 days') < now() - interval '30 days'`,
		`delete from invitations where coalesce(accepted_at, revoked_at, expires_at) < now() - interval '30 days'`,
		`select erase_old()`,
	} {
		if err := t.exec(ctx, sql); err != nil {
			return err
		}
	}
	return nil
}
