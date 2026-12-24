package auth

import (
	"cmp"
	"context"
	"strconv"
	"time"

	"github.com/layer87-labs/nosquare/internal/server/mail"
	"github.com/layer87-labs/nosquare/internal/server/store"
)

const codesPerHour = 5 // for messages, one administrator; each allows five attempts

// Message is one that an administrator wants to send.
type Message struct {
	store.Message
	Language string // of the administrator
	Session  string // secret of the session, which binds the code to the browser
}

func (m Message) page(s *Service) string {
	return s.Config.BaseURL.String() + "/admin/messages/" + m.ID
}

func (m Message) hash(code string) []byte { return codeHash("message "+m.ID, m.Session, code) }

// AskMessageCode mails a code to the administrator, without which no message goes out: a stolen session is not enough to
// write to everybody. m.Content is what the administrator has looked at, people the number that was typed in.
func (s *Service) AskMessageCode(ctx context.Context, admin store.Actor, origin store.Origin, email string, m Message, people int64) (outcome string, err error) {
	code := newCode()
	err = s.Store.As(ctx, admin, func(tx *store.Tx) error {
		if outcome, err = tx.AskMessageCode(ctx, m.ID, m.Content, people, m.hash(code), linkValid); err != nil || outcome != store.CodeAsked {
			return err
		}
		if ok, err := tx.Allow(ctx, store.Rate{Bucket: "message-code:" + admin.AccountID(), Limit: codesPerHour, Window: time.Hour}); err != nil {
			return err
		} else if !ok {
			return ErrTooMany
		}
		if m.Message, err = tx.MessageOf(ctx, m.ID); err != nil {
			return err
		}
		return s.tell(ctx, tx, origin, email, m, mail.Confirm, linkValid, "count", strconv.FormatInt(people, 10), "code", code[:4]+"-"+code[4:])
	})
	if err != nil {
		return "", err
	}
	s.Kick()
	return outcome, nil
}

// StartMessage sends a message with the code, and tells every administrator, the one who sends it too.
func (s *Service) StartMessage(ctx context.Context, admin store.Actor, origin store.Origin, m Message, code string) (outcome string, err error) {
	err = s.Store.As(ctx, admin, func(tx *store.Tx) error {
		if outcome, err = tx.StartMessage(ctx, m.ID, m.hash(code)); err != nil || outcome != store.MessageStarted {
			return err // nil commits the failed attempt
		}
		if m.Message, err = tx.MessageOf(ctx, m.ID); err != nil {
			return err
		}
		count := strconv.FormatInt(m.Open, 10)
		for _, email := range s.Config.AdminEmails {
			if err := s.tell(ctx, tx, origin, email, m, mail.Started, approvalValid, "count", count); err != nil {
				return err
			}
		}
		return tx.Audit(ctx, origin, "", "administer.message_send", m.ID, map[string]string{"subject": m.In(m.Language).Subject, "count": count})
	})
	if err != nil {
		return "", err
	}
	s.Kick()
	return outcome, nil
}

// tell queues a mail about a message to an administrator, before all other mails.
func (s *Service) tell(ctx context.Context, tx *store.Tx, origin store.Origin, email string, m Message, kind mail.Kind, valid time.Duration, pairs ...string) error {
	locale, err := tx.LocaleOf(ctx, email)
	if err != nil {
		return err
	}
	language := cmp.Or(locale, m.Language)
	letter := mail.Write(&s.Config, language, kind, append(pairs, "subject", m.In(language).Subject, "link", m.page(s))...)
	return tx.Queue(ctx, store.Mail{Kind: store.MailOffice, Recipient: email, TraceID: origin.TraceID, Urgent: true,
		Subject: letter.Subject, Body: letter.Body, HTML: letter.HTML, Language: letter.Language}, valid)
}
