package web

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"regexp"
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

// written finds an address as the whole value of a field that says who did something or who is to do it. Members who have left are
// found by this alone.
var written = regexp.MustCompile(`("(?:by|changed_by|who|author)":\s*)"([^"\s]+@[^"\s]+)"`)

// address is an account as an answer names it.
type address struct{ email, name string }

// withoutAddresses replaces the addresses of accounts in an answer about a building; an empty id is none.
func (m *client) withoutAddresses(ctx context.Context, building string, answer *mcp.CallToolResult) error {
	data, structured := answer.StructuredContent.(json.RawMessage)
	holds := structured && bytes.ContainsRune(data, '@')
	for _, content := range answer.Content {
		if text, ok := content.(*mcp.TextContent); ok {
			holds = holds || strings.ContainsRune(text.Text, '@')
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
	for _, content := range answer.Content {
		if text, ok := content.(*mcp.TextContent); ok {
			text.Text = anonymous(text.Text, known)
		}
	}
	if structured {
		answer.StructuredContent = json.RawMessage(anonymous(string(data), known))
	}
	return nil
}

// anonymous replaces known addresses wherever they are in a text, which may be JSON, and all others where a field says who.
func anonymous(text string, known []address) string {
	for _, a := range known {
		name := quoted(a.name)
		for _, email := range []string{quoted(a.email), a.email} { // JSON writes & and a few others in its own way
			text = replaced(text, email, name)
		}
	}
	return written.ReplaceAllString(text, `${1}"`+somebodyElse+`"`)
}

// quoted is a text as it stands in JSON, without the quotes.
func quoted(text string) string {
	data, err := json.Marshal(text)
	if err != nil {
		return text // never for a string
	}
	return string(data[1 : len(data)-1])
}

// replaced puts name in place of an address in any case of letters, but not in place of a part of a longer address.
func replaced(text, email, name string) string {
	if email == "" {
		return text
	}
	var out strings.Builder
	from := 0
	for _, at := range regexp.MustCompile(`(?i)`+regexp.QuoteMeta(email)).FindAllStringIndex(text, -1) {
		before, size := utf8.DecodeLastRuneInString(text[:at[0]])
		escaped := strings.HasSuffix(text[:at[0]-size], `\`) // the n of a line break in JSON
		rest := text[at[1]:]
		after, _ := utf8.DecodeRuneInString(rest)
		further, _ := utf8.DecodeRuneInString(strings.TrimPrefix(rest, "."))
		if !escaped && (alphanumeric(before) || before != utf8.RuneError && strings.ContainsRune("._%+-", before)) || after == '-' || alphanumeric(further) {
			continue
		}
		out.WriteString(text[from:at[0]] + name)
		from = at[1]
	}
	return out.String() + text[from:]
}

func alphanumeric(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// who takes back the word that an answer had for the person of this connection.
func (m *client) who(name string) (string, error) {
	switch name {
	case thisPerson:
		return m.c.person.Label(), nil
	case anotherMember, somebodyElse:
		return "", failed("E_WHO", "%q stands for an account without a name and is nobody in particular; give the name the person uses, or leave who out", name)
	}
	return name, nil
}
