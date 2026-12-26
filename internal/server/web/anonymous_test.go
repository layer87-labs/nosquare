package web

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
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

// A long answer about a building with many members takes no time that anybody notices.
func TestAnonymousIsQuick(t *testing.T) {
	var known []address
	for n := range 20 {
		known = append(known, address{fmt.Sprintf("member%d@example.org", n), anotherMember})
	}
	var rows []map[string]any
	for n := 0; n < 820; n++ {
		rows = append(rows, map[string]any{"id": n, "by": fmt.Sprintf("member%d@example.org", n%20), "note": "seen <member3@example.org> in the kitchen behind the wall, and at the door", "value": 1234.5})
	}
	data, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	got := anonymous(known).json(string(data))
	took := time.Since(began)
	t.Logf("%d kB in %v", len(data)/1000, took)
	if strings.Contains(got, "@") || !json.Valid([]byte(got)) || took > 10*time.Second {
		t.Errorf("%v: %.300s", took, got)
	}
}
