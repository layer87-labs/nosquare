package jobs_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/layer87-labs/nosquare/internal/server/config"
	"github.com/layer87-labs/nosquare/internal/server/jobs"
	"github.com/layer87-labs/nosquare/internal/server/mail"
	"github.com/layer87-labs/nosquare/internal/server/obs"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/testdb"
)

// post is an instance with a message to three people and a relay that keeps what it gets.
type post struct {
	t        *testing.T
	db       *testdb.DB
	owner    *pgx.Conn
	boss     store.Actor
	message  string
	messages *jobs.Messages
	outbox   *jobs.Outbox

	mu   sync.Mutex
	got  []mail.Message
	fail error
}

func (p *post) Send(_ context.Context, m mail.Message) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fail != nil {
		return p.fail
	}
	p.got = append(p.got, m)
	return nil
}

func (p *post) arrived() []mail.Message {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]mail.Message(nil), p.got...)
}

func (p *post) as(actor store.Actor, fn func(context.Context, *store.Tx) error) {
	p.t.Helper()
	if err := p.db.Store.As(p.t.Context(), actor, func(tx *store.Tx) error { return fn(p.t.Context(), tx) }); err != nil {
		p.t.Fatal(err)
	}
}

func (p *post) sql(sql string) {
	p.t.Helper()
	if _, err := p.owner.Exec(p.t.Context(), sql); err != nil {
		p.t.Fatal(err)
	}
}

func (p *post) count(sql string) (n int) {
	p.t.Helper()
	if err := p.owner.QueryRow(p.t.Context(), sql).Scan(&n); err != nil {
		p.t.Fatal(err)
	}
	return n
}

// until waits for a number that a query has to reach.
func (p *post) until(want int, sql string) {
	p.t.Helper()
	n := 0
	for range 6000 {
		if n = p.count(sql); n == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	p.t.Fatalf("%s: %d instead of %d", sql, n, want)
}

func (p *post) step(want bool) {
	p.t.Helper()
	if moved, err := p.messages.Step(p.t.Context()); err != nil || moved != want {
		p.t.Fatalf("moved: %v (%v)", moved, err)
	}
}

// run starts the outbox; the function that comes back stops it.
func (p *post) run() func() {
	ctx, cancel := context.WithCancel(p.t.Context())
	done := make(chan struct{})
	go func() { defer close(done); p.outbox.Run(ctx) }()
	return func() { cancel(); <-done }
}

const waiting = `select count(*) from mail_outbox where done_at is null`

func newPost(t *testing.T, kind string, more ...string) *post {
	t.Helper()
	p := &post{t: t, db: testdb.New(t)}
	var err error
	if p.owner, err = pgx.Connect(t.Context(), p.db.OwnerURL); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.owner.Close(context.Background()) })
	base, _ := url.Parse("https://house.example.org") // is one
	c := &config.Config{BaseURL: base, InstanceName: "Test", Limits: config.DefaultLimits}
	p.outbox = jobs.NewOutbox(jobs.Outbox{Store: p.db.Store, Sender: p, PerDay: 10, Log: obs.NewLogger(io.Discard),
		Mails: obs.Meter{}.Counter("mails", "mail", "", "kind", "result")})
	p.messages = &jobs.Messages{Store: p.db.Store, Config: c, Outbox: p.outbox, Log: obs.NewLogger(io.Discard)}
	people := [][2]string{{"ada@example.org", "en"}, {"berta@example.org", "de"}}
	for _, address := range more {
		people = append(people, [2]string{address, "en"})
	}
	people = append(people, [2]string{"boss@example.org", "en"})
	for _, person := range people {
		p.as(store.Auth, func(ctx context.Context, tx *store.Tx) error {
			account, err := tx.EnsureAccount(ctx, person[0], "", "", person[1], nil)
			p.boss = store.Account(account.ID)
			return err
		})
		p.as(p.boss, func(ctx context.Context, tx *store.Tx) error { return tx.SetNews(ctx, true, "News") })
	}
	p.sql(`update accounts set is_admin = true where email = 'boss@example.org'`)
	p.as(p.boss, func(ctx context.Context, tx *store.Tx) (err error) {
		p.message, err = tx.DraftMessage(ctx, store.Message{Kind: kind, English: store.Texts{Subject: "Hello", Text: "Text"}, German: store.Texts{Subject: "Hallo", Text: "Text"}})
		if err != nil {
			return err
		}
		m, err := tx.MessageOf(ctx, p.message)
		if err != nil {
			return err
		}
		if _, err = tx.AskMessageCode(ctx, m.ID, m.Content, int64(len(people)), []byte("code"), time.Minute); err != nil {
			return err
		}
		if outcome, err := tx.StartMessage(ctx, m.ID, []byte("code")); err != nil || outcome != store.MessageStarted {
			return errors.Join(errors.New("not started: "+outcome), err)
		}
		return nil
	})
	return p
}

func TestEverybodyGetsAMessageOnceInTheirLanguage(t *testing.T) {
	p := newPost(t, store.MessageNews)
	for range 3 {
		p.step(true)
	}
	p.step(false)
	defer p.run()()
	p.until(0, waiting)
	p.step(false)
	links := map[string]bool{}
	subjects := map[string]string{}
	for _, m := range p.arrived() {
		subjects[m.To] = m.Subject
		links[m.Unsubscribe] = true
		if !strings.HasPrefix(m.Unsubscribe, "https://house.example.org/unsubscribe/") || !strings.Contains(m.Body, m.Unsubscribe) || !strings.Contains(m.HTML, m.Unsubscribe) {
			t.Errorf("link %q in %s", m.Unsubscribe, m.Body)
		}
	}
	if len(p.arrived()) != 3 || len(links) != 3 || subjects["ada@example.org"] != "Hello" || subjects["berta@example.org"] != "Hallo" {
		t.Errorf("%d mails with %d links: %v", len(p.arrived()), len(links), subjects)
	}
	if p.count(`select count(*) from messages where state = 'done' and sent = 3 and failed = 0`) != 1 {
		t.Error("not counted")
	}
	if p.count(`select count(*) from mail_outbox where body <> '' or html <> '' or unsubscribe <> ''`) != 0 {
		t.Error("the links stay in the outbox")
	}
}

// Threat: a message to everybody holds up the mails that people wait for, or uses up those of the day.
func TestSignInGoesBeforeMessages(t *testing.T) {
	p := newPost(t, store.MessageService)
	for range 3 {
		p.step(true)
	}
	p.sql(`update mail_outbox set created_at = now() - interval '1 hour', send_after = now() - interval '1 hour'`)
	p.as(store.System, func(ctx context.Context, tx *store.Tx) error {
		return tx.Queue(ctx, store.Mail{Kind: store.MailSignIn, Recipient: "ada@example.org", Subject: "Link", Body: "b"}, time.Hour)
	})
	var first *store.Mail
	p.as(store.System, func(ctx context.Context, tx *store.Tx) (err error) { first, err = tx.ClaimMail(ctx); return err })
	if first == nil || first.Kind != store.MailSignIn {
		t.Fatalf("first goes %+v", first)
	}
	for n := range 2 { // one mail of a message at a time, so the other places stay free
		var next *store.Mail
		p.as(store.System, func(ctx context.Context, tx *store.Tx) (err error) { next, err = tx.ClaimMail(ctx); return err })
		if (next != nil) != (n == 0) {
			t.Errorf("claim %d: %+v", n, next)
		}
	}
	if p.count(`select count(*) from rate_events where bucket = 'mail-instance'`) != 0 {
		t.Error("counts towards the mails of the day")
	}
}

// Threat: the server stops while it hands a mail over, and people get it twice.
func TestAMailThatMayHaveArrivedIsNotSentAgain(t *testing.T) {
	p := newPost(t, store.MessageService)
	p.step(true)
	p.as(store.System, func(ctx context.Context, tx *store.Tx) error { _, err := tx.ClaimMail(ctx); return err }) // and then the server is gone
	p.sql(`update mail_outbox set send_after = now() - interval '1 second'`)
	defer p.run()()
	p.until(0, waiting)
	if len(p.arrived()) != 0 || p.count(`select count(*) from mail_outbox where reason = 'unsure'`) != 1 || p.count(`select count(*) from message_recipients where state = 'failed'`) != 1 {
		t.Errorf("%d mails sent", len(p.arrived()))
	}
}

func TestAMessageWaitsForTheRelay(t *testing.T) {
	p := newPost(t, store.MessageService)
	p.fail = &textproto.Error{Code: 535, Msg: "wrong password"}
	p.step(true)
	stop := p.run()
	p.until(1, `select count(*) from mail_outbox where attempts = 1 and not sending and done_at is null`)
	stop()
	p.mu.Lock()
	p.fail = nil
	p.mu.Unlock()
	p.sql(`update mail_outbox set send_after = now()`)
	defer p.run()()
	p.until(0, waiting)
	if len(p.arrived()) != 1 {
		t.Errorf("%d mails", len(p.arrived()))
	}
}

func TestMessagesOfTheDay(t *testing.T) {
	p := newPost(t, store.MessageService)
	p.messages.Config.Limits.MessagesPerDay = 2
	p.step(true)
	p.step(true)
	p.step(false)
	if n := p.count(`select count(*) from message_recipients where state = 'waiting'`); n != 1 {
		t.Errorf("%d wait for tomorrow", n)
	}
	p.sql(`update rate_events set at = at - interval '25 hours'`)
	p.step(true)
}

func TestNothingLeavesAfterTheStop(t *testing.T) {
	p := newPost(t, store.MessageNews)
	p.step(true)
	p.as(p.boss, func(ctx context.Context, tx *store.Tx) error { return tx.StopMessage(ctx, p.message) })
	p.step(false)
	defer p.run()()
	p.until(0, waiting)
	p.step(false)
	if len(p.arrived()) != 0 || p.count(`select left_out from messages where state = 'stopped' and finished_at is not null`) != 3 {
		t.Errorf("%d mails after the stop", len(p.arrived()))
	}
}

// relay is a mail server that asks to come back later for addresses of one domain. It returns who got a mail.
func relay(t *testing.T, later string) (config.SMTP, func() []string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	var mu sync.Mutex
	var got []string
	serve := func(conn net.Conn) {
		defer func() { _ = conn.Close() }()
		_, _ = fmt.Fprint(conn, "220 test\r\n")
		to, text := "", false
		for lines := bufio.NewScanner(conn); lines.Scan(); {
			line, answer := lines.Text(), "250 ok"
			switch {
			case text && line != ".":
				continue
			case text:
				text = false
				mu.Lock()
				got = append(got, to)
				mu.Unlock()
			case strings.HasPrefix(line, "RCPT") && strings.Contains(line, later):
				answer = "450 4.1.2 Domain not found"
			case strings.HasPrefix(line, "RCPT"):
				to = line
			case line == "DATA":
				text, answer = true, "354 go on"
			}
			_, _ = fmt.Fprint(conn, answer+"\r\n")
		}
	}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go serve(conn)
		}
	}()
	return config.SMTP{Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port, TLS: "none"}, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), got...)
	}
}

// Threat: a few addresses whose domain has gone hold up a message to everybody.
func TestAddressesThatHaveToWaitStepAside(t *testing.T) {
	var gone []string
	for n := range 7 {
		gone = append(gone, fmt.Sprintf("p%d@gone.example.net", n))
	}
	p := newPost(t, store.MessageService, gone...)
	p.sql(`update message_recipients set id = ('00000000-0000-0000-0000-' || lpad(right(id::text, 6), 12, '0'))::uuid
		where account_id in (select id from accounts where email like '%gone%')`) // first in the list
	settings, got := relay(t, "gone.example.net")
	p.outbox.Sender = mail.SMTP{Config: settings}
	defer p.run()()
	for range 1000 {
		if _, err := p.messages.Step(t.Context()); err != nil {
			t.Fatal(err)
		}
		if len(got()) == 3 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(got()) != 3 {
		t.Fatalf("arrived: %v", got())
	}
	p.until(7, `select count(*) from mail_outbox where deferred and done_at is null and not sending
		and send_after > now() + interval '25 minutes' and drop_after < now() + interval '36 hours'`)
	p.sql(`update mail_outbox set drop_after = now() where deferred`)
	p.outbox.Kick()
	p.until(7, `select count(*) from message_recipients where state = 'failed'`)
}
