package store

import (
	"context"
	"time"
)

// Kinds of messages; the mails of a message have the same kind.
const (
	MessageService = "service" // about running the instance, to every active account
	MessageNews    = "news"    // to people who agreed
)

// Texts is a message in one language.
type Texts struct{ Subject, Text string }

// Message is what the administration writes to the users, with numbers and without names.
type Message struct {
	ID, Kind                 string
	English, German          Texts
	State, Author            string // draft, sending, stopped or done
	CreatedAt                time.Time
	StartedAt, FinishedAt    *time.Time // finished: nothing is on its way any more
	Sent, Failed, Left, Open int64      // left out: locked, closed or withdrawn in the meantime, or stopped
	Found                    int64
	Content                  string // to tell whether kind or texts have changed
}

// In returns the texts for a language.
func (m Message) In(language string) Texts {
	if language == "de" {
		return m.German
	}
	return m.English
}

// Stopping tells whether a stopped message still has a mail on its way.
func (m Message) Stopping() bool { return m.State == "stopped" && m.FinishedAt == nil }

type messageRow struct {
	ID, Kind, SubjectEN, TextEN, SubjectDE, TextDE, State, Author string
	CreatedAt                                                     time.Time
	StartedAt, FinishedAt                                         *time.Time
	Sent, Failed, Left, Open, Found                               int64
	Content                                                       string
}

func (r messageRow) message() Message {
	return Message{ID: r.ID, Kind: r.Kind, English: Texts{r.SubjectEN, r.TextEN}, German: Texts{r.SubjectDE, r.TextDE}, State: r.State,
		Author: r.Author, CreatedAt: r.CreatedAt, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt,
		Sent: r.Sent, Failed: r.Failed, Left: r.Left, Open: r.Open, Found: r.Found, Content: r.Content}
}

const administeredMessages = `select * from administered_messages($1, $2, $3)`

// Messages lists all messages for an administrator, the latest first.
func (t *Tx) Messages(ctx context.Context, limit, skip int) ([]Message, error) {
	rows, err := collect[messageRow](ctx, t, administeredMessages, nil, limit, skip)
	result := make([]Message, len(rows))
	for i, r := range rows {
		result[i] = r.message()
	}
	return result, err
}

// MessageOf returns one of them.
func (t *Tx) MessageOf(ctx context.Context, id string) (Message, error) {
	row, err := single[messageRow](ctx, t, administeredMessages, id, 1, 0)
	return row.message(), err
}

// DraftMessage stores a new message, which goes to nobody yet.
func (t *Tx) DraftMessage(ctx context.Context, m Message) (string, error) {
	id := NewID()
	return id, t.exec(ctx, `insert into messages (id, kind, subject_en, text_en, subject_de, text_de, created_by) values ($1, $2, $3, $4, $5, $6, $7)`,
		id, m.Kind, m.English.Subject, m.English.Text, m.German.Subject, m.German.Text, t.actor.account)
}

// ChangeMessage changes a draft.
func (t *Tx) ChangeMessage(ctx context.Context, m Message) error {
	return t.one(ctx, `update messages set kind = $2, subject_en = $3, text_en = $4, subject_de = $5, text_de = $6 where id = $1 and state = 'draft'`,
		m.ID, m.Kind, m.English.Subject, m.English.Text, m.German.Subject, m.German.Text)
}

// DiscardMessage deletes a draft.
func (t *Tx) DiscardMessage(ctx context.Context, id string) error {
	return t.one(ctx, `delete from messages where id = $1 and state = 'draft'`, id)
}

// MessageReach tells how many people a message of a kind would go to now.
func (t *Tx) MessageReach(ctx context.Context, kind string) (count int64, err error) {
	err = t.tx.QueryRow(ctx, `select message_reach($1)`, kind).Scan(&count)
	return count, err
}

// What can come of asking for a code and of using it.
const (
	CodeAsked      = "asked"
	MessageStarted = "started"
	CodeWrong      = "code"    // or too old, used up, or somebody else's
	OtherContent   = "changed" // the message is not the one that was looked at
	OtherPeople    = "people"  // it would go to another number of people, or to nobody
)

// AskMessageCode keeps a code for a draft with the content and the number of people that the administrator has confirmed.
func (t *Tx) AskMessageCode(ctx context.Context, id, content string, people int64, code []byte, valid time.Duration) (string, error) {
	return t.outcome(ctx, `select ask_message_code($1, $2, $3, $4, $5)`, id, content, people, code, valid)
}

// StartMessage sends a draft. Unless it returns an error, the transaction has to be committed: a wrong code counts.
func (t *Tx) StartMessage(ctx context.Context, id string, code []byte) (string, error) {
	return t.outcome(ctx, `select start_message($1, $2)`, id, code)
}

func (t *Tx) outcome(ctx context.Context, sql string, args ...any) (string, error) {
	var result *string
	if err := t.tx.QueryRow(ctx, sql, args...).Scan(&result); err != nil {
		return "", err
	}
	if result == nil {
		return "", ErrNotFound
	}
	return *result, nil
}

// StopMessage ends the dispatch of a message for good.
func (t *Tx) StopMessage(ctx context.Context, id string) error {
	return t.done(ctx, `select stop_message($1)`, id)
}

// Recipient is the next one of a message, with the message.
type Recipient struct {
	ID, Kind, Email, Language string
	SubjectEN, TextEN         string
	SubjectDE, TextDE         string
}

// NextRecipient takes the next one out of the lists of all messages; nil: nobody waits. The hash is that of the link that
// ends the news.
func (t *Tx) NextRecipient(ctx context.Context, tokenHash []byte) (*Recipient, error) {
	found, err := collect[Recipient](ctx, t, `select * from next_recipient($1)`, tokenHash)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], nil
}

// MessagesOnTheWay counts the mails of messages in the outbox: those that are next, and those that the relay did not take
// for their address yet.
func (t *Tx) MessagesOnTheWay(ctx context.Context) (next, deferred int, err error) {
	err = t.tx.QueryRow(ctx, `select count(*) filter (where not deferred), count(*) filter (where deferred) from mail_outbox
		where recipient_id is not null and done_at is null`).Scan(&next, &deferred)
	return next, deferred, err
}

// MessageDue tells whether the mail of a message may still leave.
func (t *Tx) MessageDue(ctx context.Context, recipient string) (due bool, err error) {
	err = t.tx.QueryRow(ctx, `select message_due($1)`, recipient).Scan(&due)
	return due, err
}

// FinishMessages closes the messages of which nothing is on its way any more.
func (t *Tx) FinishMessages(ctx context.Context) error {
	return t.exec(ctx, `select finish_messages()`)
}

// NotSent says that the relay did not take the mail of a message, so that it is tried again.
func (t *Tx) NotSent(ctx context.Context, mail string) error {
	return t.exec(ctx, `update mail_outbox set sending = false where id = $1`, mail)
}

// Deferred says the same when only this address was the reason. Such mails stand behind all others and have less time.
func (t *Tx) Deferred(ctx context.Context, mail string, pause, valid time.Duration) error {
	return t.exec(ctx, `update mail_outbox set sending = false, deferred = true, send_after = greatest(send_after, now() + $2::interval),
		drop_after = least(drop_after, now() + $3::interval) where id = $1`, mail, pause, valid)
}

// Consent is one time that somebody agreed to get news.
type Consent struct {
	Wording     string
	AgreedAt    time.Time
	WithdrawnAt *time.Time
	WithdrawnBy string // account, link, or request: the person wrote to the operator
}

// Consents are those of the current account, the latest first. Only the first one can be in force.
func (t *Tx) Consents(ctx context.Context) ([]Consent, error) {
	return collect[Consent](ctx, t, `select wording, agreed_at, withdrawn_at, coalesce(withdrawn_by, '') from news_consents
		where account_id = $1 order by withdrawn_at is null desc, agreed_at desc`, t.actor.account)
}

// NewsOffered tells whether the current account has been asked about news.
func (t *Tx) NewsOffered(ctx context.Context) (offered bool, err error) {
	err = t.tx.QueryRow(ctx, `select news_offered_at is not null from accounts where id = $1`, t.actor.account).Scan(&offered)
	return offered, err
}

// SetNews records that the current account agrees to news in these words, or no longer.
func (t *Tx) SetNews(ctx context.Context, wanted bool, wording string) error {
	return t.exec(ctx, `select set_news($1, $2)`, wanted, wording)
}

// Unsubscribe ends the news for whoever got the link. It does not tell whether there is such a link.
func (t *Tx) Unsubscribe(ctx context.Context, tokenHash []byte) error {
	return t.exec(ctx, `select unsubscribe($1)`, tokenHash)
}

// OwnMessage is a message that the current account was meant to get.
type OwnMessage struct {
	Kind, Subject string
	StartedAt     time.Time
	State         string
}

// OwnMessages are for the export of one's own data.
func (t *Tx) OwnMessages(ctx context.Context) ([]OwnMessage, error) {
	return collect[OwnMessage](ctx, t, `select * from own_messages()`)
}

// NewsSince tells an administrator since when an account has agreed to news; nil: it has not.
func (t *Tx) NewsSince(ctx context.Context, account string) (since *time.Time, err error) {
	err = t.tx.QueryRow(ctx, `select news_since($1)`, account).Scan(&since)
	return since, err
}

// EndNews ends the consent of somebody who has written to the operator.
func (t *Tx) EndNews(ctx context.Context, account string) error {
	return t.done(ctx, `select end_news($1)`, account)
}
