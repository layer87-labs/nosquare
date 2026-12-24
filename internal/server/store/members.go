package store

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// Member of a building.
type Member struct {
	AccountID, Name, Email, Role string
	AddedAt                      time.Time
}

// Invitation as members see it.
type Invitation struct {
	ID, Email, Role      string
	Inviter              string
	CreatedAt, ExpiresAt time.Time
}

// Offer is an invitation as the invited person sees it.
type Offer struct{ ID, BuildingID, BuildingName, Email, Role, Inviter string }

// Members of a building, owners first.
func (t *Tx) Members(ctx context.Context, building string) ([]Member, error) {
	if _, err := t.Building(ctx, building); err != nil {
		return nil, err
	}
	return collect[Member](ctx, t, `select m.account_id, a.name, a.email, m.role, m.added_at
		from building_members m join accounts a on a.id = m.account_id where m.building_id = $1
		order by array_position(array['owner', 'editor', 'viewer'], m.role), m.added_at, m.account_id`, building)
}

// Invitations that are still open.
func (t *Tx) Invitations(ctx context.Context, building string) ([]Invitation, error) {
	return collect[Invitation](ctx, t, `select i.id, i.email, i.role, coalesce(nullif(a.name, ''), a.email, ''), i.created_at, i.expires_at
		from invitations i left join accounts a on a.id = i.invited_by
		where i.building_id = $1 and is_open(i)
		order by i.created_at desc`, building)
}

// Trace is the last invitation of an address and what has become of it.
type Trace struct {
	ID, Email, Role string
	Mine            bool // invited by the current account
	ExpiresAt       time.Time
	State           string // invited (nothing else is known), waiting, sent, refused, held, opened, accepted, declined, withdrawn, expired
	Reason          string
	At              time.Time // since when it is in that state
}

// Open tells whether it can still be accepted.
func (i Trace) Open() bool {
	return !slices.Contains([]string{"accepted", "declined", "withdrawn", "expired"}, i.State)
}

// Again tells whether whoever invited may ask for another mail. Not after a no.
func (i Trace) Again() bool { return i.Open() || i.State == "expired" }

// Traces are the invitations to a building of the last 30 days, for those who may invite. Of several to one address the
// last one counts.
func (t *Tx) Traces(ctx context.Context, building string) ([]Trace, error) {
	return collect[Trace](ctx, t, `with last as (
			select distinct on (i.email) i.*, is_open(i) as open from invitations i where i.building_id = $1 order by i.email, i.created_at desc)
		select id, email, role, invited_by = $2 as mine, expires_at,
			case when accepted_at is not null then 'accepted' when declined_at is not null then 'declined' when revoked_at is not null then 'withdrawn'
				when not open then 'expired' when opened_at is not null then 'opened' else coalesce(mail_state, 'invited') end as state,
			coalesce(mail_reason, '') as reason,
			coalesce(accepted_at, declined_at, revoked_at, case when not open then least(expires_at, now()) end, opened_at, mail_at, created_at) as at
		from last order by created_at desc`, building, t.actor.account)
}

// InvitationOpened notes that a person has looked at the page of an invitation.
func (t *Tx) InvitationOpened(ctx context.Context, tokenHash []byte) error {
	return t.exec(ctx, `select invitation_opened($1)`, tokenHash)
}

// StopInvitations keeps mails with invitations from the address that a link was sent to.
func (t *Tx) StopInvitations(ctx context.Context, tokenHash []byte) error {
	return t.exec(ctx, `select stop_invitations($1)`, tokenHash)
}

// WantInvitations does the same, or takes it back, for the address of the current account.
func (t *Tx) WantInvitations(ctx context.Context, wanted bool) error {
	return t.exec(ctx, `select want_invitations($1)`, wanted)
}

// WantsNoInvitations answers the outbox for every address and an account for its own.
func (t *Tx) WantsNoInvitations(ctx context.Context, email string) (no bool, err error) {
	err = t.tx.QueryRow(ctx, `select wants_no_invitations($1)`, email).Scan(&no)
	return no, err
}

// Invite stores an invitation. An open one to the same address is replaced, unless an editor meets one of somebody else.
// Owners are made of members: they get an invitation with that role.
func (t *Tx) Invite(ctx context.Context, building, email, role string, tokenHash []byte, valid time.Duration, limit int) (string, error) {
	b, err := t.need(ctx, building, Owner, Editor)
	if err != nil {
		return "", err
	}
	if b.Role == Editor && role != Viewer {
		return "", ErrForbidden
	}
	if err := t.exec(ctx, `select from buildings where id = $1 for update`, building); err != nil {
		return "", err
	}
	var replaced bool
	if err := t.tx.QueryRow(ctx, `select replace_invitation($1, $2)`, building, email).Scan(&replaced); err != nil {
		return "", err
	}
	if !replaced {
		return "", ErrInvited
	}
	var present string // the role of a member with this address
	var count int
	if err := t.tx.QueryRow(ctx, `select
		coalesce((select m.role from building_members m join accounts a on a.id = m.account_id where m.building_id = $1 and a.email = $2), ''),
		(select count(*) from building_members where building_id = $1)
		+ (select count(*) from invitations i where building_id = $1 and is_open(i) and role not in ('owner', 'hand_over'))`,
		building, email).Scan(&present, &count); err != nil {
		return "", err
	}
	switch {
	case role == Owner && present == "":
		return "", ErrNotFound
	case present == Owner, role != Owner && role != HandOver && present != "":
		return "", ErrMember
	case present == "" && count >= limit:
		return "", &QuotaError{Quota: "members", Limit: int64(limit)}
	}
	id := NewID()
	return id, t.exec(ctx, `insert into invitations (id, building_id, email, role, token_hash, invited_by, expires_at, mail_state, mail_at)
		values ($1, $2, $3, $4, $5, $6, now() + $7::interval, 'waiting', now())`, id, building, email, role, tokenHash, t.actor.account, valid)
}

// RevokeInvitation makes an open invitation void.
func (t *Tx) RevokeInvitation(ctx context.Context, building, id string) error {
	if _, err := t.need(ctx, building, Owner, Editor); err != nil {
		return err
	}
	return t.one(ctx, `update invitations set revoked_at = now()
		where building_id = $1 and id = $2 and accepted_at is null and revoked_at is null`, building, id)
}

// OfferByToken returns what the holder of an invitation link may know.
func (t *Tx) OfferByToken(ctx context.Context, tokenHash []byte) (Offer, error) {
	return single[Offer](ctx, t, `select * from invitation_by_token($1)`, tokenHash)
}

// Offers are the open invitations to the current account.
func (t *Tx) Offers(ctx context.Context) ([]Offer, error) {
	return collect[Offer](ctx, t, `select * from my_invitations()`)
}

// AnswerInvitation accepts or declines an invitation to the current account and returns the building.
func (t *Tx) AnswerInvitation(ctx context.Context, id string, accept bool, limit int) (string, error) {
	var building *string
	if err := t.tx.QueryRow(ctx, `select answer_invitation($1, $2, $3)`, id, accept, limit).Scan(&building); err != nil {
		var refused *pgconn.PgError
		if errors.As(err, &refused) && refused.ConstraintName == "building_limit" {
			return "", &QuotaError{Quota: "buildings", Limit: int64(limit)}
		}
		return "", err
	}
	if building == nil {
		return "", ErrNotFound
	}
	return *building, nil
}

// Acceptance is what whoever invited is told.
type Acceptance struct{ InviterEmail, InviterLocale, Building, Guest string }

// Accepted answers for an invitation that the current account has just accepted; nothing when there is nobody to tell.
func (t *Tx) Accepted(ctx context.Context, id string) ([]Acceptance, error) {
	return collect[Acceptance](ctx, t, `select * from accepted_invitation($1)`, id)
}

// SetRole changes the role of a member to editor or viewer.
func (t *Tx) SetRole(ctx context.Context, building, account, role string) error {
	if _, err := t.need(ctx, building, Owner); err != nil {
		return err
	}
	return t.one(ctx, `update building_members set role = $3 where building_id = $1 and account_id = $2`, building, account, role)
}

// RemoveMember removes somebody else, which takes an owner, or the current account itself.
func (t *Tx) RemoveMember(ctx context.Context, building, account string) error {
	if account != t.actor.account {
		if _, err := t.need(ctx, building, Owner); err != nil {
			return err
		}
	}
	return t.one(ctx, `delete from building_members where building_id = $1 and account_id = $2`, building, account)
}

// WasInvited tells whether a link belongs to an invitation, also to one that is over.
func (t *Tx) WasInvited(ctx context.Context, tokenHash []byte) (was bool, err error) {
	err = t.tx.QueryRow(ctx, `select was_invited($1)`, tokenHash).Scan(&was)
	return was, err
}
