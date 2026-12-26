package jobs_test

import (
	"context"
	"io"
	"net/textproto"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/layer87-labs/nosquare/internal/server/jobs"
	"github.com/layer87-labs/nosquare/internal/server/mail"
	"github.com/layer87-labs/nosquare/internal/server/obs"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/testdb"
)

type refusing struct{}

func (refusing) Send(context.Context, mail.Message) error {
	return &textproto.Error{Code: 550, Msg: "no such user ada@example.org"}
}

func TestRefusedMailLosesItsTextAndIsNotInTheLog(t *testing.T) {
	db := testdb.New(t)
	if err := db.Store.As(t.Context(), store.System, func(tx *store.Tx) error {
		return tx.Queue(t.Context(), store.Mail{Kind: store.MailApproval, Recipient: "ada@example.org", Subject: "s", Body: "secret-link"}, time.Hour)
	}); err != nil {
		t.Fatal(err)
	}
	var log strings.Builder
	outbox := jobs.NewOutbox(jobs.Outbox{Store: db.Store, Sender: refusing{}, PerDay: 10, Log: obs.NewLogger(io.Writer(&log)),
		Mails: obs.Meter{}.Counter("mails", "mail", "", "kind", "result")})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); outbox.Run(ctx) }()
	conn, err := pgx.Connect(t.Context(), db.OwnerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	var body, result string
	for range 3000 {
		if err := conn.QueryRow(t.Context(), `select body, result from mail_outbox`).Scan(&body, &result); err != nil {
			t.Fatal(err)
		}
		if result != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
	if result != "dropped" || body != "" {
		t.Errorf("result %q, text %q", result, body)
	}
	if !strings.Contains(log.String(), "relay answered 550") || strings.Contains(log.String(), "ada@") || strings.Contains(log.String(), "secret") {
		t.Errorf("log: %s", log.String())
	}
}

// Threat: the request that follows one for somebody else's address tells whether that address has an account. The
// transaction right after a request must therefore not depend on it: the question is asked after a random delay only.
func TestNothingIsDecidedBeforeTheDelay(t *testing.T) {
	db := testdb.New(t)
	if err := db.Store.As(t.Context(), store.System, func(tx *store.Tx) error {
		return tx.Queue(t.Context(), store.Mail{Kind: store.MailSignIn, Recipient: "ada@example.org", Subject: "s", Body: "b"}, time.Hour)
	}); err != nil {
		t.Fatal(err)
	}
	var asked atomic.Bool
	outbox := jobs.NewOutbox(jobs.Outbox{Store: db.Store, Sender: refusing{}, PerDay: 10, Log: obs.NewLogger(io.Discard),
		Mails: obs.Meter{}.Counter("mails", "mail", "", "kind", "result"), Jitter: 1000 * time.Hour,
		Standing: func(context.Context, *store.Tx, store.Mail) (jobs.Standing, error) {
			asked.Store(true)
			return jobs.First, nil
		}})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); outbox.Run(ctx) }()
	conn, err := pgx.Connect(t.Context(), db.OwnerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	attempts := 0
	for range 3000 {
		if err := conn.QueryRow(t.Context(), `select attempts from mail_outbox`).Scan(&attempts); err != nil {
			t.Fatal(err)
		}
		if attempts > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	if attempts != 1 || asked.Load() {
		t.Errorf("%d attempts, asked for the account: %v", attempts, asked.Load())
	}
	var counted int
	if err := conn.QueryRow(t.Context(), `select count(*) from rate_events where bucket = 'mail-instance'`).Scan(&counted); err != nil || counted != 0 {
		t.Errorf("counted %d times (%v)", counted, err)
	}
	cancel()
	<-done
}
