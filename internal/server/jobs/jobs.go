// Package jobs does the work that no request waits for: sending mail and deleting what has expired.
package jobs

import (
	"context"
	"encoding/hex"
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
	// Standing says how much of the mails of a day a mail may use up; nil: everything.
	Standing func(ctx context.Context, tx *store.Tx, m store.Mail) (Standing, error)
	PerDay   int // for the whole instance
	Log      *slog.Logger
	Mails    obs.Counter // by kind and result

	// Whether an address has an account decides whether a mail leaves, and nobody may learn that from the time their own
	// mail takes. So mails do not wait for each other: each one has a slot of its own, which it holds for Hold whether
	// something is sent or not, and is delayed by a random part of Jitter.
	Parallel     int // slots; 0: 1
	Hold, Jitter time.Duration

	wake  chan struct{}
	slots chan struct{}
}

// Standing of a mail says how much of the mails of a day may be used up already when it goes out. What is left then is
// the reserve of all those above, which nobody below can touch.
type Standing int

const (
	Refused  Standing = iota // gets none
	Stranger                 // an address without an account, and all invitations
	Notice                   // about something others have done
	New                      // sign-in to one of the accounts that anybody can make, see Settled; a fifth of the day at most, a twentieth from one network
	Second                   // sign-in to any other account
	Known                    // the same in a browser that has signed in before, or an administrator has caused it
	First                    // sign-in of an administrator, who is needed when somebody uses up all others
)

// Share is the part of the mails of a day at which mails of this standing stop.
func (s Standing) Share(perDay int) int {
	tenths := map[Standing]int{Stranger: 5, Notice: 5, New: 7, Second: 8, Known: 9, First: 10}
	return perDay - perDay*(10-tenths[s])/10
}

// To an address without an account. Nobody there has asked us for anything, as far as we know.
const (
	perStranger       = 5  // in a day
	perStrangerWeekly = 10 // in 7 days
)

// Invitations to one address, whoever sends them. They count alike with and without an account, because whoever invites
// sees whether the mail has gone out and would learn from a difference which addresses have one.
const (
	perInvited       = 3
	perInvitedWeekly = 7
)

// MailsOfTheDay is the counter of all mails of the instance.
const MailsOfTheDay = "mail-instance"

// NewOutbox prepares the outbox; its channel has to exist before the first Kick.
func NewOutbox(o Outbox) *Outbox {
	o.wake = make(chan struct{}, 1)
	o.slots = make(chan struct{}, max(1, o.Parallel))
	for _, kind := range store.MailKinds {
		for _, result := range []string{store.MailSent, store.MailDropped, store.MailRefused} {
			o.Mails.Zero(kind, result)
		}
	}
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
			if m.RecipientID != "" {
				o.again(ctx, m.ID, false)
			}
		} else if result == "" {
			result = o.send(ctx, *m)
		}
		if result != "" {
			o.Mails.Inc(ctx, m.Kind, result)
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
		if m.RecipientID != "" { // counted by Messages before it came here
			due, err := tx.MessageDue(ctx, m.RecipientID)
			if err != nil || due && o.Sender != nil {
				return err
			} else if !due {
				result = store.MailRefused
				return tx.FinishMail(ctx, m.ID, result, store.ReasonOver)
			}
			result = store.MailDropped
			return tx.FinishMail(ctx, m.ID, result, mail.ReasonRelay)
		}
		standing := First
		if o.Standing != nil {
			if standing, err = o.Standing(ctx, tx, m); err != nil {
				return err
			} else if standing == Refused {
				result = store.MailRefused
				return tx.FinishMail(ctx, m.ID, result, store.ReasonLimit)
			}
		}
		if o.Sender == nil {
			result = store.MailDropped
			return tx.FinishMail(ctx, m.ID, result, mail.ReasonRelay)
		}
		if m.Attempts > 1 {
			return nil // counted at the first attempt
		}
		// counted here and not when somebody asks, so that made-up addresses cannot use up the limit for everybody
		rates := []store.Rate{{Bucket: MailsOfTheDay, Limit: standing.Share(o.PerDay), Window: 24 * time.Hour}}
		if standing == New { // or they would use up what is there for those who want to join
			rates = append(rates, store.Rate{Bucket: MailsOfTheDay + "-new", Limit: max(o.PerDay/5, 1), Window: 24 * time.Hour},
				store.Rate{Bucket: MailsOfTheDay + "-new@" + m.Network, Limit: max(o.PerDay/20, 1), Window: 24 * time.Hour})
		}
		to := func(name string, day, week int) {
			address := store.Weekly + name + ":" + hex.EncodeToString(store.Hash(m.Recipient))
			rates = append(rates, store.Rate{Bucket: address, Limit: day, Window: 24 * time.Hour},
				store.Rate{Bucket: address, Limit: week, Window: 7 * 24 * time.Hour})
		}
		if m.Kind == store.MailInvitation {
			to("invited", perInvited, perInvitedWeekly)
		} else if standing == Stranger {
			to("stranger", perStranger, perStrangerWeekly)
		}
		if ok, err := tx.Allow(ctx, rates...); err != nil {
			return err
		} else if !ok {
			result = store.MailRefused
			return tx.FinishMail(ctx, m.ID, result, store.ReasonLimit)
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
	result, reason := store.MailSent, ""
	if err := o.Sender.Send(ctx, mail.Message{To: m.Recipient, Subject: m.Subject, Body: m.Body, HTML: m.HTML, Language: m.Language, Unsubscribe: m.Unsubscribe}); err != nil {
		log.WarnContext(ctx, "mail not sent", "error", mail.Describe(err))
		// a message waits until the relay works again, it must not fail for everybody meanwhile
		if message := m.RecipientID != ""; !mail.Permanent(err) || message && mail.Reason(err) == mail.ReasonRelay {
			if message && !mail.Unsure(err) {
				o.again(ctx, m.ID, mail.Deferred(err))
			}
			return "" // stays in the outbox until it is too old
		}
		result, reason = store.MailDropped, mail.Reason(err)
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second) // also when the server is stopping
	defer cancel()
	if err := o.Store.As(ctx, store.System, func(tx *store.Tx) error { return tx.FinishMail(ctx, m.ID, result, reason) }); err != nil {
		log.ErrorContext(ctx, "outbox failed", "error", err)
		return ""
	}
	log.InfoContext(ctx, "mail handled", "result", result)
	return result
}

// again lets the mail of a message be tried once more. If this fails, the mail counts as unsure and is not sent again.
func (o *Outbox) again(ctx context.Context, mail string, deferred bool) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := o.Store.As(ctx, store.System, func(tx *store.Tx) error {
		if deferred {
			return tx.Deferred(ctx, mail, deferredPause, deferredValid)
		}
		return tx.NotSent(ctx, mail)
	}); err != nil {
		o.failed(ctx, err)
	}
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
