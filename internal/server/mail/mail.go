// Package mail writes the mails of the server and hands them to a mail relay.
package mail

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"

	"github.com/layer87-labs/nosquare/internal/server/config"
)

// Message is one mail to one person.
type Message struct {
	To, Subject, Body string
	HTML              string // the same as Body, designed; empty: a plain text mail
	Language          string // of both; may be empty
	Unsubscribe       string // link that ends mails like this one with a single request (RFC 8058); empty: none
}

// Sender delivers mails.
type Sender interface {
	Send(ctx context.Context, m Message) error
}

// SMTP sends through a relay.
type SMTP struct{ Config config.SMTP }

// Send delivers a message or fails within 30 seconds.
func (s SMTP) Send(ctx context.Context, m Message) error {
	if strings.ContainsAny(m.To+m.Subject+m.Unsubscribe, "\r\n") {
		return errors.New("line break in a mail header")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	address := net.JoinHostPort(s.Config.Host, strconv.Itoa(s.Config.Port))
	secure := &tls.Config{ServerName: s.Config.Host, MinVersion: tls.VersionTLS12}
	var conn net.Conn
	var err error
	if s.Config.TLS == "tls" {
		conn, err = (&tls.Dialer{Config: secure}).DialContext(ctx, "tcp", address)
	} else {
		conn, err = (&net.Dialer{}).DialContext(ctx, "tcp", address)
	}
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}
	client, err := smtp.NewClient(conn, s.Config.Host)
	if err != nil {
		return err
	}
	if s.Config.TLS == "starttls" { // fails when the relay does not offer it; there is no way back to plain text
		if err := client.StartTLS(secure); err != nil {
			return err
		}
	}
	if s.Config.Username != "" {
		if err := client.Auth(smtp.PlainAuth("", s.Config.Username, s.Config.Password, s.Config.Host)); err != nil {
			return err
		}
	}
	if err := client.Mail(s.Config.From.Address); err != nil {
		return err
	}
	// what goes wrong from here on is about this mail, unless the relay says that it closes
	if err := client.Rcpt(m.To); err != nil {
		return ownFault{err}
	}
	w, err := client.Data()
	if err != nil {
		return ownFault{err}
	}
	if _, err := w.Write(s.compose(m, time.Now())); err != nil {
		return ownFault{err}
	}
	if err := w.Close(); err != nil {
		if reply := (*textproto.Error)(nil); !errors.As(err, &reply) { // everything is sent, and there is no answer
			return unsure{err}
		}
		return ownFault{err}
	}
	_ = client.Quit() // the relay has accepted the message already
	return nil
}

func (s SMTP) compose(m Message, now time.Time) []byte {
	var id [16]byte
	rand.Read(id[:])
	_, domain, _ := strings.Cut(s.Config.From.Address, "@")
	text := textproto.MIMEHeader{"Content-Type": {"text/plain; charset=utf-8"}, "Content-Transfer-Encoding": {"quoted-printable"}}
	var body bytes.Buffer
	contentType, encoding := text.Get("Content-Type"), "quoted-printable"
	if m.HTML == "" {
		encode(&body, m.Body)
	} else {
		parts := multipart.NewWriter(&body) // its random boundary cannot turn up in quoted-printable text
		// the last part is the preferred one
		writeText(parts, "text/plain", m.Body)
		if !strings.Contains(m.HTML, "cid:"+LogoID) {
			writeText(parts, "text/html", m.HTML)
		} else {
			var together bytes.Buffer
			related := multipart.NewWriter(&together)
			writeText(related, "text/html", m.HTML)
			w, _ := related.CreatePart(textproto.MIMEHeader{ // a buffer takes everything
				"Content-Type": {"image/png"}, "Content-Transfer-Encoding": {"base64"},
				"Content-Id": {"<" + LogoID + ">"}, "Content-Disposition": {`inline; filename="logo.png"`}})
			for encoded := base64.StdEncoding.EncodeToString(logo); encoded != ""; {
				n := min(76, len(encoded))
				_, _ = io.WriteString(w, encoded[:n]+"\r\n")
				encoded = encoded[n:]
			}
			_ = related.Close()
			w, _ = parts.CreatePart(textproto.MIMEHeader{"Content-Type": {mime.FormatMediaType("multipart/related",
				map[string]string{"boundary": related.Boundary(), "type": "text/html"})}})
			_, _ = w.Write(together.Bytes())
		}
		_ = parts.Close()
		contentType, encoding = mime.FormatMediaType("multipart/alternative", map[string]string{"boundary": parts.Boundary()}), ""
	}
	headers := [][2]string{
		{"From", s.Config.From.String()}, {"To", m.To}, {"Subject", mime.QEncoding.Encode("utf-8", m.Subject)},
		{"Date", now.Format(time.RFC1123Z)}, {"Message-ID", "<" + hex.EncodeToString(id[:]) + "@" + domain + ">"},
		{"MIME-Version", "1.0"}, {"Content-Type", contentType}, {"Auto-Submitted", "auto-generated"},
	}
	if encoding != "" {
		headers = append(headers, [2]string{"Content-Transfer-Encoding", encoding})
	}
	if s.Config.ReplyTo != nil {
		headers = append(headers, [2]string{"Reply-To", s.Config.ReplyTo.String()})
	}
	if m.Unsubscribe != "" {
		headers = append(headers, [2]string{"List-Unsubscribe", "<" + m.Unsubscribe + ">"}, [2]string{"List-Unsubscribe-Post", "List-Unsubscribe=One-Click"})
	}
	if m.Language != "" {
		headers = append(headers, [2]string{"Content-Language", m.Language})
	}
	var out bytes.Buffer
	for _, header := range headers {
		fmt.Fprintf(&out, "%s: %s\r\n", header[0], header[1])
	}
	out.WriteString("\r\n")
	out.Write(body.Bytes())
	return out.Bytes()
}

func writeText(parts *multipart.Writer, kind, text string) {
	w, _ := parts.CreatePart(textproto.MIMEHeader{ // a buffer takes everything
		"Content-Type": {kind + "; charset=utf-8"}, "Content-Transfer-Encoding": {"quoted-printable"}})
	encode(w, text)
}

func encode(w io.Writer, text string) {
	quoted := quotedprintable.NewWriter(w)
	_, _ = quoted.Write([]byte(text)) // the writers here are buffers
	_ = quoted.Close()
}

// unsure is a failure after which the relay may have the mail all the same.
type unsure struct{ error }

func (u unsure) Unwrap() error { return u.error }

// Unsure tells whether the relay may have taken the mail although sending it failed.
func Unsure(err error) bool { return errors.As(err, new(unsure)) }

// ownFault is a failure after the relay had agreed to take a mail from here.
type ownFault struct{ error }

func (o ownFault) Unwrap() error { return o.error }

// Deferred tells whether the relay may take other mails while it does not take this one: it asks to try again later, or it
// was still finding out about the address.
func Deferred(err error) bool {
	var reply *textproto.Error
	return errors.As(err, new(ownFault)) && !Permanent(err) && !(errors.As(err, &reply) && reply.Code == 421)
}

// Permanent tells whether trying again is pointless.
func Permanent(err error) bool {
	var reply *textproto.Error
	return errors.As(err, &reply) && reply.Code >= 500
}

// ReasonRelay means that the fault is with this server and its relay and not with the address.
const ReasonRelay = "relay"

// Reason sorts a permanent refusal into what whoever wrote the mail can do about it: address (there is none such), full,
// unwanted, relay or other. The text of the answer is not passed on; it can name servers and people.
func Reason(err error) string {
	var reply *textproto.Error
	if !errors.As(err, &reply) {
		return ReasonRelay
	}
	class, _, _ := strings.Cut(reply.Msg, " ") // RFC 3463, for example 5.1.1
	switch {
	case reply.Code == 530 || reply.Code == 534 || reply.Code == 535 || reply.Code == 538:
		return ReasonRelay
	case class == "5.1.7" || class == "5.1.8" || class == "5.7.8" || class == "5.7.60": // about the sender, so our fault
		return ReasonRelay
	case strings.HasPrefix(class, "5.1."):
		return "address"
	case class == "5.2.2" || reply.Code == 552 && !strings.HasPrefix(class, "5."):
		return "full"
	case strings.HasPrefix(class, "5.7.") || reply.Code == 554:
		return "unwanted"
	}
	return "other"
}

// Describe returns what may be logged about a failure. The text of a relay often repeats the address, so only its
// code is kept.
func Describe(err error) string {
	var reply *textproto.Error
	if errors.As(err, &reply) {
		return "relay answered " + strconv.Itoa(reply.Code)
	}
	var network net.Error
	if errors.As(err, &network) && network.Timeout() {
		return "relay did not answer in time"
	}
	return "relay is not reachable or refused the connection"
}
