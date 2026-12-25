package survey

import (
	"encoding/json"
	"testing"
)

// Threat: the skill sends a hipped roof with steeper short sides to the AI client, and the steps it gives do not work.
func TestAHippedRoofWithSteeperShortSides(t *testing.T) {
	p := pool(usual())
	files := hut(t, p)
	// the wall outside is 10.6 m by 8.6 m; from 3 m to 6 m the long sides rise over 4.3 m and the short ones over 2 m
	at := map[string][]float64{"p-roof-1": {-300, -300, 3000}, "p-roof-2": {10300, -300, 3000}, "p-roof-3": {10300, 8300, 3000}, "p-roof-4": {-300, 8300, 3000},
		"p-roof-5": {1700, 4000, 6000}, "p-roof-6": {8300, 4000, 6000}}
	var steps []any
	var rows []any
	for _, id := range []string{"p-roof-1", "p-roof-2", "p-roof-3", "p-roof-4", "p-roof-5", "p-roof-6"} {
		steps = append(steps, map[string]any{"op": "add", "kind": "point", "in": "s-ground", "values": map[string]any{"id": id, "kind": "roof"}})
		rows = append(rows, map[string]any{"kind": "coordinate", "at": id, "value": at[id], "sigma": 50, "source": "plan"})
	}
	side := func(id string, points ...string) map[string]any { return map[string]any{"id": id, "points": points} }
	steps = append(steps, map[string]any{"op": "add", "kind": "element", "values": map[string]any{"id": "e-roof", "type": "core:roof", "planes": []any{
		side("front", "p-roof-1", "p-roof-2", "p-roof-6", "p-roof-5"), side("back", "p-roof-3", "p-roof-4", "p-roof-5", "p-roof-6"),
		side("left", "p-roof-4", "p-roof-1", "p-roof-5"), side("right", "p-roof-2", "p-roof-3", "p-roof-6")}}})
	steps = append(steps, map[string]any{"op": "set", "kind": "room", "id": "r-room", "values": map[string]any{"ceiling": map[string]any{"surface": "roof"}}})
	args, err := json.Marshal(map[string]any{"operations": steps, "observations": rows})
	if err != nil {
		t.Fatal(err)
	}
	preview, r := asked(t, p, files, Tool{Name: ToolEdit, Language: "en", Confirmed: true, Args: args})
	roof := theRoof(t, r)
	pitches := map[string]float64{}
	for _, x := range roof.Planes {
		pitches[x.ID] = x.Pitch
	}
	for id, want := range map[string]float64{"front": 34.9, "back": 34.9, "left": 56.3, "right": 56.3} {
		if !near(pitches[id], want) {
			t.Errorf("%s: %g degrees, not %g", id, pitches[id], want)
		}
	}
	if n := pick(preview, "findings.counts.contradictions"); n != 0.0 {
		t.Errorf("%v contradictions", n)
	}
}
