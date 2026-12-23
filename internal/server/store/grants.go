package store

import (
	"context"
	"time"
)

// OAuthClient is a program that has registered itself.
type OAuthClient struct {
	ID, Name     string
	RedirectURIs []string
}

// AddOAuthClient stores a registration.
func (t *Tx) AddOAuthClient(ctx context.Context, c OAuthClient) error {
	return t.exec(ctx, `insert into oauth_clients (id, name, redirect_uris) values ($1, $2, $3)`, c.ID, c.Name, c.RedirectURIs)
}

// OAuthClient returns a registration.
func (t *Tx) OAuthClient(ctx context.Context, id string) (OAuthClient, error) {
	return single[OAuthClient](ctx, t, `select id, name, redirect_uris from oauth_clients where id = $1`, id)
}

// Grant is what a person has allowed an AI client.
type Grant struct {
	ID, AccountID, ClientID, ClientName string
	RedirectURI, Resource               string
	MayWrite, MayCreate                 bool
	CreatedAt                           time.Time
	LastUsedAt                          *time.Time
	Buildings                           []string // ids
}

const grantColumns = `g.id, g.account_id, g.client_id, g.client_name, g.redirect_uri, g.resource, g.may_write, g.may_create, g.created_at, g.last_used_at,
	array(select b.building_id::text from grant_buildings b where b.grant_id = g.id order by b.building_id)`

const maxGrants = 50 // of an account

// CreateGrant stores what the current account allows, together with the code for the client.
func (t *Tx) CreateGrant(ctx context.Context, g Grant, codeHash []byte, challenge string, valid time.Duration) (id string, err error) {
	var count int
	if err := t.tx.QueryRow(ctx, `select count(*) from grants where account_id = $1 and revoked_at is null`, t.actor.account).Scan(&count); err != nil {
		return "", err
	}
	if count >= maxGrants {
		return "", &QuotaError{Quota: "grants", Limit: maxGrants}
	}
	id = NewID()
	if err := t.exec(ctx, `insert into grants (id, account_id, client_id, client_name, redirect_uri, resource, may_write, may_create, code_hash,
		code_challenge, code_expires_at) values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, now() + $11::interval)`,
		id, t.actor.account, g.ClientID, g.ClientName, g.RedirectURI, g.Resource, g.MayWrite, g.MayCreate, codeHash, challenge, valid); err != nil {
		return "", err
	}
	return id, t.tick(ctx, id, g.Buildings)
}

func (t *Tx) tick(ctx context.Context, grant string, buildings []string) error {
	return t.exec(ctx, `insert into grant_buildings (grant_id, building_id) select $1, unnest($2::uuid[]) on conflict do nothing`, grant, buildings)
}

// Grants of the current account that a client uses.
func (t *Tx) Grants(ctx context.Context) ([]Grant, error) {
	return collect[Grant](ctx, t, `select `+grantColumns+` from grants g where g.account_id = $1 and g.revoked_at is null
		and g.activated_at is not null order by coalesce(g.last_used_at, g.created_at) desc, g.id desc`, t.actor.account)
}

// ChangeGrant sets the buildings of a grant of the current account.
func (t *Tx) ChangeGrant(ctx context.Context, id string, buildings []string) error {
	if err := t.tx.QueryRow(ctx, `select id::text from grants where id = $1 and account_id = $2 and revoked_at is null for update`,
		id, t.actor.account).Scan(&id); err != nil {
		return translate(err)
	}
	if err := t.exec(ctx, `delete from grant_buildings where grant_id = $1`, id); err != nil {
		return err
	}
	return t.tick(ctx, id, buildings)
}

// RevokeGrant ends a grant of the current account; its tokens are worth nothing from now on.
func (t *Tx) RevokeGrant(ctx context.Context, id string) error {
	return t.one(ctx, `update grants set revoked_at = now() where id = $1 and account_id = $2 and revoked_at is null`, id, t.actor.account)
}

// Tokens are the hashes of a new pair.
type Tokens struct {
	Access, Refresh           []byte
	AccessValid, RefreshValid time.Duration
}

// TakeCode exchanges the code of a grant, once. check compares the request with what the person has agreed to; when it
// fails, the grant is over: whoever has the code is not who should have it. Without an error the transaction has to be
// committed also when ok is false.
func (t *Tx) TakeCode(ctx context.Context, codeHash []byte, check func(g Grant, challenge string) bool, tokens Tokens) (g Grant, ok bool, err error) {
	type row struct {
		ID, Challenge string
		Fresh, Live   bool
	}
	found, err := collect[row](ctx, t, `select id, code_challenge, activated_at is null and code_expires_at > now(), revoked_at is null
		from grants where code_hash = $1 for update`, codeHash)
	if err != nil || len(found) == 0 || !found[0].Live {
		return Grant{}, false, err
	}
	if g, err = single[Grant](ctx, t, `select `+grantColumns+` from grants g where g.id = $1`, found[0].ID); err != nil {
		return Grant{}, false, err
	}
	if !found[0].Fresh || !check(g, found[0].Challenge) {
		return g, false, t.endGrant(ctx, g.ID)
	}
	if err := t.exec(ctx, `update grants set activated_at = now() where id = $1`, g.ID); err != nil {
		return Grant{}, false, err
	}
	return g, true, t.addTokens(ctx, g.ID, tokens)
}

func (t *Tx) endGrant(ctx context.Context, id string) error {
	return t.exec(ctx, `update grants set revoked_at = now() where id = $1 and revoked_at is null`, id)
}

func (t *Tx) addTokens(ctx context.Context, grant string, tokens Tokens) error {
	return t.exec(ctx, `insert into grant_tokens (token_hash, grant_id, kind, expires_at)
		values ($1, $5, 'access', now() + $3::interval), ($2, $5, 'refresh', now() + $4::interval)`,
		tokens.Access, tokens.Refresh, tokens.AccessValid, tokens.RefreshValid, grant)
}

// Refresh exchanges a refresh token for a new pair. The second use of the same token ends the grant.
func (t *Tx) Refresh(ctx context.Context, refreshHash []byte, check func(Grant) bool, tokens Tokens) (g Grant, ok bool, err error) {
	type row struct {
		GrantID string
		Used    bool
	}
	// the grant first, always: whoever refreshes at the same time waits here
	found, err := collect[row](ctx, t, `select t.grant_id, t.used_at is not null from grant_tokens t join grants g on g.id = t.grant_id
		join accounts a on a.id = g.account_id
		where t.token_hash = $1 and t.kind = 'refresh' and t.expires_at > now() and g.revoked_at is null and a.status = 'active' for update of g, t`, refreshHash)
	if err != nil || len(found) == 0 {
		return Grant{}, false, err
	}
	if g, err = single[Grant](ctx, t, `select `+grantColumns+` from grants g where g.id = $1`, found[0].GrantID); err != nil {
		return Grant{}, false, err
	}
	if !check(g) {
		return Grant{}, false, nil
	}
	if found[0].Used {
		return g, false, t.endGrant(ctx, g.ID)
	}
	if err := t.exec(ctx, `update grant_tokens set used_at = now() where token_hash = $1`, refreshHash); err != nil {
		return Grant{}, false, err
	}
	return g, true, t.addTokens(ctx, g.ID, tokens)
}

// RevokeToken ends the grant a token belongs to, if the client is the right one.
func (t *Tx) RevokeToken(ctx context.Context, tokenHash []byte, client string) (Grant, error) {
	g, err := single[Grant](ctx, t, `select `+grantColumns+` from grants g join grant_tokens t on t.grant_id = g.id
		where t.token_hash = $1 and g.client_id = $2 and g.revoked_at is null`, tokenHash, client)
	if err != nil {
		return g, err
	}
	return g, t.endGrant(ctx, g.ID)
}

// FindToken returns the grant of an access token for one endpoint, and the person who has given it.
func (t *Tx) FindToken(ctx context.Context, accessHash []byte, resource string) (Grant, Person, error) {
	g, err := single[Grant](ctx, t, `select `+grantColumns+` from grants g join grant_tokens t on t.grant_id = g.id
		where t.token_hash = $1 and t.kind = 'access' and t.expires_at > now() and g.revoked_at is null and g.resource = $2`, accessHash, resource)
	if err != nil {
		return Grant{}, Person{}, err
	}
	p, err := single[Person](ctx, t, `select `+personColumns+` from accounts where id = $1 and status = 'active'`, g.AccountID)
	if err != nil {
		return Grant{}, Person{}, err
	}
	if g.LastUsedAt == nil || time.Since(*g.LastUsedAt) > 5*time.Minute {
		err = t.exec(ctx, `update grants set last_used_at = now() where id = $1`, g.ID)
	}
	return g, p, err
}

// Within is a building as a grant sees it.
type Within struct {
	Building
	PersonRole string // of the person behind the grant; Role is what the grant may do
	Seq        int
	Summary    []byte
}

// BuildingsWithin lists the buildings of the grant.
func (t *Tx) BuildingsWithin(ctx context.Context) ([]Within, error) {
	return collect[Within](ctx, t, `select `+buildingColumns+`, m.role, coalesce(v.seq, 0), convert_to(coalesce(v.summary::text, '{}'), 'UTF8')
		from grant_buildings ticked join buildings b on b.id = ticked.building_id
		join building_members m on m.building_id = b.id and m.account_id = $1 left join versions v on v.id = b.head_version_id
		where ticked.grant_id = $2 order by b.updated_at desc, b.id desc`, t.actor.account, t.actor.grant)
}

const maxConfirmations = 100 // open ones of a grant

// AskConfirmation keeps the token of a preview.
func (t *Tx) AskConfirmation(ctx context.Context, tokenHash, requestHash []byte, valid time.Duration) error {
	if err := t.exec(ctx, `delete from confirmations where grant_id = $1 and (expires_at < now() or token_hash not in
		(select token_hash from confirmations where grant_id = $1 order by expires_at desc limit $2))`, t.actor.grant, maxConfirmations-1); err != nil {
		return err
	}
	return t.exec(ctx, `insert into confirmations (token_hash, grant_id, request_hash, expires_at) values ($1, $2, $3, now() + $4::interval)`,
		tokenHash, t.actor.grant, requestHash, valid)
}

// Previewed fails unless the token belongs to a preview of this very change.
func (t *Tx) Previewed(ctx context.Context, tokenHash, requestHash []byte) error {
	var one int
	return translate(t.tx.QueryRow(ctx, `select 1 from confirmations where token_hash = $1 and grant_id = $2 and request_hash = $3 and expires_at > now()`,
		tokenHash, t.actor.grant, requestHash).Scan(&one))
}

// Confirm uses up the token of a preview.
func (t *Tx) Confirm(ctx context.Context, tokenHash, requestHash []byte) error {
	return t.one(ctx, `delete from confirmations where token_hash = $1 and grant_id = $2 and request_hash = $3 and expires_at > now()`,
		tokenHash, t.actor.grant, requestHash)
}
