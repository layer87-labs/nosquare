package survey

import (
	"encoding/json"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/arrange"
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
