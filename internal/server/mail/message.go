package mail

import (
	"encoding/base64"
	"regexp"
	"strings"

	"github.com/layer87-labs/nosquare/internal/server/config"
	"github.com/layer87-labs/nosquare/internal/server/i18n"
)

// Only links with https become links, and they show where they lead.
var web = regexp.MustCompile(`https://[^\s<>"]+`)

// WriteMessage makes the mail of a message that an administrator has written: paragraphs, lines and links, nothing
// else. unsubscribe is the link that ends news; without one it is a service message, which says that it cannot be
// switched off.
func WriteMessage(c *config.Config, language, subject, text, unsubscribe string) Letter {
	language = i18n.Known(language)
	name := clean(c.InstanceName, maxName)
	v := view{Language: language, Instance: name, Host: c.BaseURL.Host, Home: c.BaseURL.String(), Heading: subject}
	body := subject + "\n"
	for paragraph := range strings.SplitSeq(strings.ReplaceAll(text, "\r\n", "\n"), "\n\n") {
		paragraph = strings.TrimSpace(paragraph)
		if paragraph == "" {
			continue
		}
		body += "\n" + paragraph + "\n"
		v.Blocks = append(v.Blocks, block{Text: paragraph, Parts: partsOf(paragraph)})
	}
	if len(v.Blocks) > 0 {
		v.Preview = oneLine(v.Blocks[0].Text)
	}
	note := i18n.T(language, "mail.service.note", "instance", name)
	if unsubscribe != "" {
		note = i18n.T(language, "mail.news.note", "instance", name)
		v.Unsubscribe, v.UnsubscribeURL = i18n.T(language, "mail.news.stop"), unsubscribe
	}
	v.Notes = []string{note}
	body += "\n" + note + "\n"
	if unsubscribe != "" {
		body += v.Unsubscribe + ": " + unsubscribe + "\n"
	}
	return v.letter(c, subject, body)
}

func partsOf(paragraph string) (parts []part) {
	for i, line := range strings.Split(paragraph, "\n") {
		if i > 0 {
			parts = append(parts, part{Break: true})
		}
		rest := line
		for {
			at := web.FindStringIndex(rest)
			if at == nil {
				break
			}
			link := strings.TrimRight(rest[at[0]:at[1]], ".,;:!?)'’”“")
			parts = append(parts, part{Text: rest[:at[0]]}, part{Link: link})
			rest = rest[at[0]+len(link):]
		}
		parts = append(parts, part{Text: rest})
	}
	return parts
}

// Shown is the HTML of a mail for a browser, which has no attachments: the logo is in the page itself.
func Shown(html string) string {
	return strings.ReplaceAll(html, "cid:"+LogoID, "data:image/png;base64,"+base64.StdEncoding.EncodeToString(logo))
}
