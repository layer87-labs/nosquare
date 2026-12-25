package draft_test

import (
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/storage"
)

// boxes is an invented sheet with a room of 3 x 3 m on every storey.
func boxes(number, revision, issued, heights string, storeys ...string) []byte {
	text := fmt.Sprintf("draft: 1\ndrawing: {number: %s, revision: %s, issued: %q}\nheights: %s\nchains:\n  - {axis: x, marks: [A, B], values: [3000]}\n  - {axis: y, marks: [K, N], values: [3000]}\nwalls:\n  - {id: outer, thickness: 300}\nstoreys:\n", number, revision, issued, heights)
	for _, s := range storeys {
		id, _, _ := strings.Cut(s, " ")
		text += fmt.Sprintf("  - {id: %s, clear_height: 2300, rooms: [{id: box-%s, name: Box, box: [A, K, B, N]}]}\n", strings.Replace(s, " ", ", elevation: ", 1), id)
	}
	return []byte(text)
}

func storeyHeights(t *testing.T, store *storage.Memory) map[string]float64 {
	t.Helper()
	b, err := building.Load(ctx, store, building.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	all, err := geometry.StoreyHeights(ctx, b, b.Observations)
	if err != nil {
		t.Fatal(err)
	}
	heights := map[string]float64{}
	for id, at := range all {
		heights[strings.TrimPrefix(id, "s-")] = math.Round(at)
	}
	return heights
}

// said are the remarks about heights.
func said(t *testing.T, store *storage.Memory, sheet []byte, replace bool) string {
	t.Helper()
	var texts []string
	for _, r := range apply(t, store, sheet, replace).Remarks {
		if text := r.In("en"); strings.Contains(text, " mm") && strings.Contains(text, "storey") || strings.HasPrefix(text, "the height of storey") || strings.HasPrefix(text, "the floor build-up of storey") {
			texts = append(texts, text)
		}
	}
	return strings.Join(texts, "; ")
}

func measured(t *testing.T, store *storage.Memory, rows ...string) {
	t.Helper()
	text := ""
	for i, r := range rows {
		text += fmt.Sprintf("{\"id\": \"o-tape-%d\", %s, \"sigma\": 3, \"source\": \"survey\"}\n", i+1, r)
	}
	if err := store.Write(ctx, "observations/tape.jsonl", []byte(text)); err != nil {
		t.Fatal(err)
	}
}

// The height of a storey is recorded also when the ground floor is not in its sheet, or the answer says why not. What
// has a height already stays where it is.
func TestHeightsOfStoreysFromSheets(t *testing.T) {
	const tape = `"kind": "level_transfer", "from": "s-ground", "to": "s-upper", "value": 2750`
	is := func(pairs ...any) map[string]float64 {
		m := map[string]float64{"ground": 0}
		for i := 0; i < len(pairs); i += 2 {
			m[pairs[i].(string)] = float64(pairs[i+1].(int))
		}
		return m
	}
	fin := func(month int, storeys ...string) []byte {
		return boxes(fmt.Sprintf("S%d", month), "a", fmt.Sprintf("2026-%02d-01", month), "finished", storeys...)
	}
	raw := func(month int, storeys ...string) []byte {
		return boxes(fmt.Sprintf("S%d", month), "a", fmt.Sprintf("2026-%02d-01", month), "raw", storeys...)
	}
	const enter = "and does not change it: enter a sheet that also has the ground floor"
	for name, c := range map[string]struct {
		sheets [][]byte
		tape   []string // after the first sheet
		want   map[string]float64
		said   string // about the last one
	}{
		"alone":                         {[][]byte{fin(1, "ground 0"), fin(2, "upper 2800")}, nil, is("upper", 2800), ""},
		"a cellar alone":                {[][]byte{fin(1, "ground 0"), fin(2, "cellar -2600")}, nil, is("cellar", -2600), ""},
		"two without the ground":        {[][]byte{fin(1, "ground 0"), fin(2, "upper 2800", "attic 5600")}, nil, is("upper", 2800, "attic", 5600), ""},
		"one has a height":              {[][]byte{fin(1, "ground 0", "upper 2800"), fin(2, "upper 2900")}, nil, is("upper", 2800), "storey upper already lies at 2800 mm; this sheet says 2900 mm " + enter},
		"the same height":               {[][]byte{fin(1, "ground 0", "upper 2800"), fin(2, "upper 2800")}, nil, is("upper", 2800), ""},
		"a new one above":               {[][]byte{fin(1, "ground 0", "upper 2800"), fin(2, "upper 2900", "attic 5700")}, nil, is("upper", 2800, "attic", 5700), "storey upper already lies at 2800 mm; this sheet says 2900 mm " + enter},
		"cellar and upper":              {[][]byte{fin(1, "cellar -2600", "ground 0", "upper 2800"), fin(2, "cellar -2500", "upper 2900")}, nil, is("cellar", -2600, "upper", 2800), "storey cellar already lies at -2600 mm; this sheet says -2500 mm " + enter + "; storey upper already lies at 2800 mm; this sheet says 2900 mm " + enter},
		"attic of an earlier sheet":     {[][]byte{fin(1, "ground 0", "upper 2800", "attic 5600"), fin(2, "attic 5700")}, nil, is("upper", 2800, "attic", 5600), "storey attic already lies at 5600 mm; this sheet says 5700 mm " + enter},
		"then a sheet with all":         {[][]byte{fin(1, "ground 0"), fin(2, "upper 2800"), fin(3, "ground 0", "half 1400", "upper 2900")}, nil, is("half", 1400, "upper", 2900), ""},
		"all, two were alone":           {[][]byte{fin(1, "ground 0"), fin(2, "upper 2800"), fin(3, "attic 5600"), fin(4, "ground 0", "upper 2900", "attic 5800")}, nil, is("upper", 2900, "attic", 5800), ""},
		"all, but older than one":       {[][]byte{fin(1, "ground 0"), fin(3, "upper 2800"), fin(2, "ground 0", "half 1400", "upper 2900")}, nil, is("half", 1367, "upper", 2833), "storey half lies at 1367 mm, although this sheet says 1400 mm: other values count as well; storey upper lies at 2833 mm, although this sheet says 2900 mm: other values count as well"},
		"one that others hang on":       {[][]byte{fin(1, "ground 0", "upper 2800", "attic 5600"), fin(2, "ground 0", "upper 2900")}, nil, is("upper", 2900, "attic", 5700), "storey attic lies at 5700 mm now, before at 5600 mm"},
		"measured":                      {[][]byte{fin(1, "ground 0", "upper 2750"), fin(2, "upper 2900")}, []string{tape}, is("upper", 2750), "storey upper already lies at 2750 mm; this sheet says 2900 mm " + enter},
		"raw, build-up unknown":         {[][]byte{fin(1, "ground 0"), raw(2, "upper 2800, floor_build_up: 150")}, nil, is(), "the height of storey upper goes from raw floor to raw floor and only counts once the floor build-up is known; missing for: ground"},
		"raw, build-up known":           {[][]byte{raw(1, "ground 0, floor_build_up: 100"), raw(2, "upper 2800, floor_build_up: 150")}, nil, is("upper", 2850), ""},
		"raw over a known height":       {[][]byte{fin(1, "ground 0", "upper 2800"), raw(2, "upper 2700")}, nil, is("upper", 2800), "storey upper already lies at 2800 mm; the raw height in this sheet does not change it"},
		"raw with all, known heights":   {[][]byte{fin(1, "ground 0", "upper 2800"), raw(2, "ground 0", "upper 2700")}, nil, is("upper", 2800), "storey upper already lies at 2800 mm; the raw height in this sheet does not change it"},
		"a build-up that moves another": {[][]byte{raw(1, "ground 0, floor_build_up: 100", "half 1500, floor_build_up: 100", "attic 5600"), fin(2, "attic 5800, floor_build_up: 100")}, nil, is("half", 1500, "attic", 5800), "the floor build-up of storey attic was not taken over, because a height entered earlier would then move another storey: enter a sheet that also has the ground floor"},
		"ground not at zero":            {[][]byte{fin(1, "ground 100", "upper 2900")}, nil, is("upper", 2800), ""},
	} {
		t.Run(name, func(t *testing.T) {
			store, text := house(t), ""
			for i, s := range c.sheets {
				if text = said(t, store, s, false); i == 0 && c.tape != nil {
					measured(t, store, c.tape...)
				}
			}
			if text != c.said {
				t.Errorf("said %q\nwant %q", text, c.said)
			}
			got := storeyHeights(t, store)
			if !maps.Equal(got, c.want) {
				t.Errorf("%v, want %v", got, c.want)
			}
			said(t, store, c.sheets[len(c.sheets)-1], true)
			if again := storeyHeights(t, store); !maps.Equal(again, got) {
				t.Errorf("entered again: %v, before %v", again, got)
			}
		})
	}
}

// A stated height keeps its source.
func TestStatedHeightOfAStoreyAlone(t *testing.T) {
	store := house(t)
	apply(t, store, boxes("A", "a", "2026-03-02", "finished", "ground 0"), false)
	apply(t, store, boxes("B", "a", "2026-03-03", "finished", "upper 2800, stated: [elevation]"), false)
	if rows := content(t, store)["observations/drawing-b-a.jsonl"]; !strings.Contains(rows, `"level_transfer", "from": "s-ground", "to": "s-upper", "value": 2800, "datum": "finished", "sigma": 20`) || !strings.Contains(rows, `"source": "statement"`) {
		t.Error(rows)
	}
}

// Two sheets that each draw one upper storey under another id: the second is taken, but said.
func TestTheSameStoreyAloneInTwoSheets(t *testing.T) {
	store := house(t)
	apply(t, store, boxes("A", "a", "2026-03-02", "finished", "ground 0"), false)
	apply(t, store, boxes("B", "a", "2026-03-03", "finished", "upper 2800"), false)
	var texts []string
	for _, r := range apply(t, store, boxes("C", "a", "2026-03-04", "finished", "og 2800"), false).Remarks {
		texts = append(texts, r.In("en"))
	}
	if !slices.Contains(texts, "the storeys upper and og lie at the same height") {
		t.Errorf("%q", texts)
	}
}

// A sheet that is entered again is compared with the building as it was, with the sheet as it was.
func TestSheetsEnteredAgain(t *testing.T) {
	a := func(storeys ...string) []byte { return boxes("A", "a", "2026-01-01", "finished", storeys...) }
	b := func(storeys ...string) []byte { return boxes("B", "a", "2026-02-01", "finished", storeys...) }
	for name, c := range map[string]struct {
		sheets [][]byte
		again  []byte
		want   map[string]float64
		said   string
	}{
		"unchanged, one storey is averaged": {[][]byte{a("ground 0", "half 1400", "upper 2800", "attic 5600"), b("ground 0", "upper 2900")}, a("ground 0", "half 1400", "upper 2800", "attic 5600"),
			map[string]float64{"ground": 0, "half": 1433, "upper": 2867, "attic": 5667},
			"storey half lies at 1433 mm, although this sheet says 1400 mm: other values count as well; storey upper lies at 2867 mm, although this sheet says 2800 mm: other values count as well; storey attic lies at 5667 mm, although this sheet says 5600 mm: other values count as well"},
		"unchanged, the attic is averaged": {[][]byte{a("ground 0", "upper 2800", "attic 5600"), b("ground 0", "attic 5700")}, a("ground 0", "upper 2800", "attic 5600"),
			map[string]float64{"ground": 0, "upper": 2833, "attic": 5667},
			"storey upper lies at 2833 mm, although this sheet says 2800 mm: other values count as well; storey attic lies at 5667 mm, although this sheet says 5600 mm: other values count as well"},
		"unchanged, an older one came after it": {[][]byte{b("ground 0", "half 1400", "upper 2800"), a("ground 0", "upper 2900")}, b("ground 0", "half 1400", "upper 2800"),
			map[string]float64{"ground": 0, "half": 1433, "upper": 2867},
			"storey half lies at 1433 mm, although this sheet says 1400 mm: other values count as well; storey upper lies at 2867 mm, although this sheet says 2800 mm: other values count as well"},
		"without the attic": {[][]byte{a("ground 0", "upper 2800", "attic 5600")}, a("ground 0", "upper 2800"),
			map[string]float64{"ground": 0, "upper": 2800}, "storey attic has no known height any more; before it lay at 5600 mm"},
		"the later one without a storey": {[][]byte{a("ground 0", "upper 2800", "attic 5600"), b("ground 0", "upper 2900", "attic 5700")}, b("ground 0", "attic 5700"),
			map[string]float64{"ground": 0, "upper": 2833, "attic": 5667},
			"storey upper lies at 2833 mm now, before at 2900 mm; storey attic lies at 5667 mm, although this sheet says 5700 mm: other values count as well; storey attic lies at 5667 mm now, before at 5700 mm"},
		"corrected": {[][]byte{a("ground 0", "upper 2800")}, a("ground 0", "upper 2900"),
			map[string]float64{"ground": 0, "upper": 2900}, "storey upper lies at 2900 mm now, before at 2800 mm"},
		"alone, then an older one": {[][]byte{a("ground 0"), boxes("C", "a", "2026-03-01", "finished", "upper 2800"), b("ground 0", "upper 2900")}, boxes("C", "a", "2026-03-01", "finished", "upper 2800"),
			map[string]float64{"ground": 0, "upper": 2800}, ""},
		"alone and corrected": {[][]byte{a("ground 0"), b("upper 2800")}, b("upper 2900"),
			map[string]float64{"ground": 0, "upper": 2900}, "storey upper lies at 2900 mm now, before at 2800 mm"},
		"another build-up, raw": {[][]byte{boxes("A", "a", "2026-01-01", "raw", "ground 0, floor_build_up: 100"), boxes("B", "a", "2026-02-01", "raw", "upper 2800, floor_build_up: 100")}, boxes("B", "a", "2026-02-01", "raw", "upper 2800, floor_build_up: 150"),
			map[string]float64{"ground": 0, "upper": 2850}, "storey upper lies at 2850 mm now, before at 2800 mm"},
		"another build-up and height": {[][]byte{a("ground 0"), b("upper 2800, floor_build_up: 100")}, b("upper 2900, floor_build_up: 150"),
			map[string]float64{"ground": 0, "upper": 2900}, "storey upper lies at 2900 mm now, before at 2800 mm"},
		"alone and corrected beside an older one": {[][]byte{a("ground 0"), b("upper 2800"), boxes("C", "a", "2026-01-15", "finished", "ground 0", "half 1400", "upper 2800")}, b("upper 2900"),
			map[string]float64{"ground": 0, "half": 1433, "upper": 2867},
			"storey half lies at 1433 mm now, before at 1400 mm; storey upper lies at 2867 mm, although this sheet says 2900 mm: other values count as well; storey upper lies at 2867 mm now, before at 2800 mm"},
		"corrected with its build-up": {[][]byte{a("ground 0"), b("upper 2800, floor_build_up: 100")}, b("upper 2900, floor_build_up: 100"),
			map[string]float64{"ground": 0, "upper": 2900}, "storey upper lies at 2900 mm now, before at 2800 mm"},
	} {
		t.Run(name, func(t *testing.T) {
			store := house(t)
			for _, s := range c.sheets {
				apply(t, store, s, false)
			}
			if text := said(t, store, c.again, true); text != c.said {
				t.Errorf("said %q\nwant %q", text, c.said)
			}
			if got := storeyHeights(t, store); !maps.Equal(got, c.want) {
				t.Errorf("%v, want %v", got, c.want)
			}
			for _, up := range []string{"100", "150"} {
				rows := content(t, store)["observations/drawing-b-a.jsonl"]
				if in := strings.Contains(string(c.again), "floor_build_up: "+up); in != strings.Contains(rows, `"param": "floor_build_up", "value": `+up) {
					t.Errorf("build-up of %s mm in the sheet: %v\n%s", up, in, rows)
				}
			}
		})
	}
}

// Whatever order sheets come in: one without the ground floor moves nothing that has a height, the same sheet again
// changes nothing, the latest one with all storeys counts alone, and what moves besides is said.
func TestSheetsInAnyOrderMoveNoStoreySilently(t *testing.T) {
	names := []string{"cellar", "ground", "half", "upper", "attic"}
	usual := map[string]int{"cellar": -2600, "ground": 0, "half": 1400, "upper": 2800, "attic": 5600}
	for _, seed := range []uint64{0, 1, 2, 3, 4, 5, 6, 7, 19} {
		r := rand.New(rand.NewPCG(seed, 160))
		store := house(t)
		apply(t, store, boxes("S0", "a", "2026-01-01", "finished", "ground 0, floor_build_up: 100"), false)
		var sheets [][]byte
		plain := seed%2 == 0 // no raw heights and no build-ups, so that nothing may move at all when a sheet comes again
		there, taped, history := map[string]bool{"ground": true}, false, []string{}
		for n := 1; n <= 5; n++ {
			var storeys []string
			listed := map[string]int{}
			for _, name := range names {
				if r.IntN(2) == 0 && !(n == 5 && there[name]) {
					continue
				}
				listed[name] = usual[name]
				if name != "ground" {
					listed[name] += []int{0, 0, 50, 100, -100}[r.IntN(5)]
				}
				text := fmt.Sprintf("%s %d", name, listed[name])
				if r.IntN(2) == 0 && !plain {
					text += ", floor_build_up: 100"
				}
				storeys = append(storeys, text)
			}
			if len(storeys) == 0 {
				continue
			}
			month, kind := 1+r.IntN(9), "finished"
			if n == 5 {
				month = 12
			} else if r.IntN(4) == 0 && !plain {
				kind = "raw"
			}
			sheet := boxes(fmt.Sprintf("S%d", n), "a", fmt.Sprintf("2026-%02d-02", month), kind, storeys...)
			before := storeyHeights(t, store)
			text := said(t, store, sheet, false)
			after := storeyHeights(t, store)
			history = append(history, fmt.Sprintf("%d %s %v: %v %q", month, kind, storeys, after, text))
			_, whole := listed["ground"]
			for name, at := range before {
				now, known := after[name]
				if known && math.Abs(now-at) <= 1 {
					continue
				}
				if _, named := listed[name]; !whole {
					t.Errorf("seed %d: %s moved from %v to %v by a sheet without the ground floor\n%s", seed, name, at, now, strings.Join(history, "\n"))
				} else if (!named || !known) && !strings.Contains(text, "storey "+name+" ") {
					t.Errorf("seed %d: %s moved from %v to %v without a word\n%s", seed, name, at, now, strings.Join(history, "\n"))
				}
			}
			for name, at := range listed {
				there[name] = true
				if now, known := after[name]; !(known && math.Abs(now-float64(at)) <= 1) && !strings.Contains(text, "storey "+name+" ") {
					t.Errorf("seed %d: %s lies at %v (%v), the sheet says %d, and nothing is said\n%s", seed, name, now, known, at, strings.Join(history, "\n"))
				}
			}
			if n == 5 && whole && !taped {
				for name, at := range listed {
					if after[name] != float64(at) {
						t.Errorf("seed %d: %s lies at %v, the latest sheet with all storeys says %d\n%s", seed, name, after[name], at, strings.Join(history, "\n"))
					}
				}
			}
			sheets = append(sheets, sheet)
			earlier := sheets
			if n < 5 {
				earlier = nil
			}
			for k, sheet := range append([][]byte{sheet}, earlier...) {
				before := storeyHeights(t, store)
				text := said(t, store, sheet, true)
				again := storeyHeights(t, store)
				for name, at := range before {
					now, known := again[name]
					if known && math.Abs(now-at) <= 1 {
						continue
					}
					if k == 0 || plain {
						t.Errorf("seed %d: sheet %d again: %s from %v to %v\n%s", seed, k, name, at, now, strings.Join(history, "\n"))
					} else if !strings.Contains(text, fmt.Sprintf("storey %s lies at %v mm now", name, now)) && !strings.Contains(text, "storey "+name+" has no known height any more") {
						t.Errorf("seed %d: sheet %d again: %s from %v to %v without a word: %q\n%s", seed, k, name, at, now, text, strings.Join(history, "\n"))
					}
				}
			}
			if n == 2 && there["upper"] && r.IntN(3) == 0 {
				measured(t, store, `"kind": "level_transfer", "from": "s-ground", "to": "s-upper", "value": 2770`)
				taped = true
			}
		}
	}
}
