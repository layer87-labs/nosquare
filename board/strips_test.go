package board

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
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

// Narrow fields with long words, labels too long for a module, a second supply and a device outside its row.
func TestStripsOfAHardBox(t *testing.T) {
	v := ownDetached(t, "de")
	x := v.b.Boards[0]
	x.Rows, x.Modules, x.Devices = 1, 12, nil
	for _, other := range v.b.Boards[1:] {
		other.FedBy = ""
	}
	for i := range 12 {
		x.Devices = append(x.Devices, &building.Device{ID: fmt.Sprintf("dev-w%d", i), Kind: "breaker", Row: 1, Slot: float64(i + 1), Width: 1,
			Label: []string{"F12.11", "Sicherung Kueche links", "F3"}[i%3] + strings.Repeat("x", i/3), State: "assumed",
			Text: "Waschmaschinenanschluss Hauswirtschaftsraum", Circuits: []string{"sys-circuit-kitchen"}, Phases: []string{"L1"}})
	}
	x.Devices = append(x.Devices, &building.Device{ID: "dev-out", Kind: "breaker", Label: "F99", Row: 1, Slot: 13, Width: 1, State: "known"})
	for _, height := range []float64{12, 18, 45} {
		doc, err := Of(v.b, v.g, "de").strips(Print{Boards: []string{x.Node}}, height)
		if err != nil {
			t.Fatal(err)
		}
		if clashes := doc.Clashes(); len(clashes) > 0 {
			t.Errorf("%v mm: %d clashes, first %s", height, len(clashes), clashes[0])
		}
	}
	v = Of(v.b, v.g, "en")
	rows := v.Table(Print{Boards: []string{x.Node}})
	if last := rows[len(rows)-1]; last[1] != "Note" || !strings.Contains(last[5], "no proof") || !strings.Contains(last[5], v.Box(x.Node).Version) {
		t.Errorf("last row: %q", last)
	}
}
