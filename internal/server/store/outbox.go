package store

import (
	"context"
	"time"
)

// Mail kinds.
const (
	MailSignIn     = "sign_in"
	MailInvitation = "invitation"
	MailApproval   = "approval"
	MailClosed     = "closed"
)

// Mail is a message that waits in the outbox.
type Mail struct {
	ID, Kind, Recipient, Subject, Body, TraceID string
	Attempts                                    int
	Known                                       bool   // asked for in a browser that has signed in before
	OnlyFrom                                    string // a network; the mail goes out only to somebody who has signed in from there
}

// Queue puts a mail into the outbox. It is sent after the transaction is committed, or dropped when valid is over.
func (t *Tx) Queue(ctx context.Context, m Mail, valid time.Duration) error {
	return t.exec(ctx, `insert into mail_outbox (id, kind, recipient, subject, body, trace_id, known, only_from, drop_after)
		values ($1, $2, $3, $4, $5, $6, $7, $8, now() + $9::interval)`,
		NewID(), m.Kind, m.Recipient, m.Subject, m.Body, m.TraceID, m.Known, m.OnlyFrom, valid)
}

// ClaimMail takes the next mail that is due and moves its next attempt into the future, further than one attempt can take, so that a crash while sending
// repeats the mail later instead of losing it. Several replicas never get the same one.
func (t *Tx) ClaimMail(ctx context.Context) (*Mail, error) {
	if err := t.exec(ctx, `update mail_outbox set done_at = now(), result = 'dropped', body = ''
		where done_at is null and drop_after < now()`); err != nil {
		return nil, err
	}
	mails, err := collect[Mail](ctx, t, `update mail_outbox set attempts = attempts + 1,
			send_after = now() + least(interval '10 minutes', interval '1 minute' * power(3, attempts))
		where id = (select id from mail_outbox where done_at is null and send_after <= now()
			order by send_after, id limit 1 for update skip locked)
		returning id, kind, recipient, subject, body, trace_id, attempts, known, only_from`)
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
	return t.one(ctx, `update mail_outbox set done_at = now(), result = $2, body = '' where id = $1`, id, result)
}
