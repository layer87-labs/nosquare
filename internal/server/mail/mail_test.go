package mail

import (
	"bufio"
	"net"
	netmail "net/mail"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/internal/server/config"
)

func relayWithoutTLS(t *testing.T) (config.SMTP, *strings.Builder) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	said := &strings.Builder{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_, _ = conn.Write([]byte("220 test\r\n"))
		for lines := bufio.NewScanner(conn); lines.Scan(); {
			said.WriteString(lines.Text() + "\n")
			_, _ = conn.Write([]byte("250 ok\r\n"))
		}
	}()
	t.Cleanup(func() { _ = listener.Close(); <-done })
	return config.SMTP{Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port, From: netmail.Address{Address: "a@example.org"}}, said
}

func TestNoMailWithoutTLSWhenItIsRequired(t *testing.T) {
	c, said := relayWithoutTLS(t)
	c.TLS = "starttls"
	if err := (SMTP{c}).Send(t.Context(), Message{To: "b@example.org", Subject: "s", Body: "secret"}); err == nil {
		t.Error("sent without TLS")
	}
	if strings.Contains(said.String(), "b@example.org") {
		t.Errorf("the relay learned the address: %s", said)
	}
}

func TestHeaderInjection(t *testing.T) {
	for _, m := range []Message{{To: "a@example.org\r\nBcc: b@example.org"}, {To: "a@example.org", Subject: "x\nBcc: b@example.org"}} {
		if err := (SMTP{config.SMTP{Host: "127.0.0.1", Port: 1}}).Send(t.Context(), m); err == nil || !strings.Contains(err.Error(), "line break") {
			t.Errorf("%q: %v", m, err)
		}
	}
}

func TestCompose(t *testing.T) {
	s := SMTP{config.SMTP{From: netmail.Address{Name: "Haus", Address: "haus@example.org"}}}
	text := string(s.compose(Message{To: "b@example.org", Subject: "Schlüssel", Body: "Grüße\n"}, time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)))
	for _, want := range []string{"Subject: =?utf-8?q?Schl=C3=BCssel?=\r\n", "Date: Fri, 02 Jan 2026 03:04:05 +0000\r\n",
		"Auto-Submitted: auto-generated\r\n", "\r\n\r\nGr=C3=BC=C3=9Fe\r\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is missing in\n%s", want, text)
		}
	}
}

func TestMessagesSayWhyTheyCome(t *testing.T) {
	base, _ := url.Parse("https://house.example.org") // is one
	c := &config.Config{BaseURL: base, InstanceName: "Test", MailAddress: "Test Ltd, 1 Main Street"}
	text := "First <b>line</b>\r\nsecond, see https://example.org/a?b=1&c=2.\r\n\r\n\r\njavascript:alert(1) http://example.org"
	service, news := WriteMessage(c, "en", "Hello", text, ""), WriteMessage(c, "de", "Hallo", text, "https://house.example.org/unsubscribe/x")
	for _, want := range []string{"First &lt;b&gt;line&lt;/b&gt;<br>second", `href="https://example.org/a?b=1&amp;c=2"`, "</a>.", "Test Ltd, 1 Main Street", "cannot be switched off"} {
		if !strings.Contains(service.HTML, want) {
			t.Errorf("no %q in %s", want, service.HTML)
		}
	}
	for _, not := range []string{`href="javascript`, `href="http:`, "unsubscribe"} {
		if strings.Contains(service.HTML, not) {
			t.Errorf("%q in a service message", not)
		}
	}
	if !strings.Contains(service.Body, "Test Ltd, 1 Main Street") || !strings.Contains(service.Body, "cannot be switched off") {
		t.Errorf("text: %s", service.Body)
	}
	if !strings.Contains(news.Body, "Keine Neuigkeiten mehr: https://house.example.org/unsubscribe/x") || !strings.Contains(news.HTML, `href="https://house.example.org/unsubscribe/x"`) {
		t.Errorf("news without a way out: %s", news.Body)
	}
	if ordinary := Write(c, "en", Closed); !strings.Contains(ordinary.Body, "Test Ltd, 1 Main Street") {
		t.Errorf("the postal address is missing: %s", ordinary.Body)
	}
}

func TestHeadersOfNews(t *testing.T) {
	relay := SMTP{Config: config.SMTP{From: netmail.Address{Address: "a@example.org"}, ReplyTo: &netmail.Address{Address: "answers@example.org"}}}
	head := func(m Message) string {
		found, _, _ := strings.Cut(string(relay.compose(m, time.Now())), "\r\n\r\n")
		return found
	}
	news := head(Message{To: "b@example.org", Subject: "s", Body: "b", Unsubscribe: "https://example.org/unsubscribe/x"})
	for _, want := range []string{"List-Unsubscribe: <https://example.org/unsubscribe/x>", "List-Unsubscribe-Post: List-Unsubscribe=One-Click", "Reply-To: <answers@example.org>"} {
		if !strings.Contains(news, want) {
			t.Errorf("no %q in\n%s", want, news)
		}
	}
	if other := head(Message{To: "b@example.org", Subject: "s", Body: "b"}); strings.Contains(other, "Unsubscribe") {
		t.Errorf("a way out of a mail that has none:\n%s", other)
	}
}

// answers is a relay that says the same for every recipient, or hangs up when that is empty.
func answers(t *testing.T, line string) config.SMTP {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_, _ = conn.Write([]byte("220 test\r\n"))
		for lines := bufio.NewScanner(conn); lines.Scan(); {
			answer := "250 ok"
			if strings.HasPrefix(lines.Text(), "RCPT") {
				if answer = line; answer == "" {
					return
				}
			}
			_, _ = conn.Write([]byte(answer + "\r\n"))
		}
	}()
	return config.SMTP{Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port, TLS: "none", From: netmail.Address{Address: "a@example.org"}}
}

func TestWhoseFaultADelayIs(t *testing.T) {
	for line, deferred := range map[string]bool{"450 4.1.2 domain not found": true, "": true, "421 4.3.2 closing": false, "550 5.1.1 no such user": false} {
		err := SMTP{Config: answers(t, line)}.Send(t.Context(), Message{To: "b@example.org", Subject: "s", Body: "b"})
		if err == nil || Deferred(err) != deferred {
			t.Errorf("%q: %v, of the address: %v", line, err, Deferred(err))
		}
	}
	gone, _ := net.Listen("tcp", "127.0.0.1:0")
	port := gone.Addr().(*net.TCPAddr).Port
	_ = gone.Close()
	if err := (SMTP{Config: config.SMTP{Host: "127.0.0.1", Port: port, TLS: "none"}}).Send(t.Context(), Message{To: "b@example.org"}); err == nil || Deferred(err) {
		t.Errorf("no relay: %v", err)
	}
}
