package mail

import (
	_ "embed"
	"html/template"
	"regexp"
	"strings"
	"unicode"

	"github.com/layer87-labs/nosquare/internal/server/config"
	"github.com/layer87-labs/nosquare/internal/server/i18n"
)

// Kind names the catalogue texts of one sort of mail.
type Kind struct{ subject, body, button string }

// The mails there are: one list, one layout (letter.html) and for each kind its texts in the translation files. The
// text decides the order: a line "{link}" is where the button goes, "{code}" where the code is shown.
var (
	SignIn     = Kind{"mail.sign_in.subject", "mail.sign_in.body", "mail.sign_in.button"}
	Invitation = Kind{"mail.invitation.subject", "mail.invitation.body", "mail.invitation.button"}
	Approval   = Kind{"mail.approval.subject", "mail.approval.body", "mail.approval.button"}
	Requests   = Kind{"mail.requests.subject", "mail.requests.body", "mail.requests.button"}
	Closed     = Kind{"mail.closed.subject", "mail.closed.body", "mail.closed.button"}
	Accepted   = Kind{"mail.accepted.subject", "mail.accepted.body", "mail.accepted.button"}
	Removed    = Kind{"mail.removed.subject", "mail.removed.body", "mail.removed.button"}
)

// Letter is what a mail says, as plain text and as HTML.
type Letter struct{ Subject, Body, HTML, Language string }

// Values that can be long or were typed by somebody are cut; an address can be 254 characters.
const (
	maxName  = 60
	maxValue = 254
)

//go:embed letter.html
var letterHTML string

// The conditional comments give Outlook the fixed width it needs; html/template drops comments that are written into
// the template.
var page = template.Must(template.New("letter").Funcs(template.FuncMap{
	"outlookOpen": func() template.HTML {
		return `<!--[if mso]><table role="presentation" width="520" align="center" cellpadding="0" cellspacing="0" border="0"><tr><td><![endif]-->`
	},
	"outlookClose": func() template.HTML { return `<!--[if mso]></td></tr></table><![endif]-->` },
}).Parse(letterHTML))

type block struct {
	Text, Code string
	Button     bool
}

type view struct {
	Language, Subject, Preview, Instance, Host, Home string
	Button, Link, CopyLink                           string
	Imprint, ImprintURL, Privacy, PrivacyURL         string
	Blocks                                           []block
}

// Write makes a mail. The pairs fill the placeholders of the texts, as in i18n.T; "instance" and "host" are filled in
// here. Both parts come from the same text of the catalogue, so they cannot drift apart, and only that text decides
// where the button and the code are: a value never does.
func Write(c *config.Config, language string, kind Kind, pairs ...string) Letter {
	language = i18n.Known(language)
	name := clean(c.InstanceName, maxName)
	all := []string{"{instance}", name, "{host}", c.BaseURL.Host}
	v := view{Language: language, Instance: name, Host: c.BaseURL.Host, Home: c.BaseURL.String(),
		Button: i18n.T(language, kind.button), CopyLink: i18n.T(language, "mail.copy_link")}
	code := ""
	for i := 0; i+1 < len(pairs); i += 2 {
		value := pairs[i+1]
		switch pairs[i] {
		case "link":
			v.Link = value
		case "code":
			code = value
		case "address", "inviter": // proven addresses; the name in "inviter" has been through From
			value = oneLine(value)
		default:
			value = clean(value, maxValue)
		}
		all = append(all, "{"+pairs[i]+"}", value)
	}
	fill := strings.NewReplacer(all...).Replace
	body, _ := i18n.Lookup(language, kind.body)
	var lines []string
	paragraph := func() {
		if len(lines) > 0 {
			v.Blocks = append(v.Blocks, block{Text: fill(strings.Join(lines, " "))})
			lines = nil
		}
	}
	for line := range strings.SplitSeq(body, "\n") {
		before, after, isCode := strings.Cut(line, "{code}")
		switch {
		case line == "":
			paragraph()
		case line == "{link}":
			paragraph()
			v.Blocks = append(v.Blocks, block{Button: true})
		case isCode:
			lines = append(lines, strings.TrimSpace(before))
			paragraph()
			v.Blocks = append(v.Blocks, block{Code: code})
			if after = strings.TrimSpace(after); after != "" {
				lines = append(lines, after)
			}
		default:
			lines = append(lines, line)
		}
	}
	paragraph()
	if len(v.Blocks) > 1 {
		v.Preview = v.Blocks[1].Text // the first is the greeting
	}

	l := Letter{Language: language, Subject: fill(i18n.T(language, kind.subject)), Body: fill(body)}
	v.Subject = l.Subject
	footer := ""
	if c.ImprintURL != "" {
		v.Imprint, v.ImprintURL = i18n.T(language, "mail.imprint"), c.ImprintURL
		footer += v.Imprint + ": " + v.ImprintURL + "\n"
	}
	if c.PrivacyURL != "" {
		v.Privacy, v.PrivacyURL = i18n.T(language, "mail.privacy"), c.PrivacyURL
		footer += v.Privacy + ": " + v.PrivacyURL + "\n"
	}
	if footer != "" {
		l.Body += "\n-- \n" + footer
	}
	var out strings.Builder
	if err := page.Execute(&out, v); err == nil { // without it the mail is still complete as text
		l.HTML = out.String()
	}
	return l
}

// mail programs make a link of "name.tld" wherever it stands
var domain = regexp.MustCompile(`([\p{L}\p{N}])\.(\p{L}{2,})`)

// The full stops of other scripts end a domain too, an "@" makes a typed name look like a proven address, and a quote
// mark would end the quotation that a name stands in.
var lookalikes = strings.NewReplacer("\u3002", ".", "\uff0e", ".", "\uff61", ".", "@", " ", "\uff20", " ",
	"\u201c", "'", "\u201d", "'", "\u201e", "'", `"`, "'", "«", "'", "»", "'")

// Name prepares a name that somebody typed, of a person or a building, for a mail to somebody else: short, on one line
// and nothing in it that a mail program turns into a link.
func Name(typed string) string {
	name := clean(lookalikes.Replace(typed), maxName)
	for domain.MatchString(name) { // a match takes the letters that the next one starts with
		name = domain.ReplaceAllString(name, "$1 .$2")
	}
	return name
}

// From says who an account is, to somebody who has to decide whether to trust it: the address that was proven, and the
// name only as what the account calls itself.
func From(language, name, address string) string {
	if name = Name(name); strings.TrimSpace(name) == "" {
		return address
	}
	return i18n.T(language, "mail.invitation.from", "address", address, "name", name)
}

// oneLine takes line breaks and invisible or direction changing characters out.
func oneLine(value string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r) || r == '\u2028' || r == '\u2029':
			return ' '
		case unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, value)
}

// clean makes a value safe for one line of a mail: nothing a mail program turns into a web link, and not longer than
// limit. Not for addresses, which have to stay as they are.
func clean(value string, limit int) string {
	value = strings.NewReplacer("://", ": //", "www.", "www ").Replace(oneLine(value))
	if r := []rune(value); len(r) > limit {
		value = string(r[:limit-1]) + "…"
	}
	return value
}
