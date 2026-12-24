package mail

import (
	"bufio"
	"net"
	netmail "net/mail"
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
