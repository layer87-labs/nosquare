package planning_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/planning"
)

// A side in two pieces, and a second row that a slightly smaller edge would let in, are said beside the field.
func TestWhatKeepsPanelsAwayIsSaid(t *testing.T) {
	if f := field(t, house(t), south); f.Pieces != 0 || f.Closer != nil {
		t.Errorf("a side in one piece with three rows: %+v, %+v", f.Pieces, f.Closer)
	}
	files := house(t)
	const roof = "model/elements/roof.yaml"
	text := strings.Replace(string(files[roof]), "elements:\n", `  - {id: "p-m-1", kind: "roof"}
  - {id: "p-m-2", kind: "roof"}
elements:
`, 1)
	text = strings.Replace(text, `{id: "south", points: ["p-roof-1", "p-roof-2", "p-roof-3", "p-roof-4"]`, `{id: "above", points: ["p-m-1", "p-m-2", "p-roof-3", "p-roof-4"]}
      - {id: "south", points: ["p-roof-1", "p-roof-2", "p-m-2", "p-m-1"]`, 1)
	files[roof] = []byte(text)
	files["observations/more.jsonl"] = []byte(`{"id": "o-m-1", "kind": "coordinate", "at": "p-m-1", "value": [-300, 2704.7, 6260], "sigma": 5, "source": "survey"}
{"id": "o-m-2", "kind": "coordinate", "at": "p-m-2", "value": [11020, 2704.7, 6260], "sigma": 5, "source": "survey"}
`)
	// 4104 mm up the slope and two rows of 3544: they have their place with 280 mm to the edges, and not with 300
	f := field(t, files, south)
	if f.Pieces != 2 || f.Closer == nil || f.Closer.Edge != 280 || f.Closer.More <= 0 {
		t.Errorf("%d pieces, %+v", f.Pieces, f.Closer)
	}
}

// Panels that somebody has moved keep their places, whatever the distance to the edges is.
func TestMovedPanelsGetNoHintAboutTheEdge(t *testing.T) {
	const solar = "model/elements/solar.yaml"
	for places, want := range map[string]bool{"": true, ", places: [[1000, 1000]]": false} {
		files := house(t)
		files[solar] = []byte(`elements: [{id: "e-solar-1", type: "core:solar_panels", state: "planned", panels: {roof: "e-roof", plane: "south", size: [1134, 1762], upright: true, gap: 20, edge: 460, clearance: 200` + places + `}}]
`)
		if f := field(t, files, south); (f.Closer != nil) != want || f.Count == 0 {
			t.Errorf("places %q: %d panels, %+v", places, f.Count, f.Closer)
		}
	}
}

func TestNamesAndShares(t *testing.T) {
	var names []string
	for n := range 12 {
		names = append(names, fmt.Sprintf("T%d", n+1))
	}
	for want, got := range map[string]string{
		"T1, T2, T3, T4, T5, T6, T7, T8, T9, T10 and 2 more":    planning.Names("en", names),
		"T1, T2, T3, T4, T5, T6, T7, T8, T9, T10 und 2 weitere": planning.Names("de", names),
		"T1, T2":                      planning.Names("en", names[:2]),
		strings.Repeat("ü", 60) + "…": planning.Names("en", []string{strings.Repeat("ü", 90)}),
		"0":                           planning.Percent("en", 0), "less than 1": planning.Percent("en", 0.002), "weniger als 1": planning.Percent("de", 0.002), "1": planning.Percent("en", 0.01), "23": planning.Percent("en", 0.234),
	} {
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
