package auth

import (
	"context"
	"errors"
	"time"

	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/mail"
	"github.com/layer87-labs/nosquare/internal/server/store"
)

// ErrTooManyInvitations is returned when an account or an address has had its share for today.
var ErrTooManyInvitations = errors.New("too many invitations")

// Mails to one address in a day. The second number is for all accounts together: nobody is to be pestered, and still a
// single account cannot use up the share of the others.
const (
	invitationsPerInviter = 2
	invitationsPerWeek    = 3 // of one inviter to one address; the outbox lets 7 through for all together
	invitationsPerAddress = 10
	invitationsPerNetwork = 30 // of everybody in it
)

// Invite offers somebody a role in a building and mails them the link. The mail names the proven address of whoever
// invites; what that person typed, their name and the name of the building, is shortened and kept from becoming a link.
func (s *Service) Invite(ctx context.Context, by store.Actor, origin store.Origin, inviter, account, building, email, role, language string) (string, error) {
	secret := Secret()
	var id string
	err := s.Store.As(ctx, by, func(tx *store.Tx) (err error) {
		// first, so that somebody without the right to invite uses up nothing
		if id, err = tx.Invite(ctx, building, email, role, store.Hash(secret), InvitationValid, s.Config.Limits.Members); err != nil {
			return err
		}
		own := store.Weekly + addressBucket("invited-by-"+account, email)
		ok, err := tx.Allow(ctx,
			store.Rate{Bucket: "invite:" + account, Limit: s.Config.Limits.InvitationsPerDay, Window: 24 * time.Hour},
			store.Rate{Bucket: "invite-network:" + origin.Network, Limit: invitationsPerNetwork, Window: 24 * time.Hour},
			store.Rate{Bucket: own, Limit: invitationsPerInviter, Window: 24 * time.Hour},
			store.Rate{Bucket: own, Limit: invitationsPerWeek, Window: 7 * 24 * time.Hour},
			store.Rate{Bucket: addressBucket("invited", email), Limit: invitationsPerAddress, Window: 24 * time.Hour})
		if err != nil {
			return err
		}
		if !ok {
			return ErrTooManyInvitations
		}
		b, err := tx.Building(ctx, building)
		if err != nil {
			return err
		}
		letter := mail.Write(&s.Config, language, mail.Invitation, "inviter", inviter, "address", email,
			"building", mail.Name(b.Name), "role", i18n.T(language, "invitation.role_"+role),
			"day", mail.Day(language, time.Now().Add(InvitationValid)),
			"link", s.Config.BaseURL.String()+"/invitation#"+secret)
		if err := tx.Queue(ctx, store.Mail{
			Kind: store.MailInvitation, Invitation: id, Recipient: email, TraceID: origin.TraceID,
			Subject: letter.Subject, Body: letter.Body, HTML: letter.HTML, Language: letter.Language,
		}, 24*time.Hour); err != nil {
			return err
		}
		// the address stays out of the log, which is kept longer than the invitation
		return tx.Audit(ctx, origin, building, "invitation.create", id, map[string]string{"role": role})
	})
	if err != nil {
		return "", err
	}
	s.Kick()
	return id, nil
}
