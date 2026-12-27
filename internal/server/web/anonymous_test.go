package web

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestAnonymous(t *testing.T) {
	hide := anonymous([]address{{"r&d@example.org", "another member"}, {"ada@example.org", `Ada "A"`}, {"ada@example.org.example.com", "the longer one"}})
	for text, want := range map[string]string{
		`{"by":"r\u0026d@example.org"}`:                                 `{"by":"another member"}`,
		"{\"by\": \"r&d@example.org\"}":                                 `{"by": "another member"}`,
		`{"note":"line\nada@example.org."}`:                             `{"note":"line\nAda \"A\"."}`,
		`{"note":"Ada@Example.org, xada@example.org"}`:                  `{"note":"Ada \"A\", xada@example.org"}`,
		`{"note":"ada@example.org.example.com"}`:                        `{"note":"the longer one"}`,
		`{"changed_by":"gone@example.net"}`:                             `{"changed_by":"somebody else"}`,
		`{"by" : "Gone \u003cgone@example.net\u003e"}`:                  `{"by" : "Gone \u003csomebody else\u003e"}`,
		`{"note":"gone@example.net","off_by":3}`:                        `{"note":"gone@example.net","off_by":3}`,
		`{"z":1.50,"a":1e400,"by":"ada@example.org"}`:                   `{"z":1.50,"a":1e400,"by":"Ada \"A\""}`,
		`{"a\"b":"\\","ada@example.org":[ 1 , "\"@" ]}`:                 `{"a\"b":"\\","Ada \"A\"":[ 1 , "\"@" ]}`,
		"E_X: ada@example.org\n{\"by\":\"r\\u0026d@example.org\"}\nend": "E_X: Ada \"A\"\n{\"by\":\"another member\"}\nend",
		`E_X: "a\nada@example.org"`:                                     `E_X: "a\nAda "A""`,
	} {
		if got := hide.text(text); got != want {
			t.Errorf("%s: %s", text, got)
		}
	}
	if text := `{"by":"ada@example.org"}`; anonymous(nil).text(text) != `{"by":"somebody else"}` {
		t.Error("without known accounts")
	}
}

// What is quick has to find the same as the plain way to say it: an expression with all addresses.
func TestAnonymousFindsWhatAnExpressionFinds(t *testing.T) {
	random := rand.New(rand.NewPCG(7, 11))
	pieces := []string{"ada@example.org", "ADA@Example.org", "ada%40example%2eorg", "ada%40example%2Eorg", "ada@example.org.example.com", "r&d@example.org", "r%26d@example.org", "ka\u017fk\u212a@example.org",
		"kask@example.org", "kim@example.org", "K\u0130M@example.org", "k\u0131m@example.org", "\u0130", "%25a@example.org", "%a@example.org", "50%25%40example.org", "\u00e4@example.org", "\u00c4@example.org", "a@b", "a", "@", "%", "%40", "x", "7", ".", " ", "<", ">", "\n", "\\n", "\\u003c", "%3C", "\xff", "\u00e4", "\ufffd"}
	known := []address{{"r&d@example.org", "1"}, {"ada@example.org", "2"}, {"ada@example.org.example.com", "3"}, {"kask@example.org", "4"}, {"kim@example.org", "12"}, {"k\u0130m@example.org", "13"}, {"%a@example.org", "5"}, {"50%@example.org", "6"},
		{"\u00e4@example.org", "7"}, {"a@b", "8"}, {"A@B", "9"}, {"", "10"}, {"a@b.", "11"}}
	hide, plain := anonymous(known), expressionOf(known)
	hidden := 0
	for range 200_000 {
		text := ""
		for range 1 + random.IntN(6) {
			text += pieces[random.IntN(len(pieces))]
		}
		got, want := hide.words(text), plain(text)
		if got != want {
			t.Fatalf("%q: %q, not %q", text, got, want)
		}
		if got != text {
			hidden++
		}
	}
	if hidden < 50_000 {
		t.Errorf("only %d texts with an address", hidden)
	}
}

// expressionOf hides addresses with one regular expression that has a group for each. It takes long.
func expressionOf(known []address) func(string) string {
	known = slices.Clone(known)
	slices.SortStableFunc(known, func(a, b address) int { return cmp.Compare(len(b.email), len(a.email)) })
	var forms, names []string
	for _, a := range known {
		if a.email == "" {
			continue
		}
		var form strings.Builder
		for _, r := range a.email {
			if r < utf8.RuneSelf && !alphanumeric(r) {
				fmt.Fprintf(&form, "(?:%s|%%%02X)", regexp.QuoteMeta(string(r)), r)
			} else {
				form.WriteRune(r)
			}
		}
		forms, names = append(forms, "("+form.String()+")"), append(names, a.name)
	}
	find := regexp.MustCompile(`(?i)` + strings.Join(forms, "|"))
	return func(text string) string {
		var out strings.Builder
		from := 0
		for _, at := range find.FindAllStringSubmatchIndex(text, -1) {
			before, _ := utf8.DecodeLastRuneInString(text[:at[0]])
			if alphanumeric(before) && !escape.MatchString(text[max(0, at[0]-6):at[0]]) {
				continue
			}
			for i, name := range names {
				if at[2+2*i] >= 0 {
					out.WriteString(text[from:at[0]] + name)
				}
			}
			from = at[1]
		}
		return out.String() + text[from:]
	}
}

// A long answer about a building with many members takes no time that anybody notices, and one sixteen times as long
// does not take much more than sixteen times as long. The best of several runs counts, so that other work on the machine does not decide.
func TestAnonymousIsQuick(t *testing.T) {
	var known []address
	for n := range 20 {
		known = append(known, address{fmt.Sprintf("member%d@example.org", n), anotherMember})
	}
	quickest := func(count int) time.Duration {
		var rows []map[string]any
		for n := range count {
			rows = append(rows, map[string]any{"id": n, "by": fmt.Sprintf("member%d@example.org", n%20), "note": "seen <member3@example.org> in the kitchen behind the wall, and at the door", "value": 1234.5})
		}
		data, err := json.Marshal(rows)
		if err != nil {
			t.Fatal(err)
		}
		best := time.Hour
		for range 5 {
			began := time.Now()
			got := anonymous(known).json(string(data))
			best = min(best, time.Since(began))
			if strings.Contains(got, "@") || !json.Valid([]byte(got)) {
				t.Fatalf("%.300s", got)
			}
		}
		t.Logf("%d kB in %v", len(data)/1000, best)
		return best
	}
	one, many := quickest(820), quickest(16*820)
	if one > 500*time.Millisecond { // also with the race detector, which takes ten times as long
		t.Errorf("%v", one)
	}
	if many > 80*one { // 256 times as long if it grew with the square
		t.Errorf("sixteen times as much takes %v instead of %v", many, one)
	}
}
