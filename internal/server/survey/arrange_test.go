package survey

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/png"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/arrange"
	"github.com/layer87-labs/nosquare/internal/houses"
)

// rented is a building of one room: 4.2 m by 3.5 m, the door in the wall at the bottom of the plan, 90 cm wide and
// 165 cm from its left end, the window opposite.
func rented(t *testing.T, p *Pool) map[string][]byte {
	t.Helper()
	files, _ := created(t, p, `{"name": "Flat", "storeys": 1}`)
	_, r, err := roomBy(t, p, files, `{"storey":"s-ground","name":"Zimmer","width":4200,"depth":3500,"height":2500,"outer":300,
		"openings":[{"wall":"a","kind":"door","width":900,"height":2000},{"wall":"c","kind":"window","width":1400,"height":1300,"sill":900}]}`)
	if err != nil {
		t.Fatal(err)
	}
	return r.Files
}

func edited(t *testing.T, p *Pool, files map[string][]byte, operations string) map[string][]byte {
	t.Helper()
	r, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolEdit, Args: []byte(`{"operations":[` + operations + `]}`), By: "Ada", Time: day, Confirmed: true}})
	if err != nil {
		t.Fatal(err)
	}
	return r.Files
}

func try(t *testing.T, p *Pool, files map[string][]byte, args, lang string) (ArrangeAnswer, *Result, error) {
	t.Helper()
	r, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolArrange, Args: []byte(args), By: "Ada", Time: day, Language: lang}})
	var a ArrangeAnswer
	if err == nil {
		err = json.Unmarshal(r.Answer, &a)
	}
	return a, r, err
}

func tried(t *testing.T, p *Pool, files map[string][]byte, args string) ArrangeAnswer {
	t.Helper()
	a, r, err := try(t, p, files, args, "en")
	if err != nil {
		t.Fatalf("%v: %s", err, args)
	}
	if r.Files != nil {
		t.Error("a try leads to files")
	}
	return a
}

func texts(a ArrangeAnswer) string {
	var lines []string
	for _, f := range a.Facts {
		lines = append(lines, f.Kind+": "+f.Text)
	}
	return strings.Join(append(lines, a.Unknown...), "\n")
}

const (
	day      = "2026-05-04T10:00:00+00:00"
	bed      = `{"template":"bed","x":700,"y":2460,"turn":180,"sizes":{"width":"140cm","depth":"208cm","height":"90cm"}}`
	wardrobe = `{"template":"wardrobe","x":3900,"y":1750,"turn":90,"sizes":{"width":"150cm","depth":"60cm","height":"210cm"}}`
)

func pieces(list ...string) string { return `{"pieces":[` + strings.Join(list, ",") + `]}` }

// The places that go in come out again, whichever wall the program ties a piece to, and what is stored is what was tried.
func TestTryingAndStoringLeadToTheSame(t *testing.T) {
	p := pool(usual())
	files := rented(t, p)
	first := tried(t, p, files, `{}`)
	if first.Tried || first.Room.ID != "r-zimmer" || len(first.Room.Corners) != 4 || len(first.Room.Openings) != 2 || len(first.Room.Pieces) != 0 {
		t.Fatalf("%+v", first.Room)
	}
	if c := first.Room.Corners[3]; c.Corner != "4" || c.X != 0 || c.Y != 0 {
		t.Errorf("corner %+v", c)
	}
	list := pieces(bed, wardrobe,
		`{"template":"table","x":2300,"y":1700,"turn":30,"sizes":{"width":"1200","depth":"800","height":"750"}}`,
		`{"template":"box","name":"Trunk","x":300,"y":400,"turn":270,"sizes":{"width":"600","depth":"500","height":"400"}}`)
	a := tried(t, p, files, list)
	want := [][3]float64{{700, 2460, 180}, {3900, 1750, 90}, {2300, 1700, 30}, {300, 400, 270}}
	check := func(a ArrangeAnswer) {
		t.Helper()
		if len(a.Room.Pieces) != len(want) {
			t.Fatalf("%d pieces", len(a.Room.Pieces))
		}
		for i, x := range a.Room.Pieces {
			if got := [3]float64{x.X, x.Y, x.Turn}; math.Abs(got[0]-want[i][0]) > 1 || math.Abs(got[1]-want[i][1]) > 1 || math.Abs(got[2]-want[i][2]) > 0.2 {
				t.Errorf("%s: %v, want %v", x.ID, got, want[i])
			}
		}
	}
	if check(a); !a.Tried {
		t.Error("not marked as tried")
	}
	files = edited(t, p, files, `{"op":"arrange","arrange":`+list+`}`)
	stored := tried(t, p, files, `{}`)
	check(stored)
	if texts(stored) != texts(a) {
		t.Errorf("stored:\n%s\ntried:\n%s", texts(stored), texts(a))
	}
	// one moves, one goes, the others stay where they are
	next := `{"pieces":[{"id":"e-bed-1","x":2300,"y":2460}],"without":["e-table-1"]}`
	a = tried(t, p, files, next)
	want = [][3]float64{{2300, 2460, 180}, want[1], want[3]}
	check(a)
	if len(a.Room.Gone) != 1 || a.Room.Gone[0].ID != "e-table-1" {
		t.Errorf("taken out: %+v", a.Room.Gone)
	}
	files = edited(t, p, files, `{"op":"arrange","arrange":`+next+`}`)
	// it comes back with the sizes it had
	a = tried(t, p, files, `{"pieces":[{"id":"e-table-1","x":2300,"y":600}]}`)
	i := slices.IndexFunc(a.Room.Pieces, func(x arrange.Piece) bool { return x.ID == "e-table-1" })
	if i < 0 || a.Room.Pieces[i].Width != 1200 || a.Room.Pieces[i].Sizes["width"] != "measured" || a.Room.Pieces[i].Y != 600 {
		t.Errorf("%+v", a.Room.Pieces)
	}
}

// Steps, partitions and the like are part of the house: they are neither tried like furniture nor put there with it.
func TestWhatIsBuiltInIsNotArranged(t *testing.T) {
	p := pool(usual())
	files := edited(t, p, example(t, "detached-house"), `{"op":"place","place":{"template":"partition","room":"r-kitchen","wall":["1","2"],"distance":"500"}}`)
	for args, want := range map[string]string{
		`{"room":"r-kitchen","pieces":[{"id":"e-partition-1","x":1000,"y":1000}]}`:     "e-partition-1 is built in and no furniture",
		`{"room":"r-kitchen","pieces":[{"template":"steps","x":1000,"y":1000}]}`:       "steps is built in and no furniture",
		`{"room":"r-kitchen","pieces":[{"template":"terrace-roof","x":100,"y":1000}]}`: "terrace-roof is built in and no furniture",
	} {
		in := Input{Files: files, Tool: &Tool{Name: ToolArrange, Language: "en", Args: []byte(args), By: "Ada", Time: "2026-12-23T10:00:00+00:00"}}
		if _, err := p.Derive(t.Context(), "ada", in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", args, err)
		}
	}
	a := tried(t, p, files, `{"room":"r-kitchen"}`)
	if !slices.ContainsFunc(a.Room.Fixed, func(f arrange.Fixed) bool { return f.ID == "e-partition-1" }) {
		t.Errorf("the partition is no obstacle: %+v", a.Room.Fixed)
	}
}

// A place that somebody wants is not one that was measured.
func TestAPlaceSomebodyWantsIsNoMeasurement(t *testing.T) {
	p := pool(usual())
	files := edited(t, p, rented(t, p), `{"op":"arrange","arrange":`+pieces(bed)+`}`)
	found := 0
	for _, path := range slices.Sorted(maps.Keys(files)) {
		for line := range strings.Lines(string(files[path])) {
			if !strings.HasPrefix(path, "observations/") || !strings.Contains(line, "e-bed-1") {
				continue
			}
			place := strings.Contains(line, `"position"`)
			if want := map[bool]string{true: `"statement"`, false: `"survey"`}[place]; !strings.Contains(line, want) {
				t.Errorf("not %s: %s", want, line)
			}
			found++
		}
	}
	if found != 4 {
		t.Errorf("%d observations", found)
	}
}

func TestFactsOfAnArrangement(t *testing.T) {
	p := pool(usual())
	files := rented(t, p)
	opens := edited(t, p, files, `{"op":"set","kind":"opening","id":"op-zimmer-door","values":{"hinge":"p-zimmer-door-j1","swing":"r-zimmer"}}`)
	files2 := edited(t, p, files, `{"op":"add","kind":"system","values":{"id":"sys-power","type":"elec:circuit","name":"Power"}},
		{"op":"add","kind":"node","in":"sys-power","values":{"id":"n-socket","type":"elec:socket","ports":[{"id":"in","role":"in"}],
		"placement":{"host":{"room":"r-zimmer","edge":["p-zimmer-4","p-zimmer-3"]},"anchor":"p-zimmer-4"}}}`)
	files2 = observed(t, p, files2, `[{"kind":"position","target":"n-socket","along":1000,"height":300,"depth":0,"sigma":10,"source":"survey"}]`)
	for _, x := range []struct {
		name  string
		files map[string][]byte
		args  string
		want  []string
		not   []string
	}{
		{"nothing in the way", files, pieces(bed), nil, []string{"overlap:", "outside:", "door:", "window:", "behind:"}},
		{"overlap", files, pieces(bed, `{"template":"box","name":"Table","x":1700,"y":2460,"sizes":{"width":"80cm","depth":"80cm","height":"75cm"}}`), []string{"overlap: Bed and Table overlap by 10 cm."}, nil},
		{"legs beside the bed, the top above it", files, pieces(bed, `{"template":"table","x":1700,"y":2460,"sizes":{"width":"80cm","depth":"80cm","height":"75cm"}}`), []string{"overlap: Bed and Table overlap by 7 cm."}, nil},
		{"overlap with an estimate", files, pieces(bed, `{"template":"box","x":1700,"y":2460,"sizes":{"width":"~80cm","depth":"80cm","height":"75cm"}}`), []string{"overlap by 10 cm. (a size is only estimated)"}, nil},
		{"overlap with an unknown size", files, pieces(bed, `{"template":"table","x":1700,"y":2460,"sizes":{"depth":"80cm","height":"75cm"}}`),
			[]string{"Table: not known are width (drawn as ", "Table: whether it fits cannot be said"}, []string{"overlap:"}},
		{"through the wall", files, pieces(`{"template":"wardrobe","x":3900,"y":3000,"turn":90,"sizes":{"width":"150cm","depth":"60cm","height":"210cm"}}`), []string{"outside: Wardrobe reaches 25 cm beyond the walls."}, nil},
		{"too high", files, pieces(`{"template":"wardrobe","x":3900,"y":1750,"turn":90,"sizes":{"width":"150cm","depth":"60cm","height":"270cm"}}`), []string{"outside: Wardrobe is 20 cm too high for the room."}, nil},
		{"in front of the door", files, pieces(`{"template":"table","x":2100,"y":600,"sizes":{"width":"80cm","depth":"80cm","height":"75cm"}}`),
			[]string{"door: Table stands 20 cm in front of Door, over 80 of its 90 cm.", "Door: nobody recorded which way it opens. Table stands within the reach"}, nil},
		{"unknown swing, further away", files, pieces(`{"template":"table","x":2100,"y":1000,"sizes":{"width":"80cm","depth":"80cm","height":"75cm"}}`),
			[]string{"nobody recorded which way it opens"}, []string{"door:"}},
		{"the leaf meets it", opens, pieces(`{"template":"table","x":2100,"y":1000,"sizes":{"width":"80cm","depth":"80cm","height":"75cm"}}`), []string{"door: Door opens only to about ", "Table is in the way."}, []string{"nobody recorded"}},
		{"a carpet", opens, pieces(`{"template":"box","name":"Carpet","x":2100,"y":1000,"sizes":{"width":"200cm","depth":"100cm","height":"20"}}`), nil, []string{"door:", "passage:"}},
		{"in front of the window", files, pieces(`{"template":"wardrobe","x":2100,"y":3200,"turn":180,"sizes":{"width":"150cm","depth":"60cm","height":"210cm"}}`), []string{"window: Wardrobe stands 0 cm in front of Window, over 140 of its 140 cm."}, nil},
		{"below the window", files, pieces(`{"template":"box","x":2100,"y":3200,"turn":180,"sizes":{"width":"150cm","depth":"60cm","height":"80cm"}}`), nil, []string{"window:"}},
		{"height not known", files, pieces(`{"template":"box","x":2100,"y":3200,"turn":180,"sizes":{"width":"150cm","depth":"60cm"}}`), []string{"Whether Box stands in front of the glass of Window depends on its height"}, []string{"window:"}},
		{"a socket behind it", files2, pieces(`{"template":"wardrobe","x":3200,"y":3190,"turn":180,"sizes":{"width":"150cm","depth":"60cm","height":"210cm"}}`), []string{"behind: ", "(30 cm above the floor) is behind Wardrobe, which stands 1 cm from the wall there."}, nil},
		{"a narrow way", files, pieces(`{"template":"box","name":"Left","x":850,"y":1750,"sizes":{"width":"170cm","depth":"60cm","height":"150cm"}}`, `{"template":"box","name":"Right","x":3200,"y":1750,"sizes":{"width":"200cm","depth":"60cm","height":"150cm"}}`),
			[]string{"passage: 50 cm wide between Left and Right, on the widest way from Door to: Window."}, nil},
		{"no way", files, pieces(`{"template":"box","name":"Bar","x":2100,"y":1750,"sizes":{"width":"420cm","depth":"60cm","height":"150cm"}}`), []string{"passage: No way leads from Door to Window."}, nil},
	} {
		t.Run(x.name, func(t *testing.T) {
			got := texts(tried(t, p, x.files, x.args))
			for _, w := range x.want {
				if !strings.Contains(got, w) {
					t.Errorf("no %q in\n%s", w, got)
				}
			}
			for _, w := range x.not {
				if strings.Contains(got, w) {
					t.Errorf("%q in\n%s", w, got)
				}
			}
		})
	}
}

func observed(t *testing.T, p *Pool, files map[string][]byte, rows string) map[string][]byte {
	t.Helper()
	r, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolEdit, Args: []byte(`{"observations":` + rows + `}`), By: "Ada", Time: day, Confirmed: true}})
	if err != nil {
		t.Fatal(err)
	}
	return r.Files
}

func TestArrangementsThatAreRefused(t *testing.T) {
	p := pool(usual())
	files := edited(t, p, rented(t, p), `{"op":"arrange","arrange":`+pieces(bed)+`}`)
	for _, x := range []struct{ args, want string }{
		{`{"room":"r-nowhere"}`, "there is no room"},
		{`{"without":["e-other"]}`, "no piece of furniture of this room"},
		{`{"without":["op-zimmer-door"]}`, "no piece of furniture of this room"},
		{`{"pieces":[{"id":"e-bed-1","x":1}],"without":["e-bed-1"]}`, "named twice"},
		{`{"pieces":[{"template":"bed"}]}`, "x and y are missing"},
		{`{"pieces":[{"template":"../../etc/passwd","x":1,"y":1}]}`, "there is no template"},
		{`{"pieces":[{"id":"e-bed-1","template":"bed"}]}`, "not both"},
		{`{"pieces":[{"id":"e-bed-1","x":1e300}]}`, "far outside"},
		{`{"pieces":[{"id":"e-bed-1","sizes":{"width":"wide"}}]}`, ""},
		{`{"pieces":[{"id":"e-bed-1","sizes":{"width":"90m"}}]}`, ""},
		{`{"pieces":[` + strings.TrimSuffix(strings.Repeat(bed+",", maxPieces+1), ",") + `]}`, "at most 40 pieces"},
	} {
		_, _, err := try(t, p, files, x.args, "en")
		if err == nil || !strings.Contains(err.Error(), x.want) {
			t.Errorf("%s: %v", x.args[:min(len(x.args), 80)], err)
		}
	}
}

// With more than one room the answer names them instead of taking one.
func TestTheRoomHasToBeNamedWhenThereAreSeveral(t *testing.T) {
	p := pool(usual())
	files := rented(t, p)
	_, r, err := roomBy(t, p, files, `{"storey":"s-ground","name":"Bad","width":2000,"depth":3000,"height":2500,"outer":300,"beside":"r-zimmer","wall":"2-3","between":120}`)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := try(t, p, r.Files, `{}`, "en"); err == nil || !strings.Contains(err.Error(), "r-zimmer, r-bad") {
		t.Error(err)
	}
}

func pieceIn(t *testing.T, a ArrangeAnswer, id string) arrange.Piece {
	t.Helper()
	i := slices.IndexFunc(a.Room.Pieces, func(x arrange.Piece) bool { return x.ID == id })
	if i < 0 {
		t.Fatalf("no %s in %+v", id, a.Room.Pieces)
	}
	return a.Room.Pieces[i]
}

func stands(t *testing.T, a ArrangeAnswer, id string, x, y, turn float64) {
	t.Helper()
	if p := pieceIn(t, a, id); math.Abs(p.X-x) > 1 || math.Abs(p.Y-y) > 1 || math.Abs(p.Turn-turn) > 0.2 {
		t.Errorf("%s at %v/%v turned by %v, want %v/%v turned by %v", id, p.X, p.Y, p.Turn, x, y, turn)
	}
}

// Somebody measured the place again without saying what that replaces, or a later drawing gave another one. A move
// replaces all of it.
func TestAMoveReplacesEveryPlaceThatCounts(t *testing.T) {
	p := pool(usual())
	files := edited(t, p, rented(t, p), `{"op":"arrange","arrange":`+pieces(bed)+`}`)
	for name, rows := range map[string]string{
		"measured": `[{"kind":"position","target":"e-bed-1","along":1500,"height":0,"depth":200,"sigma":5,"source":"survey"}]`,
		"drawings": `[{"kind":"position","target":"e-bed-1","along":1500,"height":0,"depth":200,"sigma":5,"source":"plan","drawing":"A1","revision":"a","issued":"2020-01-01"},
			{"kind":"position","target":"e-bed-1","along":1900,"height":0,"depth":300,"sigma":5,"source":"plan","drawing":"A1","revision":"b","issued":"2021-01-01"}]`,
	} {
		t.Run(name, func(t *testing.T) {
			files := observed(t, p, files, rows)
			move := `{"pieces":[{"id":"e-bed-1","x":2300,"y":1500}]}`
			a := tried(t, p, files, move)
			if stands(t, a, "e-bed-1", 2300, 1500, 180); len(a.Notes) != 0 {
				t.Error(a.Notes)
			}
			stored := edited(t, p, files, `{"op":"arrange","arrange":`+move+`}`)
			stands(t, tried(t, p, stored, `{}`), "e-bed-1", 2300, 1500, 180)
			again := edited(t, p, stored, `{"op":"arrange","arrange":{"pieces":[{"id":"e-bed-1","x":1000,"y":2000}]}}`)
			stands(t, tried(t, p, again, `{}`), "e-bed-1", 1000, 2000, 180)
			// place at the wall between corners 4 and 3, seen from inside with corner 4 on the left
			placed := edited(t, p, files, `{"op":"place","id":"e-bed-1","place":{"room":"r-zimmer","wall":["4","3"],"middle":"100cm","out":"0"}}`)
			q := pieceIn(t, tried(t, p, placed, `{}`), "e-bed-1")
			if back := q.Y - 1040; q.Turn != 0 || math.Abs(back) > 1 {
				t.Errorf("placed at %v/%v turned by %v", q.X, q.Y, q.Turn)
			}
		})
	}
}

func TestAPieceThatStandsElsewhereIsNamed(t *testing.T) {
	x, y := 2300.0, 1500.0
	r := &arrange.Room{Pieces: []arrange.Piece{{ID: "e-bed-1", X: 1500, Y: 1980, Turn: 180}}}
	j := &job{Input: Input{Tool: &Tool{Language: "en"}}}
	want := "e-bed-1 does not stand where it was asked for, but at x 1500, y 1980, turned by 180 degrees."
	if got := j.strays(r, []string{"e-bed-1"}, []PieceAt{{X: &x, Y: &y}}); len(got) != 1 || got[0] != want {
		t.Error(got)
	}
	x, y = 1500.4, 1980
	turn := -180.0
	if got := j.strays(r, []string{"e-bed-1"}, []PieceAt{{X: &x, Y: &y, Turn: &turn}}); len(got) != 0 {
		t.Error(got)
	}
}

// Another colour or size says nothing about the place, and an estimate does not replace a measure without a word.
func TestOnlyWhatIsNamedChanges(t *testing.T) {
	p := pool(usual())
	files := edited(t, p, rented(t, p), `{"op":"arrange","arrange":`+pieces(bed)+`}`)
	files = observed(t, p, files, `[{"kind":"position","target":"e-bed-1","along":1500,"height":0,"depth":200,"sigma":5,"source":"survey"}]`)
	places := func(files map[string][]byte) (n int) {
		for path, data := range files {
			if strings.HasPrefix(path, "observations/") {
				n += strings.Count(string(data), `"position"`)
			}
		}
		return n
	}
	before := pieceIn(t, tried(t, p, files, `{}`), "e-bed-1")
	const change = `{"pieces":[{"id":"e-bed-1","colors":{"frame":"white"},"sizes":{"width":"~120cm"}}]}`
	want := []string{"e-bed-1: an estimate (width = 120 cm) replaces a measured value (140 cm)."}
	a := tried(t, p, files, change)
	if q := pieceIn(t, a, "e-bed-1"); q.X != before.X || q.Y != before.Y || !slices.Equal(a.Notes, want) {
		t.Errorf("%+v, was %+v: %v", q, before, a.Notes)
	}
	r, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolEdit, Args: []byte(`{"operations":[{"op":"arrange","arrange":` + change + `}]}`), By: "Ada", Time: day}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(r.Answer), want[0]) {
		t.Errorf("the preview does not say it: %s", r.Answer)
	}
	if after := edited(t, p, files, `{"op":"arrange","arrange":`+change+`}`); places(after) != places(files) {
		t.Errorf("%d places, were %d", places(after), places(files))
	}
}

func TestWhatNobodyHasYetStaysPlanned(t *testing.T) {
	p := pool(usual())
	files := rented(t, p)
	do := func(arrangement string) { files = edited(t, p, files, `{"op":"arrange","arrange":`+arrangement+`}`) }
	is := func(want bool) {
		t.Helper()
		if q := pieceIn(t, tried(t, p, files, `{}`), "e-bed-1"); q.Planned != want {
			t.Errorf("planned: %v", q.Planned)
		}
	}
	do(pieces(strings.TrimSuffix(bed, "}") + `,"planned":true}`))
	is(true)
	do(`{"without":["e-bed-1"]}`)
	do(`{"pieces":[{"id":"e-bed-1","x":2300,"y":1500}]}`)
	is(true)
	do(`{"pieces":[{"id":"e-bed-1","planned":false}]}`)
	is(false)
	do(`{"without":["e-bed-1"]}`)
	do(`{"pieces":[{"id":"e-bed-1","x":2300,"y":1500}]}`)
	is(false)
	do(`{"pieces":[{"id":"e-bed-1","planned":true}]}`)
	is(true)
}

// Somebody bought it in the meantime. What was planned once does not count when it is taken out again, and the mark for
// it is nothing that people see.
func TestWhatWasBoughtDoesNotBecomePlannedAgain(t *testing.T) {
	p := pool(usual())
	const (
		out  = `{"op":"arrange","arrange":{"without":["e-bed-1"]}}`
		back = `{"op":"arrange","arrange":{"pieces":[{"id":"e-bed-1","x":2300,"y":1500}]}}`
	)
	planned := edited(t, p, rented(t, p), `{"op":"arrange","arrange":`+pieces(strings.TrimSuffix(bed, "}")+`,"planned":true}`)+`}`)
	planned = edited(t, p, planned, out)
	r, err := p.Derive(t.Context(), "ada", Input{Files: planned})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range derived(t, r).Elements {
		if e.ID == "e-bed-1" && len(e.Props) > 0 {
			t.Errorf("people see %v", e.Props)
		}
	}
	for _, state := range []string{`"existing"`, "null"} {
		files := edited(t, p, planned, `{"op":"set","kind":"element","id":"e-bed-1","values":{"state":`+state+`}}`)
		files = edited(t, p, edited(t, p, files, out), back)
		if pieceIn(t, tried(t, p, files, `{"picture":"none"}`), "e-bed-1").Planned {
			t.Errorf("state %s: planned again", state)
		}
	}
}

// The place is one observation, so a new height takes the measured rest with it. That is said.
func TestANewHeightOfAMeasuredPlace(t *testing.T) {
	p := pool(usual())
	told := edited(t, p, rented(t, p), `{"op":"arrange","arrange":`+pieces(bed)+`}`)
	measured := observed(t, p, told, `[{"kind":"position","target":"e-bed-1","along":1500,"height":0,"depth":200,"sigma":5,"source":"survey"}]`)
	for name, x := range map[string]struct {
		files map[string][]byte
		want  int
	}{"told": {told, 0}, "measured": {measured, 1}} {
		before := pieceIn(t, tried(t, p, x.files, `{"picture":"none"}`), "e-bed-1")
		a := tried(t, p, x.files, `{"picture":"none","pieces":[{"id":"e-bed-1","above":"10cm"}]}`)
		if q := pieceIn(t, a, "e-bed-1"); q.X != before.X || q.Y != before.Y || q.Above != 100 {
			t.Errorf("%s: %+v, was %+v", name, q, before)
		}
		if len(a.Notes) != x.want || x.want > 0 && !strings.Contains(a.Notes[0], "all of it counts as stated") {
			t.Errorf("%s: %v", name, a.Notes)
		}
	}
}

// What stands outside is named, even when nobody knows its size.
func TestAPieceOutsideOfTheRoom(t *testing.T) {
	p := pool(usual())
	files := rented(t, p)
	empty, _ := created(t, p, `{"name": "Flat", "storeys": 1}`)
	_, r, err := roomBy(t, p, empty, `{"storey":"s-ground","name":"Zimmer","width":4200,"depth":3500,"height":2500,"outer":300,"cut":{"corner":"cd","width":1500,"depth":1500}}`)
	if err != nil {
		t.Fatal(err)
	}
	const small = `"sizes":{"width":"50cm","depth":"50cm","height":"50cm"}}`
	for _, x := range []struct {
		files      map[string][]byte
		args, want string
	}{
		{files, `{"template":"box","x":2100,"y":3810,` + small, "outside: Box stands outside of the room."},
		{files, `{"template":"box","x":2100,"y":9000,` + small, "outside: Box stands outside of the room."},
		{files, `{"template":"box","x":999999,"y":1000}`, "outside: Box stands outside of the room."},
		{files, `{"template":"box","x":2100,"y":1000,"above":"900cm",` + small, "outside: Box is above the ceiling."},
		{r.Files, `{"template":"box","x":3700,"y":3000,` + small, "outside: Box stands outside of the room."},
		{r.Files, `{"template":"box","x":1000,"y":3000,` + small, ""},
	} {
		got := texts(tried(t, p, x.files, pieces(x.args)))
		if n := strings.Count(got, "outside:"); x.want == "" && n > 0 || x.want != "" && (n != 1 || !strings.Contains(got, x.want)) {
			t.Errorf("%s:\n%s", x.args, got)
		}
	}
}

func TestFactsReadWell(t *testing.T) {
	p := pool(usual())
	files := rented(t, p)
	opens := edited(t, p, files, `{"op":"set","kind":"opening","id":"op-zimmer-door","values":{"hinge":"p-zimmer-door-j1","swing":"r-zimmer"}}`)
	const size = `"sizes":{"width":"80cm","depth":"80cm","height":"75cm"}}`
	for name, x := range map[string]struct {
		files map[string][]byte
		args  string
		want  string
	}{
		"beside a wall":         {files, pieces(`{"template":"box","name":"Bar","x":1850,"y":1750,"sizes":{"width":"370cm","depth":"60cm","height":"150cm"}}`), "passage: 50 cm breit zwischen der Wand und Bar, auf dem breitesten Weg von "},
		"a door that is shut":   {opens, pieces(`{"template":"box","name":"Kiste","x":2100,"y":410,` + size), " geht nicht auf; Kiste ist im Weg."},
		"doors against a wall":  {files, pieces(`{"template":"wardrobe","name":"Schrank","x":3890,"y":1750,"turn":270,"sizes":{"width":"150cm","depth":"60cm","height":"210cm"}}`), "front: Die Vorderseite von Schrank ist 1 cm von einer Wand entfernt."},
		"two of the same name":  {files, pieces(`{"template":"box","name":"Kiste","x":500,"y":1500,`+size, `{"template":"box","name":"Kiste","x":900,"y":1500,`+size), "overlap: Kiste 1 und Kiste 2 "},
		"a name that is a pair": {files, pieces(`{"template":"box","name":"Kiste","x":500,"y":1500,`+size, `{"template":"box","name":"Kiste 1","x":3500,"y":1500,`+size, `{"template":"box","name":"Kiste","x":900,"y":1500,`+size), "overlap: Kiste 2 und Kiste 3 "},
	} {
		t.Run(name, func(t *testing.T) {
			a, _, err := try(t, p, x.files, x.args, "de")
			if err != nil {
				t.Fatal(err)
			}
			if got := texts(a); !strings.Contains(got, x.want) {
				t.Errorf("no %q in\n%s", x.want, got)
			}
		})
	}
	if got := texts(tried(t, p, files, pieces(wardrobe))); strings.Contains(got, "front:") {
		t.Errorf("a wardrobe with its back to the wall:\n%s", got)
	}
}

// A roof from the browser cuts the room at a knee wall, and the ceiling is level where it was given.
func TestUnderARoofWithAKneeWall(t *testing.T) {
	p := pool(usual())
	files := mustRoof(t, p, cornerHeights(hut(t, p), 5, 1000, 1000, 1000, 1000), roofOf("gable", "inside", "A", "eaves", 1000, "survey", "ridge", 4000, "survey")).Files
	if now := tried(t, p, files, `{"picture":"none"}`); now.Room.Lowest != 1000 || now.Room.Height != 2500 {
		t.Errorf("%v to %v mm", now.Room.Lowest, now.Room.Height)
	}
	for _, x := range []struct {
		y, height int
		want      string
	}{{400, 1500, "38.8 cm too high for its place under the slope."}, {4000, 2400, ""}, {4000, 2600, "10 cm too high for its place under the slope."}} {
		got := texts(tried(t, p, files, fmt.Sprintf(`{"picture":"none","pieces":[{"template":"box","x":5000,"y":%d,"sizes":{"width":"50cm","depth":"50cm","height":"%d"}}]}`, x.y, x.height)))
		if x.want == "" && strings.Contains(got, "outside:") || !strings.Contains(got, x.want) {
			t.Errorf("%d mm high at %d:\n%s", x.height, x.y, got)
		}
	}
}

// where is the middle of all that is clearly red, or clearly green, in a picture, and how many pixels that are.
func where(t *testing.T, data []byte, red bool) (x float64, n int) {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for j := range img.Bounds().Dy() {
		for i := range img.Bounds().Dx() {
			r, g, b, _ := img.At(i, j).RGBA()
			if red && r > g*3/2 && r > b*3/2 || !red && g > r*5/4 && g > b*5/4 {
				x, n = x+float64(i), n+1
			}
		}
	}
	return x / float64(max(n, 1)), n
}

// What is left in the plan is left in the 3D picture, wherever it stands and whatever else is there.
func TestLeftInThePlanIsLeftInThePicture(t *testing.T) {
	p := pool(usual())
	files := rented(t, p)
	box := func(name, color string, x, y int) string {
		return fmt.Sprintf(`{"template":"box","name":"%s","x":%d,"y":%d,"colors":{"body":"%s"},"sizes":{"width":"60cm","depth":"60cm","height":"150cm"}}`, name, x, y, color)
	}
	for _, y := range [][2]int{{400, 3100}, {3100, 400}, {1700, 1700}} {
		for _, x := range [][2]int{{500, 3700}, {2700, 1500}} {
			list := box("A", "brick", x[0], y[0]) + "," + box("B", "green", x[1], y[1]) + "," + box("Tall", "white", x[0], 3500-y[0])
			_, r, err := try(t, p, files, `{"picture":"view","pieces":[`+list+`]}`, "en")
			if err != nil {
				t.Fatal(err)
			}
			red, some := where(t, r.Pictures[0], true)
			green, others := where(t, r.Pictures[0], false)
			if some < 100 || others < 100 || (red < green) != (x[0] < x[1]) {
				t.Errorf("x %v, y %v: red at %.0f (%d), green at %.0f (%d)", x, y, red, some, green, others)
			}
		}
	}
}

// Under a slope the whole piece counts, not its middle, and the answer has the lowest and the highest place.
func TestUnderASlope(t *testing.T) {
	p := pool(usual())
	files := map[string][]byte{}
	root := filepath.Join(houses.Root(), "examples", "terraced-house")
	if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		name, _ := filepath.Rel(root, path)
		files[filepath.ToSlash(name)], err = os.ReadFile(path)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	now := tried(t, p, files, `{"room":"r-studio"}`)
	if now.Room.Lowest != 536 || now.Room.Height != 2286 {
		t.Errorf("%v to %v mm", now.Room.Lowest, now.Room.Height)
	}
	// the ceiling falls towards the wall behind the trunk
	for width, want := range map[int]string{20: "", 1000: "outside: Trunk is 46.6 cm too high for its place under the slope."} {
		got := texts(tried(t, p, files, fmt.Sprintf(`{"room":"r-studio","picture":"none","pieces":[{"template":"box","name":"Trunk","x":2300,"y":1000,"sizes":{"width":"%d","depth":"%d","height":"150cm"}}]}`, width, width)))
		if want == "" && strings.Contains(got, "outside:") || !strings.Contains(got, want) {
			t.Errorf("%d mm wide:\n%s", width, got)
		}
	}
}

// The answer says from where the room is seen.
func TestTheAnswerSaysFromWhereTheRoomIsSeen(t *testing.T) {
	p := pool(usual())
	files := rented(t, p)
	for args, want := range map[string]string{`{}`: "lower side of the plan", `{"from":"2"}`: "corner 2; left and right may differ from the plan", `{"picture":"plan"}`: ""} {
		if a := tried(t, p, files, args); a.View != want {
			t.Errorf("%s: %q", args, a.View)
		}
	}
}

// What nobody has yet nobody has measured either, also when it comes back with another size.
func TestAPlannedPieceThatComesBackIsNoMeasurement(t *testing.T) {
	p := pool(usual())
	files := edited(t, p, rented(t, p), `{"op":"arrange","arrange":`+pieces(strings.TrimSuffix(bed, "}")+`,"planned":true}`)+`}`)
	files = edited(t, p, files, `{"op":"arrange","arrange":{"without":["e-bed-1"]}}`)
	files = edited(t, p, files, `{"op":"arrange","arrange":{"pieces":[{"id":"e-bed-1","x":2300,"y":1500,"sizes":{"width":"900"}}]}}`)
	object, _ := asked(t, p, files, Tool{Name: ToolRead, Args: []byte(`{"part":"object","id":"e-bed-1"}`)})
	expect(t, object, "values.state", "planned")
	rows := object["observations"].([]any)
	for _, row := range rows {
		if pick(row, "source") == "survey" {
			t.Errorf("a wish counts as measured: %v", row)
		}
	}
	if len(rows) == 0 {
		t.Error("no observations")
	}
}
