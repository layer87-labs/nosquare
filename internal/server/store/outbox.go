package store

import (
	"context"
	"time"
)

// Mail kinds.
// OnlyAccounts instead of a network: the mail goes out only to somebody who has an account or is invited.
const OnlyAccounts = "accounts"

const (
	MailSignIn     = "sign_in"
	MailInvitation = "invitation"
	MailApproval   = "approval"
	MailClosed     = "closed"
	MailAccepted   = "accepted" // an invitation, told to whoever invited
	MailRemoved    = "removed"  // an administrator has deleted the account
)

// Mail is a message that waits in the outbox.
type Mail struct {
	ID, Kind, Recipient, Subject, Body, HTML, Language, TraceID string
	Attempts                                                    int
	Known                                                       bool   // asked for in a browser that has signed in before
	Urgent                                                      bool   // goes out before all others
	OnlyFrom                                                    string // a network; the mail goes out only to somebody who has signed in from there. Or OnlyAccounts
	Network                                                     string // that somebody has asked from, as it is counted
}

// Queue puts a mail into the outbox. It is sent after the transaction is committed, or dropped when valid is over.
func (t *Tx) Queue(ctx context.Context, m Mail, valid time.Duration) error {
	return t.exec(ctx, `insert into mail_outbox (id, kind, recipient, subject, body, html, language, trace_id, known, urgent, only_from, network, drop_after)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, now() + $13::interval)`,
		NewID(), m.Kind, m.Recipient, m.Subject, m.Body, m.HTML, m.Language, m.TraceID, m.Known, m.Urgent, m.OnlyFrom, m.Network, valid)
}

// ClaimMail takes the next mail that is due and moves its next attempt into the future, further than one attempt can take, so that a crash while sending
// repeats the mail later instead of losing it. Several replicas never get the same one.
func (t *Tx) ClaimMail(ctx context.Context) (*Mail, error) {
	if err := t.exec(ctx, `update mail_outbox set done_at = now(), result = 'dropped', body = '', html = ''
		where done_at is null and drop_after < now()`); err != nil {
		return nil, err
	}
	// Whoever floods the queue has no known browser, and soon only mails that are for some people only. This order follows
	// from what was known when somebody asked, not from whether there is an account.
	mails, err := collect[Mail](ctx, t, `update mail_outbox set attempts = attempts + 1,
			send_after = now() + least(interval '10 minutes', interval '1 minute' * power(3, attempts))
		where id = (select id from mail_outbox where done_at is null and send_after <= now()
			order by urgent desc, only_from <> '', send_after, id limit 1 for update skip locked)
		returning id, kind, recipient, subject, body, html, language, trace_id, attempts, known, urgent, only_from, network`)
	if err != nil || len(mails) == 0 {
		return nil, err
	}
	return &mails[0], nil
}

// Mail results.
const (
	MailSent    = "sent"
	MailDropped = "dropped" // too old or given up
	MailRefused = "refused" // the address may not sign in, or the daily limit is reached
)

// FinishMail records the outcome and deletes the text.
func (t *Tx) FinishMail(ctx context.Context, id, result string) error {
	return t.one(ctx, `update mail_outbox set done_at = now(), result = $2, body = '', html = '' where id = $1`, id, result)
}
