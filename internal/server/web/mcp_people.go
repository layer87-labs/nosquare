package web

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/layer87-labs/nosquare/internal/server/store"
)

// An account without a name is called by its e-mail address on the pages and in the rows it writes. The address of a member
// is nothing for a model, so every answer to an AI client passes withoutAddresses last. The stored files stay as they are.

// What stands for the address of an account that has no name.
const (
	thisPerson    = "the person of this connection"
	anotherMember = "another member"
	somebodyElse  = "somebody else" // the address of nobody who is a member now
)

// saysWho are the fields that say who did something or who is to do it. An address in them is replaced also when it belongs
// to nobody who is a member now; members who have left are found by this alone.
var saysWho = []string{"by", "changed_by", "who", "author"}

var anyAddress = regexp.MustCompile(`(?i)[^\s"<>(),;:]+(?:@|%40)[^\s"<>(),;:]+`)

// address is an account as an answer names it.
type address struct{ email, name string }

// withoutAddresses replaces the addresses of accounts in an answer about a building; an empty id is none.
func (m *client) withoutAddresses(ctx context.Context, building string, answer *mcp.CallToolResult) error {
	data, structured := answer.StructuredContent.(json.RawMessage)
	holds := structured && mayHold(string(data))
	for _, content := range answer.Content {
		if text, ok := content.(*mcp.TextContent); ok {
			holds = holds || mayHold(text.Text)
		}
	}
	if !holds {
		return nil
	}
	own := cmp.Or(m.c.person.Name, thisPerson)
	if strings.ContainsRune(own, '@') {
		own = thisPerson
	}
	known := []address{{m.c.person.Email, own}}
	if store.IsID(building) {
		// The grant of an AI client sees no other accounts, and that stays so. The members are read here as the person, to know
		// what to leave out; nothing about them gets into the answer, not even a name.
		err := m.s.Store.As(ctx, store.Account(m.c.person.ID), func(tx *store.Tx) error {
			members, err := tx.Members(ctx, building)
			for _, x := range members {
				if x.Email != m.c.person.Email {
					known = append(known, address{x.Email, anotherMember})
				}
			}
			return err
		})
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
	}
	hide := anonymous(known)
	for _, content := range answer.Content {
		if text, ok := content.(*mcp.TextContent); ok {
			text.Text = hide.text(text.Text)
		}
	}
	if structured {
		answer.StructuredContent = json.RawMessage(hide.json(string(data)))
	}
	return nil
}

// mayHold is a quick look whether there can be an address at all.
func mayHold(text string) bool {
	return strings.ContainsRune(text, '@') || strings.Contains(text, "%40") || strings.Contains(text, `\u0040`)
}

// hiding finds the addresses of some accounts.
type hiding struct {
	find  *regexp.Regexp // with a group for each of names
	names []string
}

func anonymous(known []address) hiding {
	known = slices.Clone(known)
	slices.SortStableFunc(known, func(a, b address) int { return cmp.Compare(len(b.email), len(a.email)) }) // a longer one can begin like a shorter one
	var h hiding
	var forms []string
	for _, a := range known {
		if a.email == "" {
			continue
		}
		var form strings.Builder
		for _, r := range a.email {
			if r < utf8.RuneSelf && !alphanumeric(r) { // as it is, or as in a link
				fmt.Fprintf(&form, "(?:%s|%%%02X)", regexp.QuoteMeta(string(r)), r)
			} else {
				form.WriteRune(r)
			}
		}
		forms, h.names = append(forms, "("+form.String()+")"), append(h.names, a.name)
	}
	if len(forms) > 0 {
		h.find = regexp.MustCompile(`(?i)` + strings.Join(forms, "|"))
	}
	return h
}

// text hides addresses in an answer, which is JSON, or words with JSON in a line of its own.
func (h hiding) text(text string) string {
	if json.Valid([]byte(text)) {
		return h.json(text)
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, "{") && json.Valid([]byte(line)) {
			lines[i] = h.json(line)
		} else {
			lines[i] = h.words(line)
		}
	}
	return strings.Join(lines, "\n")
}

// json hides addresses in the strings of valid JSON. They are read without the escapes of JSON, whose letters would look
// like a part of an address. Everything else stays byte by byte as it is.
func (h hiding) json(data string) string {
	var out strings.Builder
	key, from := "", 0
	for at := 0; at < len(data); at++ {
		if data[at] != '"' {
			continue
		}
		end := at + 1
		for ; data[end] != '"'; end++ {
			if data[end] == '\\' {
				end++
			}
		}
		end++
		raw := data[at:end]
		isKey := strings.HasPrefix(strings.TrimLeft(data[end:min(end+8, len(data))], " \t\r\n"), ":")
		if isKey {
			key = raw[1 : len(raw)-1]
		}
		if mayHold(raw) {
			var was string
			if json.Unmarshal([]byte(raw), &was) == nil {
				is := h.words(was)
				if !isKey && slices.Contains(saysWho, key) {
					is = anyAddress.ReplaceAllString(is, somebodyElse)
				}
				if is != was {
					written, err := json.Marshal(is)
					if err != nil { // never for a string
						written = []byte(`""`)
					}
					out.WriteString(data[from:at])
					out.Write(written)
					from = end
				}
			}
		}
		at = end - 1
	}
	return out.String() + data[from:]
}

// escape is the end of something that stands for one character, so its letters are no part of an address behind it.
var escape = regexp.MustCompile(`(?:\\u[0-9a-fA-F]{4}|\\x[0-9a-fA-F]{2}|\\[a-z]|%[0-9a-fA-F]{2})$`)

// words puts names in place of addresses in any case of letters. Only a letter or digit right before one makes it a part of
// a longer address, which belongs to somebody else. In every other case it is replaced: a word too much is better than an address.
func (h hiding) words(text string) string {
	if h.find == nil {
		return text
	}
	var out strings.Builder
	from := 0
	for _, at := range h.find.FindAllStringSubmatchIndex(text, -1) {
		before, _ := utf8.DecodeLastRuneInString(text[:at[0]])
		if alphanumeric(before) && !escape.MatchString(text[max(0, at[0]-6):at[0]]) {
			continue
		}
		for i, name := range h.names {
			if at[2+2*i] >= 0 {
				out.WriteString(text[from:at[0]] + name)
			}
		}
		from = at[1]
	}
	return out.String() + text[from:]
}

func alphanumeric(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// who takes back the word that an answer had for the person of this connection.
func (m *client) who(name string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case thisPerson:
		return m.c.person.Label(), nil
	case anotherMember, somebodyElse:
		return "", failed("E_WHO", "%q stands for an account without a name and is nobody in particular; give the name the person uses, or leave the field out", name)
	}
	return name, nil
}

// whoSays does the same for all fields of a call that name somebody.
func (m *client) whoSays(names ...*string) error {
	for _, name := range names {
		if name == nil {
			continue
		}
		who, err := m.who(*name)
		if err != nil {
			return err
		}
		*name = who
	}
	return nil
}
