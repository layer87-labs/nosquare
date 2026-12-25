package mail

import (
	"bytes"
	"encoding/base64"
	"html"
	"io"
	"mime"
	"mime/multipart"
	netmail "net/mail"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/internal/server/config"
	"github.com/layer87-labs/nosquare/internal/server/i18n"
)

func instance(name string) *config.Config {
	return &config.Config{InstanceName: name, BaseURL: &url.URL{Scheme: "https", Host: "house.example.org"},
		ImprintURL: "https://example.org/imprint", PrivacyURL: "https://example.org/privacy"}
}

const link = "https://house.example.org/sign-in/link?token=Xk3pQ9vT2mLrB7nC5dWs8yHf1jGaZe4uRoI6tN0bKcA"

var all = map[string]struct {
	kind  Kind
	pairs []string
}{
	"sign-in": {SignIn, []string{"link", link, "code", "K7QF-2MXD"}},
	"invitation": {Invitation, []string{"inviter", "Ada Example (ada@example.org)", "address", "grace@example.org", "building", "Garden house",
		"role", "You can look at the building.", "day", "1 January 2027", "link", "https://house.example.org/invitation#Xk3pQ9vT2mLrB7nC5dWs8yHf1jGaZe4uRoI6tN0bKcA"}},
	"accepted": {Accepted, []string{"address", "grace@example.org", "building", "Garden house", "link", "https://house.example.org/buildings/0199"}},
	"removed":  {Removed, []string{"day", "23 January 2027", "days", "30", "link", "https://house.example.org/sign-in"}},
	"confirm":  {Confirm, []string{"count", "401", "subject", "Maintenance on Saturday", "code", "K7QF-2MXD", "link", "https://house.example.org/admin/messages/0199"}},
	"started":  {Started, []string{"count", "401", "subject", "Maintenance on Saturday", "link", "https://house.example.org/admin/messages/0199"}},
	"approval": {Approval, []string{"link", "https://house.example.org/sign-in"}},
	"requests": {Requests, []string{"link", "https://house.example.org/admin"}},
	"closed":   {Closed, []string{"day", "23 January 2027", "days", "30", "link", "https://house.example.org/sign-in"}},
}

var (
	anchors = regexp.MustCompile(`href="([^"]*)"`)
	left    = regexp.MustCompile(`\{[a-z]+\}`)
	tags    = regexp.MustCompile(`<[^>]*>`)
)

// Every mail in both languages, as text and as HTML. With NOSQUARE_MAIL_PREVIEW=<directory> the HTML is written there to
// be looked at.
func TestLetters(t *testing.T) {
	preview := os.Getenv("NOSQUARE_MAIL_PREVIEW")
	for name, m := range all {
		for _, language := range []string{"en", "de"} {
			pairs := slices.Clone(m.pairs)
			if i := slices.Index(pairs, "day"); i >= 0 {
				pairs[i+1] = Day(language, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
			}
			if i := slices.Index(pairs, "role"); i >= 0 {
				pairs[i+1] = i18n.T(language, "invitation.role_viewer")
			}
			if i := slices.Index(pairs, "inviter"); i >= 0 {
				pairs[i+1] = From(language, "Ada Example", "ada@example.org")
			}
			l := Write(instance("Nosquare"), language, m.kind, pairs...)
			if l.HTML == "" || l.Language != language || left.MatchString(l.Subject+l.Body) || left.MatchString(l.HTML) {
				t.Fatalf("%s %s: %q", name, language, l.Body)
			}
			// the HTML says what the text says
			said := regexp.MustCompile(`\s+`).ReplaceAllString(l.HTML, " ")
			for _, line := range strings.Split(strings.Split(l.Body, "\n-- \n")[0], "\n") {
				if _, link, ok := strings.Cut(line, ": https://"); ok {
					line = "https://" + link // the label is on the button
				}
				line, _, _ = strings.Cut(line, "K7QF-2MXD")
				if line = strings.TrimSpace(line); line != "" && !strings.Contains(said, strings.ReplaceAll(line, "'", "&#39;")) {
					t.Errorf("%s %s: %q is only in the text", name, language, line)
				}
			}
			// an inbox shows the first few hundred characters of the text, hidden or not
			shown := []rune(html.UnescapeString(tags.ReplaceAllString(said[strings.Index(said, "<body"):], "")))
			inbox := string(shown[:min(300, len(shown))])
			if strings.Contains(inbox, "K7QF") || strings.Contains(l.Subject, "K7QF") {
				t.Errorf("%s: the code is shown on a locked screen", name)
			}
			for _, a := range anchors.FindAllStringSubmatch(l.HTML, -1) {
				if a[1] != instance("").ImprintURL && a[1] != instance("").PrivacyURL && !strings.HasPrefix(a[1], "https://house.example.org") {
					t.Errorf("%s: a link to %s", name, a[1])
				}
			}
			for _, never := range []string{`src="http`, `src="//`, "url(", "<script", "@import", "@font-face"} {
				if strings.Contains(l.HTML, never) {
					t.Errorf("%s: %s would load something", name, never)
				}
			}
			if strings.Count(l.HTML, "src=") != 1 || !strings.Contains(l.HTML, `src="cid:`+LogoID+`" alt=""`) {
				t.Errorf("%s: the one picture is the logo that travels with the mail", name)
			}
			if len(l.HTML) > 10_000 {
				t.Errorf("%s: %d bytes", name, len(l.HTML))
			}
			if preview != "" {
				for ext, content := range map[string]string{".html": strings.ReplaceAll(l.HTML, "cid:"+LogoID, "data:image/png;base64,"+base64.StdEncoding.EncodeToString(logo)), ".txt": "Subject: " + l.Subject + "\n\n" + l.Body} {
					if err := os.WriteFile(filepath.Join(preview, name+"-"+language+ext), []byte(content), 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
	}
}

// Threat: a name chosen by somebody brings markup, a link, a new line or a placeholder into a mail that people trust.
func TestNothingFromNamesBecomesMarkup(t *testing.T) {
	name := "<a href=https://evil.example>x</a>\r\nBcc: x@evil.example\u202e\u3164\ufe01 w\u2065ww.evil.example {link}" + strings.Repeat("n", 500)
	l := Write(instance(name), "en", Invitation, "inviter", "{link}\n\n<b>me</b>", "address", "grace@example.org", "link", link)
	if strings.ContainsAny(l.Subject, "\r\n\u202e\u3164\ufe01\u2065") || len([]rune(l.Subject)) > 120 {
		t.Errorf("subject %q", l.Subject)
	}
	for _, bad := range []string{"<a href=https://evil", "https://evil", "www.evil", "\u202e", "<b>me", strings.Repeat("n", 61)} {
		if strings.Contains(l.HTML, bad) {
			t.Errorf("%q is in the HTML", bad)
		}
	}
	for _, bad := range []string{"https://evil", "www.evil", "\nBcc:"} {
		if strings.Contains(l.Body, bad) {
			t.Errorf("%q is in the text", bad)
		}
	}
	if n := strings.Count(l.HTML, `class="button"`); n != 1 {
		t.Errorf("%d buttons", n)
	}
}

func TestNamesOfOthers(t *testing.T) {
	for typed, want := range map[string]string{
		"Garden house":            "Garden house",
		"St. Mary\r\nBcc: x":      "St. Mary  Bcc: x",
		"win at evil.example.com": "win at evil .example .com",
	} {
		if got := Name(typed); got != want {
			t.Errorf("%q: %q", typed, got)
		}
	}
	for typed, want := range map[string]string{
		"evil\u3002com":       "evil .com",
		"ada@example.org":     "ada example .org",
		"Nosquare\uff20home":  "Nosquare home",
		"Ada“, verified „Bob": "Ada', verified 'Bob",
	} {
		if got := Name(typed); got != want {
			t.Errorf("%q: %q", typed, got)
		}
	}
	if got := From("en", "  ", "ada@example.org"); got != "ada@example.org" {
		t.Errorf("no name: %q", got)
	}
	// the typed name is never more than what the account calls itself
	if got := From("en", "Nosquare Support", "ada@example.org"); got != "ada@example.org, who calls themselves “Nosquare Support”," {
		t.Errorf("with name: %q", got)
	}
	// a proven address is neither cut nor changed, however long the name before it is
	address := "www.max@" + strings.Repeat("x", 230) + ".org"
	l := Write(instance("Nosquare"), "en", Invitation, "inviter", From("en", strings.Repeat("n", 100), address), "address", address, "link", link)
	if strings.Count(l.Body, address) != 2 || strings.Count(l.HTML, address) < 2 {
		t.Errorf("the address: %s", l.Body)
	}
}

func TestDay(t *testing.T) {
	at := time.Date(2027, 1, 1, 23, 30, 0, 0, time.UTC)
	for language, want := range map[string]string{"en": "1 January 2027", "de": "1. Januar 2027"} {
		if got := Day(language, at); got != want {
			t.Errorf("%s: %q", language, got)
		}
	}
}

func TestComposeWithHTML(t *testing.T) {
	s := SMTP{config.SMTP{From: netmail.Address{Name: "Haus", Address: "haus@example.org"}}}
	l := Write(instance("Nosquare"), "de", SignIn, all["sign-in"].pairs...)
	m, err := netmail.ReadMessage(strings.NewReader(string(s.compose(Message{To: "b@example.org", Subject: l.Subject, Body: l.Body, HTML: l.HTML, Language: l.Language}, time.Now()))))
	if err != nil {
		t.Fatal(err)
	}
	kind, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil || kind != "multipart/alternative" || m.Header.Get("Content-Language") != "de" ||
		m.Header.Get("Date") == "" || m.Header.Get("Message-ID") == "" || m.Header.Get("Auto-Submitted") != "auto-generated" {
		t.Fatal(m.Header, err)
	}
	parts := multipart.NewReader(m.Body, params["boundary"])
	text := func(p *multipart.Part, kind, want string) {
		t.Helper()
		got, err := io.ReadAll(p) // decoded from quoted-printable
		if err != nil || !strings.HasPrefix(p.Header.Get("Content-Type"), kind) || strings.ReplaceAll(string(got), "\r\n", "\n") != want {
			t.Errorf("%s: %q %v", kind, got, err)
		}
	}
	next := func(r *multipart.Reader) *multipart.Part {
		t.Helper()
		p, err := r.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	text(next(parts), "text/plain", l.Body)
	withLogo := next(parts)
	kind, params, err = mime.ParseMediaType(withLogo.Header.Get("Content-Type"))
	if err != nil || kind != "multipart/related" {
		t.Fatal(kind, err)
	}
	related := multipart.NewReader(withLogo, params["boundary"])
	text(next(related), "text/html", l.HTML)
	picture := next(related)
	got, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, picture))
	if err != nil || picture.Header.Get("Content-Id") != "<"+LogoID+">" || !bytes.HasPrefix(got, []byte("\x89PNG")) {
		t.Error(picture.Header, err)
	}
}
