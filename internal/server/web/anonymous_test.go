package web

import "testing"

func TestAnonymous(t *testing.T) {
	known := []address{{"r&d@example.org", "another member"}, {"ada@example.org", `Ada "A"`}}
	const longer = "ada@example.org" + "s" // another domain
	for text, want := range map[string]string{
		`{"by":"r\u0026d@example.org"}`:                `{"by":"another member"}`,
		"{\"by\": \"r&d@example.org\"}":                `{"by": "another member"}`,
		`{"note":"line\nada@example.org."}`:            `{"note":"line\nAda \"A\"."}`,
		`{"note":"Ada@Example.org, xada@example.org"}`: `{"note":"Ada \"A\", xada@example.org"}`,
		`{"note":"ada@example.org.example"}`:           `{"note":"ada@example.org.example"}`,
		`{"note":"` + longer + `"}`:                    `{"note":"` + longer + `"}`,
		`{"changed_by":"gone@example.net"}`:            `{"changed_by":"somebody else"}`,
		`{"note":"gone@example.net","off_by":3}`:       `{"note":"gone@example.net","off_by":3}`,
	} {
		if got := anonymous(text, known); got != want {
			t.Errorf("%s: %s", text, got)
		}
	}
}
