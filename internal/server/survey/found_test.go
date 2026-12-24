package survey

import (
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
		!slices.Equal(l.Where, []string{"Kitchen, 120 cm from the corner, 110 cm above the floor"}) {
		t.Fatalf("%+v", l)
	}
	// the open ends are asked on the to-do list
	answer, _ := asked(t, p, after, Tool{Name: ToolTodo, Language: "en", Args: []byte(`{}`)})
	if text, _ := json.Marshal(answer); !strings.Contains(string(text), "Where does the line found here lead? (NYM, Kitchen, 120 cm from the corner, 110 cm above the floor)") {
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
		`{"spots":[{"point":"p-none"}]}`:                                           fault.Ref,
		`{"remove":true,"spots":[{"room":"Kitchen","wall":"1-2","along_mm":100}]}`: fault.Usage,
	} {
		if _, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolFound, Args: []byte(args), Time: "2026-12-24T01:00:00+00:00"}}); fault.CodeOf(err) != code {
			t.Errorf("%s: %v", args, err)
		}
	}
}

func TestReadFoundLines(t *testing.T) {
	p, files := pool(usual()), example(t, "detached-house")
	answer, _ := asked(t, p, files, Tool{Name: ToolLines, Language: "de", Args: []byte(`{"room":"r-utility"}`)})
	expect(t, answer, "count", 1, "found_lines.0.number", 2, "found_lines.0.kind_name", "Rohr", "found_lines.0.from_name", "Verteiler", "found_lines.0.open_ends", 1)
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
