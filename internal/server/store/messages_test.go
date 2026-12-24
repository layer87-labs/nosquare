package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/internal/server/store"
)

var outage = store.Message{Kind: store.MessageService, English: store.Texts{Subject: "Outage", Text: "Down"}, German: store.Texts{Subject: "Ausfall", Text: "Weg"}}

// admin returns the actor of a new administrator.
func (w world) admin(email string) store.Actor {
	w.t.Helper()
	actor := w.account(email)
	w.owner(`update accounts set is_admin = true where email = '` + email + `'`)
	return actor
}

func (w world) draft(admin store.Actor, m store.Message) (id string) {
	w.t.Helper()
	w.must(admin, func(ctx context.Context, tx *store.Tx) (err error) { id, err = tx.DraftMessage(ctx, m); return err })
	return id
}

func (w world) ask(admin store.Actor, id string, people int64, code string) (outcome string) {
	w.t.Helper()
	w.must(admin, func(ctx context.Context, tx *store.Tx) error {
		m, err := tx.MessageOf(ctx, id)
		if err != nil {
			return err
		}
		outcome, err = tx.AskMessageCode(ctx, id, m.Content, people, store.Hash(code), time.Minute)
		return err
	})
	return outcome
}

func (w world) begin(admin store.Actor, id, code string) (outcome string) {
	w.t.Helper()
	w.must(admin, func(ctx context.Context, tx *store.Tx) (err error) {
		outcome, err = tx.StartMessage(ctx, id, store.Hash(code))
		return err
	})
	return outcome
}

// send asks for a code and uses it.
func (w world) send(admin store.Actor, id string, people int64) {
	w.t.Helper()
	if got := w.ask(admin, id, people, "code"); got != store.CodeAsked {
		w.t.Fatalf("no code: %s", got)
	}
	if got := w.begin(admin, id, "code"); got != store.MessageStarted {
		w.t.Fatalf("not started: %s", got)
	}
}

func (w world) next(token string) (found *store.Recipient) {
	w.t.Helper()
	w.must(store.System, func(ctx context.Context, tx *store.Tx) (err error) {
		found, err = tx.NextRecipient(ctx, store.Hash(token))
		return err
	})
	return found
}

func TestNewsGoOnlyToPeopleWhoAgreed(t *testing.T) {
	w := newWorld(t)
	boss, ada, grace := w.admin("boss@example.org"), w.account("ada@example.org"), w.account("grace@example.org")
	reach := func(kind string) (n int64) {
		w.must(boss, func(ctx context.Context, tx *store.Tx) (err error) { n, err = tx.MessageReach(ctx, kind); return err })
		return n
	}
	if service, news := reach("service"), reach("news"); service != 3 || news != 0 {
		t.Fatalf("service messages reach %d, news %d", service, news)
	}
	for _, person := range []store.Actor{ada, ada, grace} { // the second time changes nothing
		w.must(person, func(ctx context.Context, tx *store.Tx) error { return tx.SetNews(ctx, true, "News: now and then") })
	}
	w.owner(`update accounts set disabled = true where email = 'grace@example.org'`)
	if service, news := reach("service"), reach("news"); service != 2 || news != 1 {
		t.Fatalf("with a locked account service messages reach %d, news %d", service, news)
	}

	news := outage
	news.Kind = store.MessageNews
	w.send(boss, w.draft(boss, news), 1)
	if found := w.next("link"); found == nil || found.Email != "ada@example.org" {
		t.Fatalf("goes to %v", found)
	}
	if found := w.next("other"); found != nil {
		t.Errorf("and to %v", found)
	}
	for _, token := range []string{"wrong", "link", "link"} {
		w.must(store.Anonymous, func(ctx context.Context, tx *store.Tx) error { return tx.Unsubscribe(ctx, store.Hash(token)) })
		if left := reach("news"); (left == 1) != (token == "wrong") {
			t.Errorf("%d after the link %q", left, token)
		}
	}
	w.must(ada, func(ctx context.Context, tx *store.Tx) error {
		consents, err := tx.Consents(ctx)
		if err != nil || len(consents) != 1 || consents[0].Wording != "News: now and then" || consents[0].WithdrawnAt == nil || consents[0].WithdrawnBy != "link" {
			t.Errorf("what is kept: %+v (%v)", consents, err)
		}
		messages, err := tx.OwnMessages(ctx)
		if err != nil || len(messages) != 1 || messages[0].Subject != "Outage" {
			t.Errorf("own messages: %+v (%v)", messages, err)
		}
		return nil
	})
	w.must(grace, func(ctx context.Context, tx *store.Tx) error {
		if consents, err := tx.Consents(ctx); err != nil || len(consents) != 1 || consents[0].WithdrawnAt != nil {
			t.Errorf("somebody else's: %+v (%v)", consents, err)
		}
		return nil
	})
}

func TestMessageStartsOnceForTheConfirmedNumber(t *testing.T) {
	w := newWorld(t)
	boss := w.admin("boss@example.org")
	w.account("ada@example.org")
	id := w.draft(boss, outage)
	if got := w.ask(boss, id, 1, "code"); got != store.OtherPeople {
		t.Fatalf("a code for another number of people: %s", got)
	}
	w.send(boss, id, 2)
	for name, step := range map[string]func(context.Context, *store.Tx) error{
		"start again": func(ctx context.Context, tx *store.Tx) error {
			_, err := tx.StartMessage(ctx, id, store.Hash("code"))
			return err
		},
		"change":  func(ctx context.Context, tx *store.Tx) error { m := outage; m.ID = id; return tx.ChangeMessage(ctx, m) },
		"discard": func(ctx context.Context, tx *store.Tx) error { return tx.DiscardMessage(ctx, id) },
	} {
		if err := w.as(boss, step); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	first := w.next("a")
	w.must(boss, func(ctx context.Context, tx *store.Tx) error { return tx.StopMessage(ctx, id) })
	if found := w.next("b"); first == nil || found != nil {
		t.Errorf("first %v, after the stop %v", first, found)
	}
	w.must(store.System, func(ctx context.Context, tx *store.Tx) error {
		if due, err := tx.MessageDue(ctx, first.ID); err != nil || due {
			t.Errorf("still due after the stop (%v)", err)
		}
		return tx.FinishMessages(ctx)
	})
	if w.count(`select count(*) from messages where finished_at is null`) != 1 {
		t.Error("finished with a mail on its way")
	}
}

// Threat: an ordinary account, or nobody at all, writes to everybody or reads who gets what.
func TestOnlyAdministratorsWrite(t *testing.T) {
	w := newWorld(t)
	boss, ada := w.admin("boss@example.org"), w.account("ada@example.org")
	id := w.draft(boss, outage)
	for name, actor := range map[string]store.Actor{"account": ada, "anonymous": store.Anonymous, "sign-in": store.Auth} {
		w.must(actor, func(ctx context.Context, tx *store.Tx) error {
			if list, err := tx.Messages(ctx, 10, 0); err != nil || len(list) != 0 {
				t.Errorf("%s sees %d messages (%v)", name, len(list), err)
			}
			if n, err := tx.MessageReach(ctx, "service"); err != nil || n != 0 {
				t.Errorf("%s counts %d (%v)", name, n, err)
			}
			if found, err := tx.NextRecipient(ctx, store.Hash("x")); err != nil || found != nil {
				t.Errorf("%s takes %v (%v)", name, found, err)
			}
			if _, err := tx.StartMessage(ctx, id, store.Hash("code")); !errors.Is(err, store.ErrNotFound) {
				t.Errorf("%s starts: %v", name, err)
			}
			return nil
		})
		if err := w.as(actor, func(ctx context.Context, tx *store.Tx) error {
			_, err := tx.AskMessageCode(ctx, id, "x", 2, store.Hash("code"), time.Minute)
			return err
		}); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s asks for a code: %v", name, err)
		}
		if err := w.as(actor, func(ctx context.Context, tx *store.Tx) error { _, err := tx.DraftMessage(ctx, outage); return err }); err == nil {
			t.Errorf("%s writes a message", name)
		}
	}
	if err := w.as(boss, func(ctx context.Context, tx *store.Tx) error {
		if n, err := tx.MessageReach(ctx, "service"); err != nil || n != 2 {
			t.Errorf("an administrator counts %d (%v)", n, err)
		}
		return nil
	}); err != nil {
		t.Error(err)
	}
	for _, sql := range []string{`select * from message_recipients`, `select * from message_codes`, `select 1 / count(*) from message_audience('service')`, `update messages set state = 'sending'`,
		`insert into news_consents (id, account_id, wording) select gen_random_uuid(), app_account(), 'x'`} {
		if rawAs(w, "account", ada.AccountID(), sql) == nil {
			t.Errorf("allowed: %s", sql)
		}
	}
}

// The record of a consent stays until the end of the third calendar year after the year in which it ended.
func TestEndedConsentsAreDeleted(t *testing.T) {
	w := newWorld(t)
	for _, c := range []struct {
		ended, today string
		over         int
	}{
		{"2026-01-01 00:00Z", "2029-12-31 23:59:59Z", 0},
		{"2026-01-01 00:00Z", "2030-01-01 00:00Z", 1},
		{"2026-12-31 23:59:59Z", "2029-12-31 23:59:59Z", 0},
		{"2026-12-31 23:59:59Z", "2030-01-01 00:00Z", 1},
		{"2027-01-01 00:00Z", "2030-12-31 23:59:59Z", 0},
	} {
		if got := w.count(`select consent_over('` + c.ended + `', '` + c.today + `')::int`); got != c.over {
			t.Errorf("ended %s, on %s: %d", c.ended, c.today, got)
		}
	}

	ada, grace := w.account("ada@example.org"), w.account("grace@example.org")
	set := func(who store.Actor, wanted bool) {
		w.must(who, func(ctx context.Context, tx *store.Tx) error { return tx.SetNews(ctx, wanted, "News") })
	}
	set(ada, true)
	set(ada, false)
	w.owner(`update news_consents set agreed_at = '2020-05-01', withdrawn_at = '2021-12-31 12:00Z'`)
	set(ada, true)
	w.owner(`update news_consents set agreed_at = '2020-05-01' where withdrawn_at is null`) // old, but in force
	set(grace, true)
	set(grace, false)
	erase := func() { w.must(store.System, func(ctx context.Context, tx *store.Tx) error { return tx.Sweep(ctx) }) }
	erase()
	if all, open := w.count(`select count(*) from news_consents`), w.count(`select count(*) from news_consents where withdrawn_at is null`); all != 2 || open != 1 {
		t.Errorf("%d are left, %d in force", all, open)
	}
	w.owner(`update accounts set closed_at = now() - interval '31 days' where email = 'grace@example.org'`)
	erase()
	if n := w.count(`select count(*) from news_consents`); n != 1 {
		t.Errorf("%d after the account is gone", n)
	}
}

// Threat: a stolen session writes to everybody, or somebody changes the text after it was looked at.
func TestTheCodeIsForOneMessageAsItWas(t *testing.T) {
	w := newWorld(t)
	boss, second := w.admin("boss@example.org"), w.admin("second@example.org")
	id, other := w.draft(boss, outage), w.draft(boss, outage)
	want := func(what, got, want string) {
		t.Helper()
		if got != want || got != store.MessageStarted && w.count(`select count(*) from message_recipients`) != 0 {
			t.Errorf("%s: %q instead of %q", what, got, want)
		}
	}
	want("without a code", w.begin(boss, id, "code"), store.CodeWrong)
	w.ask(boss, id, 2, "code")
	want("for another message", w.begin(boss, other, "code"), store.CodeWrong)
	want("by somebody else", w.begin(second, id, "code"), store.CodeWrong)
	for range 5 {
		want("a wrong one", w.begin(boss, id, "wrong"), store.CodeWrong)
	}
	want("after five wrong ones", w.begin(boss, id, "code"), store.CodeWrong)

	w.ask(boss, id, 2, "code")
	w.owner(`update message_codes set expires_at = now() - interval '1 second'`)
	want("too late", w.begin(boss, id, "code"), store.CodeWrong)

	for what, change := range map[string]func(m *store.Message){
		"another text":    func(m *store.Message) { m.German.Text = "Anders" },
		"another subject": func(m *store.Message) { m.English.Subject = "Other" },
		"another kind":    func(m *store.Message) { m.Kind = store.MessageNews },
	} {
		w.ask(boss, id, 2, "code")
		m := outage
		m.ID = id
		change(&m)
		w.must(second, func(ctx context.Context, tx *store.Tx) error { return tx.ChangeMessage(ctx, m) })
		want(what, w.begin(boss, id, "code"), store.OtherContent)
		want(what+", once more", w.begin(boss, id, "code"), store.CodeWrong)
		m = outage
		m.ID = id
		w.must(second, func(ctx context.Context, tx *store.Tx) error { return tx.ChangeMessage(ctx, m) })
	}

	w.ask(boss, id, 2, "code")
	w.account("ada@example.org")
	want("one more person", w.begin(boss, id, "code"), store.OtherPeople)
	w.ask(boss, id, 3, "code")
	want("as it was", w.begin(boss, id, "code"), store.MessageStarted)
}
