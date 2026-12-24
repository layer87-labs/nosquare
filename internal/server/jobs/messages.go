package jobs

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"time"

	"github.com/layer87-labs/nosquare/internal/server/config"
	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/mail"
	"github.com/layer87-labs/nosquare/internal/server/store"
)

// Messages moves the mails of messages to the users into the outbox, one after the other and only a few ahead, so that
// the outbox stays short and a stopped message has nearly nothing on its way. Several replicas can run one each.
type Messages struct {
	Store  *store.Store
	Config *config.Config
	Outbox *Outbox
	Log    *slog.Logger
}

const (
	messagesAhead = 5               // in the outbox at a time
	maxDeferred   = 500             // beside them, mails that the relay does not take for their address yet
	messagePace   = 3 * time.Second // between two of them
	messageIdle   = 30 * time.Second
	messageValid  = 72 * time.Hour // then a mail that the relay did not take, whatever the address, has failed
	deferredPause = 30 * time.Minute
	deferredValid = 36 * time.Hour // longer than a day: a relay whose quota is used up often answers this way for everybody
)

// MessagesOfTheDay is the counter of the mails of messages. They do not count towards MailsOfTheDay, so a message takes
// no place from a mail that somebody waits for.
const MessagesOfTheDay = "messages"

// Run works until the context ends.
func (m *Messages) Run(ctx context.Context) {
	for ctx.Err() == nil {
		moved, err := m.Step(ctx)
		if err != nil && ctx.Err() == nil {
			m.Log.ErrorContext(ctx, "messages failed", "error", err)
		}
		if moved {
			pause(ctx, messagePace)
		} else {
			pause(ctx, messageIdle)
		}
	}
}

var errLater = errors.New("the mails of the day are used up")

// Step moves one mail and tells whether there was one. The place in the list, the text and the count of the day change
// together or not at all.
func (m *Messages) Step(ctx context.Context) (moved bool, err error) {
	err = m.Store.As(ctx, store.System, func(tx *store.Tx) error {
		if err := tx.FinishMessages(ctx); err != nil {
			return err
		}
		if next, deferred, err := tx.MessagesOnTheWay(ctx); err != nil || next >= messagesAhead || deferred >= maxDeferred {
			return err
		}
		token := rand.Text()
		to, err := tx.NextRecipient(ctx, store.Hash(token))
		if err != nil || to == nil {
			return err
		}
		if ok, err := tx.Allow(ctx, store.Rate{Bucket: MessagesOfTheDay, Limit: m.Config.Limits.MessagesPerDay, Window: 24 * time.Hour}); err != nil {
			return err
		} else if !ok {
			return errLater // rolls back, so the recipient waits on
		}
		link := ""
		if to.Kind == store.MessageNews {
			link = m.Config.BaseURL.String() + "/unsubscribe/" + token
		}
		moved = true
		return tx.Queue(ctx, MessageMail(m.Config, *to, link), messageValid)
	})
	if errors.Is(err, errLater) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	if moved {
		m.Outbox.Kick()
	}
	return moved, nil
}

// MessageMail is the mail of a message to one person, in their language.
func MessageMail(c *config.Config, to store.Recipient, unsubscribe string) store.Mail {
	language := i18n.Known(to.Language)
	subject, text := to.SubjectEN, to.TextEN
	if language == "de" {
		subject, text = to.SubjectDE, to.TextDE
	}
	letter := mail.WriteMessage(c, language, subject, text, unsubscribe)
	return store.Mail{Kind: to.Kind, Recipient: to.Email, Subject: letter.Subject, Body: letter.Body, HTML: letter.HTML, Language: letter.Language,
		RecipientID: to.ID, Unsubscribe: unsubscribe}
}
