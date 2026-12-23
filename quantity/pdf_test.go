package quantity

import (
	"strings"
	"testing"
)

// A long list runs over several pages without texts on top of each other, also with very long words and many rooms.
func TestPDFLayout(t *testing.T) {
	line := Line{Group: Electrical, Name: "Socket", Count: 400, Unit: "pcs", Details: []string{strings.Repeat("x", 500)}, Basis: Basis{Measured: 400}}
	for range 200 {
		line.Places = append(line.Places, Place{Name: "A room with a rather long name", Count: 2})
	}
	list := &List{Lang: "de", Lines: []Line{line}, Gaps: []Gap{{Text: strings.Repeat("gap ", 200)}}, Notes: []string{"note"}}
	for range 80 {
		list.Lines = append(list.Lines, Line{Group: Frames, Name: "Frame", Count: 1, Unit: "pcs", Places: []Place{{Name: "Hall", Count: 1}}})
	}
	doc, err := list.document(Letter{Project: "Example", Address: "Line one\nLine two", Date: "2026-01-02"})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Pages() < 3 {
		t.Errorf("only %d pages", doc.Pages())
	}
	if clashes := doc.Clashes(); len(clashes) > 0 {
		t.Errorf("texts on top of each other: %q", clashes[:min(len(clashes), 5)])
	}
}
