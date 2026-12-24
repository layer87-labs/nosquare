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
	Invitation                                                  string // that it is about, or empty
	OnlyFrom                                                    string // a network; the mail goes out only to somebody who has signed in from there. Or OnlyAccounts
}

// Queue puts a mail into the outbox. It is sent after the transaction is committed, or dropped when valid is over.
func (t *Tx) Queue(ctx context.Context, m Mail, valid time.Duration) error {
	return t.exec(ctx, `insert into mail_outbox (id, kind, recipient, subject, body, html, language, trace_id, known, only_from, invitation, drop_after)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, nullif($11, '')::uuid, now() + $12::interval)`,
		NewID(), m.Kind, m.Recipient, m.Subject, m.Body, m.HTML, m.Language, m.TraceID, m.Known, m.OnlyFrom, m.Invitation, valid)
}

// ClaimMail takes the next mail that is due and moves its next attempt into the future, further than one attempt can take, so that a crash while sending
// repeats the mail later instead of losing it. Several replicas never get the same one.
func (t *Tx) ClaimMail(ctx context.Context) (*Mail, error) {
	if err := t.exec(ctx, `select finish_mail(id, 'dropped', 'late') from mail_outbox where done_at is null and drop_after < now()`); err != nil {
		return nil, err
	}
	mails, err := collect[Mail](ctx, t, `update mail_outbox set attempts = attempts + 1,
			send_after = now() + least(interval '10 minutes', interval '1 minute' * power(3, attempts))
		where id = (select id from mail_outbox where done_at is null and send_after <= now()
			order by send_after, id limit 1 for update skip locked)
		returning id, kind, recipient, subject, body, html, language, trace_id, attempts, known, only_from, coalesce(invitation::text, '') as invitation`)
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

// Reasons why a mail has not gone out, beside those of mail.Reason.
const (
	ReasonLate  = "late"  // no server has taken it in time
	ReasonLimit = "limit" // the address or the instance has had its share, or the address wants none
)

// FinishMail records the outcome and the reason for it, and deletes the text. An invitation keeps both.
func (t *Tx) FinishMail(ctx context.Context, id, result, reason string) error {
	var done bool
	if err := t.tx.QueryRow(ctx, `select finish_mail($1, $2, $3)`, id, result, reason).Scan(&done); err != nil {
		return err
	}
	if !done {
		return ErrNotFound
	}
	return nil
}

// MailRecord is what an administrator may know about a mail.
type MailRecord struct {
	Kind, Recipient string // the whole address only where an administrator has written to it
	QueuedAt        time.Time
	DoneAt          *time.Time
	Result, Reason  string
	Attempts        int
	SignedIn        bool // since then
	Found           int64
}

// State is waiting, sent, refused (by the server of the address) or held.
func (m MailRecord) State() string {
	switch {
	case m.DoneAt == nil:
		return "waiting"
	case m.Result == MailSent:
		return "sent"
	case m.Result == MailDropped && m.Reason != ReasonLate && m.Reason != "relay" && m.Reason != "":
		return "refused"
	}
	return "held"
}

// MailRecords are the mails of the last day, approvals those of 30 days, newest first. Nothing for anybody but administrators.
func (t *Tx) MailRecords(ctx context.Context, limit, skip int) ([]MailRecord, error) {
	return collect[MailRecord](ctx, t, `select * from administered_mails($1, $2)`, limit, skip)
}
