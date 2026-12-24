// Package jobs does the work that no request waits for: sending mail and deleting what has expired.
package jobs

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"strings"
	"sync"
	"time"

	"github.com/layer87-labs/nosquare/internal/server/mail"
	"github.com/layer87-labs/nosquare/internal/server/obs"
	"github.com/layer87-labs/nosquare/internal/server/store"
)

// Outbox sends the mails that wait in the database. Several replicas can run one each.
type Outbox struct {
	Store  *store.Store
	Sender mail.Sender // nil when no relay is configured; mails are then dropped
	// MayReceive decides whether an address gets a sign-in mail.
	MayReceive func(ctx context.Context, tx *store.Tx, email string) (bool, error)
	PerDay     int // for the whole instance
	Log        *slog.Logger
	Mails      *obs.Family // by kind and result

	// Whether an address has an account decides whether a mail leaves, and nobody may learn that from the time their own
	// mail takes. So mails do not wait for each other: each one has a slot of its own, which it holds for Hold whether
	// something is sent or not, and is delayed by a random part of Jitter.
	Parallel     int // slots; 0: 1
	Hold, Jitter time.Duration

	wake  chan struct{}
	slots chan struct{}
}

// NewOutbox prepares the outbox; its channel has to exist before the first Kick.
func NewOutbox(o Outbox) *Outbox {
	o.wake = make(chan struct{}, 1)
	o.slots = make(chan struct{}, max(1, o.Parallel))
	return &o
}

// Kick makes the outbox look for new mail now.
func (o *Outbox) Kick() {
	select {
	case o.wake <- struct{}{}:
	default: // it is going to look anyway
	}
}

// Run works until the context ends.
func (o *Outbox) Run(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	var running sync.WaitGroup
	defer running.Wait()
	for {
		for o.step(ctx, &running) {
		}
		select {
		case <-ctx.Done():
			return
		case <-o.wake:
		case <-ticker.C:
		}
	}
}

// step takes one mail, deals with it in the background and tells whether there may be more.
func (o *Outbox) step(ctx context.Context, running *sync.WaitGroup) bool {
	select {
	case o.slots <- struct{}{}:
	case <-ctx.Done():
		return false
	}
	begin := time.Now()
	m := o.claim(ctx)
	if m == nil {
		<-o.slots
		return false
	}
	running.Go(func() {
		defer func() { <-o.slots }()
		if o.Jitter > 0 {
			pause(ctx, rand.N(o.Jitter))
		}
		ctx := obs.WithTrace(ctx, m.TraceID)
		result, err := o.decide(ctx, *m)
		if err != nil {
			o.failed(ctx, err)
		} else if result == "" {
			result = o.send(ctx, *m)
		}
		if result != "" {
			o.Mails.Inc(m.Kind, result)
		}
		pause(ctx, o.Hold-time.Since(begin))
	})
	return true
}

func (o *Outbox) failed(ctx context.Context, err error) {
	if ctx.Err() == nil {
		o.Log.ErrorContext(ctx, "outbox failed", "error", err)
	}
}

func pause(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// claim takes the next mail. This follows a request at once, and whoever sends the next request can feel what the
// database is doing, so it has to be the same for every mail: whether the address has an account is asked in decide.
func (o *Outbox) claim(ctx context.Context) (m *store.Mail) {
	if err := o.Store.As(ctx, store.System, func(tx *store.Tx) (err error) {
		m, err = tx.ClaimMail(ctx)
		return err
	}); err != nil {
		o.failed(ctx, err)
		return nil
	}
	return m
}

// decide tells whether a mail may leave; if not, result says why.
func (o *Outbox) decide(ctx context.Context, m store.Mail) (result string, err error) {
	err = o.Store.As(ctx, store.System, func(tx *store.Tx) error {
		if m.Kind == store.MailSignIn {
			if ok, err := o.MayReceive(ctx, tx, m.Recipient); err != nil {
				return err
			} else if !ok {
				result = store.MailRefused
				return tx.FinishMail(ctx, m.ID, result)
			}
		}
		if o.Sender == nil {
			result = store.MailDropped
			return tx.FinishMail(ctx, m.ID, result)
		}
		if m.Attempts > 1 {
			return nil // counted at the first attempt
		}
		// counted here and not when somebody asks, so that made-up addresses cannot use up the limit for everybody
		if ok, err := tx.Allow(ctx, store.Rate{Bucket: "mail-instance", Limit: o.PerDay, Window: 24 * time.Hour}); err != nil {
			return err
		} else if !ok {
			result = store.MailRefused
			return tx.FinishMail(ctx, m.ID, result)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return result, nil
}

func (o *Outbox) send(ctx context.Context, m store.Mail) string {
	_, domain, _ := strings.Cut(m.Recipient, "@")
	log := o.Log.With("kind", m.Kind, "domain", domain, "attempt", m.Attempts)
	result := store.MailSent
	if err := o.Sender.Send(ctx, mail.Message{To: m.Recipient, Subject: m.Subject, Body: m.Body, HTML: m.HTML, Language: m.Language}); err != nil {
		log.WarnContext(ctx, "mail not sent", "error", mail.Describe(err))
		if !mail.Permanent(err) {
			return "" // stays in the outbox until it is too old
		}
		result = store.MailDropped
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second) // also when the server is stopping
	defer cancel()
	if err := o.Store.As(ctx, store.System, func(tx *store.Tx) error { return tx.FinishMail(ctx, m.ID, result) }); err != nil {
		log.ErrorContext(ctx, "outbox failed", "error", err)
		return ""
	}
	log.InfoContext(ctx, "mail handled", "result", result)
	return result
}

// Every does something at an interval until the context ends.
func Every(ctx context.Context, interval time.Duration, log *slog.Logger, name string, do func(context.Context) error) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if err := do(ctx); err != nil && ctx.Err() == nil {
			log.ErrorContext(ctx, name+" failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Sweep deletes expired rows every hour until the context ends.
func Sweep(ctx context.Context, s *store.Store, log *slog.Logger) {
	Every(ctx, time.Hour, log, "sweep", func(ctx context.Context) error {
		return s.As(ctx, store.System, func(tx *store.Tx) error { return tx.Sweep(ctx) })
	})
}
