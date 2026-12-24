package board

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/storage"
)

func detached(t *testing.T, lang string) *View {
	t.Helper()
	root := os.DirFS("../examples/detached-house")
	files := map[string][]byte{}
	err := fs.WalkDir(root, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		files[path], err = fs.ReadFile(root, path)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := building.Load(t.Context(), storage.NewMemory(files), building.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	g, err := geometry.Derive(t.Context(), b, geometry.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return Of(b, g, lang)
}

// Nothing on the sheet lies on something else or runs out of its place, in both languages and both directions.
func TestSheetLayout(t *testing.T) {
	for _, lang := range []string{"en", "de"} {
		for _, landscape := range []bool{false, true} {
			v := detached(t, lang)
			doc, err := v.document(Print{Landscape: landscape})
			if err != nil {
				t.Fatal(err)
			}
			if clashes := doc.Clashes(); len(clashes) > 0 {
				t.Errorf("%s, landscape %v: %s", lang, landscape, strings.Join(clashes, "\n"))
			}
			// four boxes, the big one on one page in portrait
			if n := doc.Pages(); n < 4 || n > 5 {
				t.Errorf("%s, landscape %v: %d pages", lang, landscape, n)
			}
			var content bytes.Buffer
			if err := doc.Write(&content); err != nil {
				t.Fatal(err)
			}
		}
	}
	v := detached(t, "en")
	if _, err := v.document(Print{Boards: []string{"n-nothing"}}); err == nil {
		t.Error("a sheet of no box")
	}
}

func TestRating(t *testing.T) {
	for want, d := range map[string]building.Device{
		"B16":            {Characteristic: "B", Rating: 16, Poles: 1},
		"C16 3p":         {Characteristic: "C", Rating: 16, Poles: 3},
		"40 A 30 mA 3+N": {Rating: 40, Residual: 30, Poles: 3, Neutral: true},
		"10000 A":        {Rating: 10000},
	} {
		if got := Rating(&d); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// A big box with breakers of one module, all of them assumed: nothing may run into its neighbour.
func TestSheetOfAWideBox(t *testing.T) {
	for _, modules := range []int{24, 36, 48, 72} {
		for _, landscape := range []bool{false, true} {
			v := detached(t, "de")
			x := v.b.Boards[0]
			x.Rows, x.Modules, x.Devices = 2, modules, nil
			for _, other := range v.b.Boards[1:] {
				other.FedBy = "" // its feeder is gone with the devices
			}
			for i := range modules {
				x.Devices = append(x.Devices, &building.Device{ID: fmt.Sprintf("dev-w%d", i), Kind: "breaker", Label: fmt.Sprintf("F%d", i+1),
					Row: 1, Slot: float64(i + 1), Width: 1, Poles: 1, Rating: 16, Characteristic: "B", Phases: []string{"L1"}, State: "assumed",
					Text: "Waschmaschine"})
				x.Devices = append(x.Devices, &building.Device{ID: fmt.Sprintf("dev-x%d", i), Kind: "terminals", Label: fmt.Sprintf("F1.%d", i+1),
					Row: 2, Slot: float64(i + 1), Width: 1, State: "assumed", Text: "Reihenklemmen"})
			}
			doc, err := Of(v.b, v.g, "de").document(Print{Boards: []string{x.Node}, Landscape: landscape})
			if err != nil {
				t.Fatal(err)
			}
			if clashes := doc.Clashes(); len(clashes) > 0 {
				t.Errorf("%d modules, landscape %v: %d clashes, first %s", modules, landscape, len(clashes), clashes[0])
			}
		}
	}
}

// What the paper has to say: a second supply at both devices, all rooms behind a device that feeds a box, and another
// version when a name on it changes.
func TestSheetSays(t *testing.T) {
	v := detached(t, "en")
	f2, f3 := v.items["dev-f2"], v.items["dev-f3"]
	if len(f2.AlsoFedBy) != 0 || len(f3.AlsoFedBy) != 0 {
		t.Errorf("as it is: %q %q", f2.AlsoFedBy, f3.AlsoFedBy)
	}
	before := v.Box("n-board").Version
	utility := v.b.System("sys-circuit-utility")
	utility.Segments = append(utility.Segments, &building.Segment{ID: "g-second", Type: "elec:cable", From: "n-board/out-5", To: "n-so-kitchen-2/in"})
	feeder, _ := v.b.Device("dev-f8")
	feeder.Circuits = []string{"sys-circuit-cooker"}
	v = Of(v.b, v.g, "en")
	if got := v.items["dev-f2"].AlsoFedBy; !slices.Equal(got, []string{"F3"}) {
		t.Errorf("F2: %q", got)
	}
	if got := v.items["dev-f3"].AlsoFedBy; !slices.Equal(got, []string{"F2"}) {
		t.Errorf("F3: %q", got)
	}
	if got := v.items["dev-f8"].Rooms; len(got) < 5 {
		t.Errorf("F8 feeds a box and a circuit: %q", got)
	}
	after := v.Box("n-board").Version
	v.b.System("sys-circuit-kitchen").Names = map[string]string{"en": "Sauna"}
	if renamed := Of(v.b, v.g, "en").Box("n-board").Version; before == after || renamed == after {
		t.Errorf("versions %s %s %s", before, after, renamed)
	}
}

// The box of the example, 23 devices in four rows and an actuator with 8 outputs, fits on one sheet.
func TestSheetOnOnePage(t *testing.T) {
	for _, lang := range []string{"en", "de"} {
		doc, err := detached(t, lang).document(Print{Boards: []string{"n-board"}})
		if err != nil {
			t.Fatal(err)
		}
		if doc.Pages() != 1 {
			t.Errorf("%s: %d pages", lang, doc.Pages())
		}
	}
}
