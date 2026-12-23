package board

import (
	"slices"
	"strings"
	"testing"
)

// The strips are true to size: 18 mm a module, nothing on top of anything, in both languages.
func TestStrips(t *testing.T) {
	if got := moduleWidth * 12; got < 612.2 || got > 612.3 { // 216 mm in points
		t.Errorf("12 modules are %v points", got)
	}
	for _, lang := range []string{"en", "de"} {
		for _, height := range []float64{12, 0, 45} {
			doc, err := detached(t, lang).strips(Print{}, height)
			if err != nil {
				t.Fatal(err)
			}
			if clashes := doc.Clashes(); len(clashes) > 0 {
				t.Errorf("%s, %v mm: %s", lang, height, strings.Join(clashes, "\n"))
			}
		}
	}
	if _, err := detached(t, "en").strips(Print{}, 5); err == nil {
		t.Error("a strip of 5 mm")
	}
}

func TestTable(t *testing.T) {
	rows := detached(t, "en").Table(Print{Boards: []string{"n-board"}})
	var f2 []string
	outputs := 0
	for _, row := range rows {
		if row[1] == "F2" {
			f2 = row
		}
		if strings.HasPrefix(row[1], "A1.") {
			outputs++
		}
	}
	want := []string{"F2", "2", "Circuit breaker", "Sockets kitchen", "Kitchen", "B16", "Q2", "L1"}
	if f2 == nil || !slices.Equal([]string{f2[1], f2[2], f2[4], f2[5], f2[6], f2[7], f2[8], f2[9]}, want) || outputs != 8 {
		t.Errorf("F2: %q, %d outputs", f2, outputs)
	}
}
