package survey

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/fault"
)

func foundBy(t *testing.T, p *Pool, files map[string][]byte, args string, confirmed bool) (Change, map[string][]byte) {
	t.Helper()
	_, r := asked(t, p, files, Tool{Name: ToolFound, Language: "en", Args: []byte(args), Confirmed: confirmed})
	var c Change
	if err := json.Unmarshal(r.Answer, &c); err != nil {
		t.Fatal(err)
	}
	return c, r.Files
}

func TestFoundLine(t *testing.T) {
	p, files := pool(usual()), example(t, "detached-house")
	c, after := foundBy(t, p, files, `{"spots":[{"room":"Kitchen","wall":"1-2","along_mm":1200,"height_mm":1100}],"look":"NYM","color":"grey","live":"live"}`, false)
	if l := c.Line; c.NeedsConfirm || l == nil || l.Number != 3 || l.KindName != "cable" || l.OpenEnds != 2 || l.By != "Ada" || l.Date != "2026-12-23" ||
		!slices.Equal(l.Where, []string{"Kitchen, wall 1-2, 120 cm from corner 1, 110 cm above the floor"}) {
		t.Fatalf("%+v", l)
	}
	// the open ends are asked on the to-do list
	answer, _ := asked(t, p, after, Tool{Name: ToolTodo, Language: "en", Args: []byte(`{}`)})
	if text, _ := json.Marshal(answer); !strings.Contains(string(text), "Where does the line found here lead? (NYM, Kitchen, wall 1-2, 120 cm from corner 1, 110 cm above the floor)") {
		t.Errorf("no question: %.900s", text)
	}
	// from the other corner of the same wall
	c, _ = foundBy(t, p, files, `{"spots":[{"room":"Kitchen","wall":"2-1","along_mm":100}]}`, false)
	if s := c.Line.Spots[0]; s.Anchor != s.Edge[0] || s.Height != nil {
		t.Errorf("%+v", s)
	}
	first, _ := foundBy(t, p, files, `{"spots":[{"room":"Kitchen","wall":"1-2","along_mm":100}]}`, false)
	if a, b := first.Line.Spots[0].Edge, c.Line.Spots[0].Edge; a[0] != b[1] || a[1] != b[0] {
		t.Errorf("%v and %v", a, b)
	}
	// a change adds a place, keeps the rest and is shown before it is stored
	c, after = foundBy(t, p, after, `{"number":3,"to":"n-so-kitchen-2","circuit":"Sockets kitchen","spots":[{"room":"Kitchen","wall":"1-2","along_mm":1200,"height_mm":2400}]}`, false)
	if l := c.Line; !c.NeedsConfirm || c.LineBefore == nil || c.LineBefore.OpenEnds != 2 || l.OpenEnds != 1 || len(l.Spots) != 2 || l.Color != "grey" || l.ToName == "" || l.CircuitName != "Sockets kitchen" {
		t.Errorf("%+v", c.Line)
	}
	if len(c.Difference.Changed) != 1 || c.Difference.Changed[0].ID != "found-3" {
		t.Errorf("%+v", c.Difference)
	}
	// a wrong place is replaced, and who said that it is live does not say that nobody knows
	if c, _ := foundBy(t, p, after, `{"number":3,"replace_spots":true,"live":"unknown","spots":[{"room":"Kitchen","wall":"2-1","along_mm":3420}]}`, false); len(c.Line.Spots) != 1 || c.Line.By != "" ||
		c.Line.Where[0] != "Kitchen, wall 1-2, 342 cm from corner 2" { // 25 mm more than the wall, as on site
		t.Errorf("%+v", c.Line)
	}
	if c, _ = foundBy(t, p, after, `{"number":3,"remove":true}`, false); !c.NeedsConfirm || len(c.Difference.Removed) == 0 || c.Line != nil {
		t.Errorf("%+v", c.Difference)
	}
	for args, code := range map[string]fault.Code{
		`{"look":"NYM"}`: fault.Usage,
		`{"spots":[{"room":"Kitchen","wall":"1-2","along_mm":120000}]}`:            fault.Usage, // longer than the wall
		`{"spots":[{"room":"Kitchen","wall":"1-2","height_mm":-5}]}`:               fault.Usage,
		`{"spots":[{"room":"Kitchen","wall":"1-3"}]}`:                              fault.Ref,
		`{"spots":[{"room":"Kitchn","wall":"1-2"}]}`:                               fault.Ref,
		`{"spots":[{"room":"Kitchen","wall":"1-2"}],"to":"nothing"}`:               fault.Ref,
		`{"spots":[{"room":"Kitchen","wall":"1-2"}],"live":"perhaps"}`:             fault.Usage,
		`{"number":99,"look":"x"}`:                                                 fault.Ref,
		`{"spots":[{"point":"p-gate-drive","room":"Kitchen"}]}`:                    fault.Usage,
		`{"spots":[{"point":"p-none"}]}`:                                           fault.Ref,
		`{"remove":true,"spots":[{"room":"Kitchen","wall":"1-2","along_mm":100}]}`: fault.Usage,
	} {
		if _, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolFound, Args: []byte(args), Time: "2026-12-24T01:00:00+00:00"}}); fault.CodeOf(err) != code {
			t.Errorf("%s: %v", args, err)
		}
	}
}

// With the wall open the room is often not measured yet.
func TestFoundLineInAnUnmeasuredRoom(t *testing.T) {
	p, files := pool(usual()), example(t, "detached-house")
	for name, content := range files {
		if strings.HasPrefix(name, "observations/") {
			var kept [][]byte
			for _, row := range bytes.SplitAfter(content, []byte("\n")) {
				if !bytes.Contains(row, []byte("kitchen")) {
					kept = append(kept, row)
				}
			}
			files[name] = bytes.Join(kept, nil)
		}
	}
	_, r := asked(t, p, files, Tool{Name: ToolSeen, Language: "en", Args: []byte(`{"room":"r-kitchen"}`)})
	var a LinesPage
	if err := json.Unmarshal(r.Answer, &a); err != nil {
		t.Fatal(err)
	}
	if a.Room == nil || a.Room.Measured || len(a.Room.Ring) != 0 || len(a.Room.Walls) != 4 {
		t.Fatalf("%+v", a.Room)
	}
	c, after := foundBy(t, p, files, `{"spots":[{"room":"Kitchen","wall":"1-2","along_mm":1200,"height_mm":1100}]}`, false)
	if !strings.HasSuffix(c.Line.Where[0], "120 cm from corner 1, 110 cm above the floor") {
		t.Errorf("%q", c.Line.Where)
	}
	// a room without a drawing hears of what was seen from the room behind as well
	c, both := foundBy(t, p, after, `{"spots":[{"room":"Utility room","wall":"3-4","along_mm":500}]}`, false)
	answer, _ := asked(t, p, both, Tool{Name: ToolLines, Language: "en", Args: []byte(`{"room":"r-kitchen"}`)})
	expect(t, answer, "found_lines.0.number", c.Line.Number)
	// the question stays, while the corners may get other numbers once they are measured
	answer, _ = asked(t, p, after, Tool{Name: ToolTodo, Language: "en", Args: []byte(`{}`)})
	if text, _ := json.Marshal(answer); !strings.Contains(string(text), "(cable, Kitchen, 110 cm above the floor)") {
		t.Errorf("%.900s", text)
	}
}

// An end stays known when the device there is taken out later.
func TestFoundLineToARemovedDevice(t *testing.T) {
	p, files := pool(usual()), example(t, "detached-house")
	_, files = foundBy(t, p, files, `{"to":"n-so-kitchen-2","spots":[{"room":"Kitchen","wall":"1-2"}]}`, false)
	for name, content := range files {
		files[name] = bytes.Replace(content, []byte("id: \"n-so-kitchen-2\"\n"), []byte("id: \"n-so-kitchen-2\"\n    state: \"removed\"\n"), 1)
	}
	answer, _ := asked(t, p, files, Tool{Name: ToolSeen, Language: "en", Args: []byte(`{"number":3}`)})
	if name, _ := pick(answer, "edit.to_name").(string); !strings.HasSuffix(name, " (removed)") {
		t.Errorf("%q", name)
	}
}

func TestReadFoundLines(t *testing.T) {
	p, files := pool(usual()), example(t, "detached-house")
	answer, _ := asked(t, p, files, Tool{Name: ToolLines, Language: "de", Args: []byte(`{"room":"r-utility"}`)})
	expect(t, answer, "count", 2, "found_lines.1.number", 1, "found_lines.0.number", 2, "found_lines.0.kind_name", "Rohr", "found_lines.0.from_name", "Verteiler", "found_lines.0.open_ends", 1)
	_, r := asked(t, p, files, Tool{Name: ToolSeen, Language: "en", Args: []byte(`{"room":"r-kitchen","number":1}`)})
	var a LinesPage
	if err := json.Unmarshal(r.Answer, &a); err != nil {
		t.Fatal(err)
	}
	if a.Count != 2 || a.Edit == nil || a.Edit.Number != 1 || a.Room == nil || len(a.Room.Walls) != len(a.Room.Ring) || len(a.Room.Openings) < 3 || len(a.Places) == 0 || len(a.Circuits) == 0 {
		t.Fatalf("%+v", a)
	}
	var walls []string
	for _, w := range a.Room.Walls {
		where := w.To
		if w.Outside {
			where = "outside"
		}
		walls = append(walls, w.Wall+" "+where)
	}
	if got := strings.Join(walls, ", "); got != "1-2 Utility room, 2-3 outside, 3-4 outside, 4-1 Living room" {
		t.Error(got)
	}
}

// A line high up in the hall is listed for the room above as well when nobody can tell whether it runs there.
func TestFoundLineAboveTheCeilingWhenAHeightIsMissing(t *testing.T) {
	for _, missing := range []bool{false, true} {
		p, files := pool(usual()), example(t, "detached-house")
		for name, content := range files {
			if missing && strings.HasPrefix(name, "observations/") {
				files[name] = []byte(strings.Join(slices.DeleteFunc(strings.SplitAfter(string(content), "\n"), func(row string) bool {
					return strings.Contains(row, `"level_transfer"`) && strings.Contains(row, `"to": "s-upper"`)
				}), ""))
			}
		}
		files["model/found.yaml"] = []byte(`found:
  - {id: "found-1", kind: "cable", live: "unknown", spots: [{room: "r-hall", edge: ["p-hall-2", "p-hall-3"], anchor: "p-hall-2", along: 1500, height: 3200}]}
`)
		_, r := asked(t, p, files, Tool{Name: ToolLines, Language: "en", Args: []byte(`{"room":"r-landing"}`)})
		var a LinesPage
		if err := json.Unmarshal(r.Answer, &a); err != nil {
			t.Fatal(err)
		}
		if len(a.Lines) != 1 || slices.ContainsFunc(a.Lines[0].Perhaps, func(o Object) bool { return o.ID == "r-landing" && o.Name == "Landing" }) != missing {
			t.Errorf("height missing %v: %+v", missing, a.Lines)
		}
	}
}
