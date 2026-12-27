package houses

import (
	"bytes"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/geometry"
)

const usually = 24 // houses in every pull request

var (
	many   = flag.Int("houses", usually, "how many invented houses to look at")
	first  = flag.Uint64("first", 0, "number of the first one")
	one    = flag.Uint64("seed", 0, "look only at the invented house with this number")
	report = flag.String("findings", "", "write every finding into this new file, also what is known, and do not fail")
	update = flag.Bool("update", false, "write testdata/known.txt again")
	write  = flag.String("write", "", "write the files of that house into this new directory")
)

// known are mistakes that nobody has corrected yet, as narrow as possible: this rule, a line that reads like this, at the
// place and not bigger than the mistake explains. They are logged and do not fail; everything else about the house still
// counts. Each needs an issue, and a house in named that shows it. testdata/known.txt has every one of them for the houses
// of a pull request, so that a new mistake cannot hide behind an old one there.
var known = []struct {
	issue int
	rule  string
	line  *regexp.Regexp
	when  func(Design, finding) bool
}{}

// finding is a line that a rule gives: its place, its size in litres or m², and what the parentheses of a pattern found.
type finding struct {
	line string
	x, y float64
	size float64
	part []string
}

var (
	place = regexp.MustCompile(` (?:at|near) x (-?\d+), y (-?\d+)`)
	size  = regexp.MustCompile(` ([\d.]+) (?:litres|m²)`)
)

func newFinding(line string) finding {
	f := finding{line: line}
	if m := place.FindStringSubmatch(line); m != nil {
		f.x, _ = strconv.ParseFloat(m[1], 64)
		f.y, _ = strconv.ParseFloat(m[2], 64)
	}
	if m := size.FindStringSubmatch(line); m != nil {
		f.size, _ = strconv.ParseFloat(m[1], 64)
	}
	return f
}

// named are houses that once found a mistake, made as simple as possible. They stay here for good. issue is 0 as soon as
// the mistake is corrected.
var named = []struct {
	name  string
	house func(*Design)
	rule  string
	issue int
}{
	{"window edges measured in front of the wall", func(d *Design) { d.Jambs = 20 }, "measures kept", 0},
	{"window edges measured behind the wall", func(d *Design) { d.Jambs = -20 }, "measures kept", 0},
	{"dormer with an overhang", func(d *Design) {
		attic(d)
		d.Dormer, d.Setback, d.DormerSetback, d.DormerOverhang = "shed", 500, 500, 150
	}, "windows free", 0},
	{"gable dormer", func(d *Design) { attic(d); d.Dormer = "gable" }, "rooms empty", 0},
	{"wall below a dormer", func(d *Design) { attic(d); d.Dormer = "shed" }, "nothing twice", 0},
	{"wall in front of the window of a dormer", func(d *Design) {
		attic(d)
		d.Dormer, d.Setback, d.DormerSetback, d.DormerOverhang = "shed", 500, 500, 500
	}, "windows free", 0},
	{"wing below the overhang of the house", func(d *Design) { d.Storeys, d.WingWidth, d.WingDepth, d.Verge = 2, 3000, 4000, 500 }, "nothing twice", 0},
	{"no wall beside a dormer", func(d *Design) {
		attic(d)
		d.Dormer, d.Setback, d.DormerVerge, d.Walls = "shed", 1000, 150, map[string]string{"w-attic-1": "removed"}
	}, "dormer closed", 0},
	{"wing beside a house with a dormer flush with its front", func(d *Design) {
		d.Depth, d.Storeys, d.WingWidth, d.WingDepth, d.Roof, d.Pitch = 10300, 2, 3250, 8480, "gable", 29
		d.Attic, d.Knee, d.Setback, d.Dormer, d.DormerFrom, d.DormerTo = true, 710, 1500, "shed", 4660, 6990
	}, "rooms empty", 0},
	{"narrow wing in the middle of a long wall", func(d *Design) {
		d.Depth, d.Storeys, d.Roof, d.Pitch, d.Verge, d.Attic, d.Knee = 10000, 2, "gable", 40, 500, true, 1000
		d.WingWidth, d.WingDepth, d.WingFrom, d.WingRoof = 5000, 2000, 4000, "gable"
	}, "walls alone", 0},
	{"two gables with a step", func(d *Design) {
		d.Storeys, d.Roof, d.Pitch, d.Verge = 2, "gable", 40, 200
		d.WingWidth, d.WingDepth, d.WingRoof = 4000, 7000, "gable"
	}, "walls alone", 0},
	{"gable wing below a hip", func(d *Design) {
		d.Storeys, d.Roof, d.Pitch, d.Attic, d.Knee = 2, "hip", 47, true, 320
		d.WingWidth, d.WingDepth, d.WingRoof = 3170, 2580, "gable"
	}, "nothing twice", 0},
	{"no wall between two roofs", func(d *Design) {
		d.Storeys, d.WingWidth, d.WingDepth, d.Roof, d.Pitch, d.Overhang = 2, 3000, 5000, "hip", 40, 800
		d.Attic, d.Knee, d.Walls = true, 400, map[string]string{"w-attic-3": "low"}
	}, "walls alone", 0},
	{"a wall planned far from a closed dormer", func(d *Design) {
		attic(d)
		d.Dormer, d.DormerOverhang, d.DormerVerge, d.Walls = "shed", 300, 150, map[string]string{"w-1-4": "planned"}
	}, "closed", 0},
	{"lean-to that ends in the wall", func(d *Design) { d.Storeys, d.Lean, d.LeanInto, d.LeanAt = 2, 3000, 100, 2600 }, "as without", 0},
	{"lean-to that ends at the back of the wall, above the upper floor", func(d *Design) {
		attic(d)
		d.Lean, d.LeanInto, d.LeanAt = 3000, 300, 2500
	}, "as without", 0},
	{"planned lean-to that ends in the wall", func(d *Design) { d.Storeys, d.Lean, d.LeanInto, d.LeanAt, d.LeanState = 2, 3000, 5, 3300, "planned" }, "as without", 0},
	{"planned roof below the one that is there", func(d *Design) { attic(d); d.Dormer, d.Over, d.OverAt = "shed", "planned", 5200 }, "as without", 0},
	{"roof that is gone, over the one that is there", func(d *Design) { attic(d); d.Dormer, d.Over, d.OverAt = "shed", "removed", 9000 }, "as without", 0},
	{"roof that is gone, below the edge of the one that is there", func(d *Design) {
		attic(d)
		d.Verge, d.Lean, d.LeanInto, d.LeanAt, d.LeanState = 500, 2300, 200, 2300, "removed"
		d.Walls = map[string]string{"w-attic-1": "planned"}
	}, "as without", 0},
	{"planned roof through a dormer", func(d *Design) {
		attic(d)
		d.Dormer, d.DormerOverhang, d.Over, d.OverAt = "shed", 600, "planned", 4500
	}, "as without", 0},
	{"side of a dormer that ends inside the roof below it", func(d *Design) {
		attic(d)
		d.Wall, d.Pitch, d.Thick, d.Knee, d.Setback = 220, 43, 210, 420, 1000
		d.Dormer, d.DormerFrom, d.DormerTo, d.DormerVerge, d.Walls = "shed", 1330, 4160, 150, map[string]string{"w-attic-2": "low"}
	}, "dormer closed", 0},
	{"ridge of a dormer in the grid of the rule", func(d *Design) {
		attic(d)
		d.Wall, d.Pitch, d.Thick, d.Knee, d.Dormer, d.DormerFrom, d.DormerTo = 320, 37, 210, 750, "gable", 3030, 5490
	}, "nothing twice", 0},
	{"strip of wall below the front edge of a dormer", func(d *Design) {
		attic(d)
		d.Width, d.Wall, d.Pitch, d.Overhang, d.Knee, d.Setback = 9750, 370, 33, 0, 710, 1000
		d.Dormer, d.DormerFrom, d.DormerTo, d.DormerSetback, d.DormerOverhang = "shed", 4840, 8230, 500, 150
	}, "windows free", 0},
	{"strip of wall between the ridge of a dormer and a window", func(d *Design) {
		attic(d)
		d.Wall, d.Storeys, d.Split, d.WingWidth, d.WingDepth, d.Window = 370, 2, 6190, 3330, 1930, 1010
		d.Pitch, d.Thick, d.Overhang, d.Knee, d.Setback = 51, 150, 0, 510, 500
		d.Dormer, d.DormerFrom, d.DormerTo, d.DormerSetback, d.DormerOverhang = "gable", 2820, 4680, 500, 300
	}, "windows free", 0},
	{"strip of wall in thinner walls", func(d *Design) {
		attic(d)
		d.Wall, d.Pitch, d.Overhang, d.Knee, d.Setback = 220, 44, 0, 410, 1000
		d.Dormer, d.DormerFrom, d.DormerTo, d.DormerSetback, d.DormerOverhang = "shed", 2530, 5330, 500, 300
	}, "windows free", 0},
	{"piece at the side of a dormer with a low wall", func(d *Design) {
		attic(d)
		d.Wall, d.Pitch, d.Thick, d.Overhang, d.Knee, d.Setback, d.Walls = 210, 39, 160, 0, 720, 1000, map[string]string{"w-attic-4": "low"}
		d.Dormer, d.DormerFrom, d.DormerTo, d.DormerSetback, d.DormerOverhang, d.DormerVerge = "gable", 1580, 4950, 500, 150, 150
	}, "walls alone", 0},
	{"wall in front of the eaves, below a planned roof", func(d *Design) {
		d.Depth, d.Storeys, d.WingWidth, d.WingDepth, d.Jambs, d.Roof, d.Pitch = 7650, 2, 2580, 7650, 30, "shed", 10
		d.Over, d.OverAt = "planned", 8310
	}, "as without", 0},
	{"sheet in front of the windows of a house with a planned roof", func(d *Design) {
		d.Width, d.Depth, d.Wall, d.Storeys, d.Height, d.Split = 8200, 10490, 230, 3, 3030, 4790
		d.Window, d.Sill, d.Jambs, d.Roof, d.Pitch, d.Thick, d.Overhang, d.Verge = 740, 500, -20, "gable", 33, 260, 200, 500
		d.Over, d.OverAt = "planned", 2520
	}, "no sheets", 0},
	{"no side wall below a dormer that hangs over at the side", func(d *Design) {
		attic(d)
		d.Overhang, d.Setback, d.Dormer, d.DormerOverhang, d.DormerVerge = 0, 1000, "shed", 150, 300
		d.Walls = map[string]string{"w-attic-2": "planned"}
	}, "dormer closed", 0},
	{"no side wall below a dormer that ends at its front", func(d *Design) {
		attic(d)
		d.Overhang, d.Setback, d.Dormer, d.DormerVerge, d.Walls = 0, 500, "shed", 300, map[string]string{"w-attic-4": "planned"}
	}, "dormer closed", 0},
	{"gable dormer above rooms that end below it", func(d *Design) {
		attic(d)
		d.Depth, d.Low, d.Dormer = 9000, true, "gable"
	}, "dormer closed", 0},
	{"inner wall below a dormer, between rooms that end below it", func(d *Design) {
		attic(d)
		d.Split, d.Knee, d.Low, d.Dormer, d.DormerVerge = 4000, 900, true, "shed", 300
	}, "dormer closed", 0},
	{"planned front of a dormer, an inner wall behind it", func(d *Design) {
		attic(d)
		d.Setback, d.DormerSetback, d.Split, d.Low, d.Dormer = 500, 500, 4000, true, "shed"
		d.Walls = map[string]string{"w-attic-1": "planned"}
	}, "dormer closed", 0},
	{"dormer that ends short of the main roof", func(d *Design) { oddDormer(d, "short") }, "dormer closed", 0},
	{"dormer in steps", func(d *Design) { oddDormer(d, "steps") }, "dormer closed", 0},
	{"dormer in steps, open up to the roof", func(d *Design) { oddDormer(d, "steps"); d.Low = false }, "rooms empty", 0},
	{"dormer that is steeper at the back, above an inner wall", func(d *Design) { oddDormer(d, "bent"); d.Split = 3000 }, "dormer closed", 0},
	{"dormer that is narrower at the back", func(d *Design) { oddDormer(d, "narrow") }, "dormer closed", 0},
	{"dormer with a higher part in its middle", func(d *Design) { oddDormer(d, "tower"); d.Low = false }, "windows free", 0},
	{"crack of 0.05 mm between a floor and the wall on it", func(d *Design) { *d = Invent(8700945) }, "closed", 0},
	{"two pieces in the corner of a dormer", func(d *Design) { *d = Invent(700735) }, "nothing twice", 0},
	{"side of a dormer that only just lies in an inner wall", func(d *Design) {
		attic(d)
		d.Split, d.Dormer, d.DormerFrom, d.DormerTo, d.DormerVerge = 4480, "shed", 1840, 4140, 300
	}, "dormer closed", 0},
	{"shed dormer above rooms that end below it, its front in the wall", func(d *Design) {
		attic(d)
		d.Pitch, d.Knee, d.Low, d.Dormer, d.DormerOverhang = 38, 900, true, "shed", -250
	}, "dormer closed", 0},
	{"tower in a flat roof that nobody has cut out", func(d *Design) { d.Storeys, d.Height, d.Through = 2, 3200, 800 }, "as without", 0},
	{"wall below a dormer too low", func(d *Design) {
		attic(d)
		d.Dormer, d.DormerOverhang, d.Walls = "shed", 150, map[string]string{"w-attic-2": "low"}
	}, "dormer closed", 0},
}

// attic puts one below a gable, with room for a dormer from 2500 to 5500.
func attic(d *Design) {
	d.Roof, d.Pitch, d.Overhang = "gable", 45, 500
	d.Attic, d.Knee, d.DormerFrom, d.DormerTo = true, 400, 2500, 5500
}

// oddDormer is one above low rooms, on a wide house.
func oddDormer(d *Design, shape string) {
	attic(d)
	d.Width, d.Depth, d.Knee, d.Low = 10000, 10000, 700, true
	d.Dormer, d.DormerShape, d.DormerFrom, d.DormerTo = "shed", shape, 2000, 4600
}

// findings are the lines of every rule that does not hold.
func findings(t *testing.T, d Design) map[string][]string {
	t.Helper()
	files, err := d.Files()
	if err != nil {
		t.Fatal(err)
	}
	r, err := compute(files)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string][]string{}
	said := d.Through == 0
	for _, s := range r.Report.Skipped {
		if line := s.ID + ": " + s.Rule; line == "e-low: roof_through_storey" && d.Through != 0 {
			said = true
		} else {
			found["nothing left out"] = append(found["nothing left out"], line)
		}
	}
	if !said {
		found["nothing left out"] = append(found["nothing left out"], "e-low goes through a storey, and nothing says so")
	}
	for _, rule := range Rules {
		if lines := rule.Check(d, r.Geometry); len(lines) > 0 {
			found[rule.Name] = lines
		}
	}
	again, err := compute(files)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(written(t, r), written(t, again)) {
		found["same bytes"] = []string{"the same files gave another geometry.json"}
	}
	return found
}

func written(t *testing.T, r *geometry.Result) []byte {
	t.Helper()
	data, err := canon.JSON(r.Geometry)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// issueOf is the number under which a finding is known, or 0.
func issueOf(d Design, rule, line string) int {
	for _, k := range known {
		if k.rule != rule {
			continue
		}
		if f := newFinding(line); k.line.MatchString(line) {
			if f.part = k.line.FindStringSubmatch(line); k.when(d, f) {
				return k.issue
			}
		}
	}
	return 0
}

// unknown are the findings without an issue. The others are logged and counted.
func (l *ledger) unknown(t *testing.T, house string, d Design, found map[string][]string) map[string][]string {
	t.Helper()
	left := map[string][]string{}
	for rule, lines := range found {
		for _, line := range lines {
			if issue := issueOf(d, rule, line); issue != 0 {
				t.Logf("known, #%d, %s: %s", issue, rule, line)
				l.add(house, issue, rule, line)
			} else {
				left[rule] = append(left[rule], line)
			}
		}
	}
	return left
}

// ledger adds up what is known, for each house, issue and pair of parts.
type ledger struct {
	sync.Mutex
	rows map[string]amount
}

type amount struct {
	count int
	size  float64
}

const (
	knownFile = "testdata/known.txt"
	knownHead = "# Findings with an issue in the houses of a pull request: house, issue, rule, what, how many, litres or m² in all.\n" +
		"# Written by: go test ./internal/houses -run Houses -update\n"
)

func (l *ledger) add(house string, issue int, rule, line string) {
	what := place.Split(size.ReplaceAllString(line, ""), 2)[0]
	key := fmt.Sprintf("%s | #%d | %s | %s", house, issue, rule, strings.TrimSuffix(what, " share"))
	l.Lock()
	defer l.Unlock()
	a := l.rows[key]
	l.rows[key] = amount{a.count + 1, a.size + newFinding(line).size}
}

// compare looks that the houses have what the file says and nothing else; mine are the lines of the file about them.
func (l *ledger) compare(t *testing.T, mine func(house string) bool) {
	t.Helper()
	data, err := os.ReadFile(knownFile)
	if err != nil && !*update {
		t.Fatal(err)
	}
	stored, others := map[string]amount{}, map[string]amount{}
	for line := range strings.Lines(strings.ReplaceAll(string(data), "\r\n", "\n")) {
		if strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(strings.TrimSpace(line), " | ")
		if len(parts) != 6 {
			t.Fatalf("%s: %q", knownFile, line)
		}
		var a amount
		a.count, _ = strconv.Atoi(parts[4])
		a.size, _ = strconv.ParseFloat(parts[5], 64)
		if key := strings.Join(parts[:4], " | "); mine(parts[0]) {
			stored[key] = a
		} else {
			others[key] = a
		}
	}
	if *update {
		maps.Copy(others, l.rows)
		var text strings.Builder
		text.WriteString(knownHead)
		for _, key := range slices.Sorted(maps.Keys(others)) {
			fmt.Fprintf(&text, "%s | %d | %.1f\n", key, others[key].count, others[key].size)
		}
		if err := os.MkdirAll(filepath.Dir(knownFile), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(knownFile, []byte(text.String()), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	for _, key := range slices.Sorted(maps.Keys(l.rows)) {
		is, was := l.rows[key], stored[key]
		if is.count > was.count || is.size > was.size*1.1+2 {
			t.Errorf("%s: %d with %.1f in all, %s has %d with %.1f. It looks like a known mistake, but it is new or worse here", key, is.count, is.size, knownFile, was.count, was.size)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(stored)) {
		if is, was := l.rows[key], stored[key]; is.count < was.count || is.size < was.size*0.9-2 {
			t.Errorf("%s: better than in %s. Good; write it again: go test ./internal/houses -run Houses -update", key, knownFile)
		}
	}
}

// sum says how much is known, by issue.
func (l *ledger) sum() string {
	lines, houses := map[string]int{}, map[string]map[string]bool{}
	for key, a := range l.rows {
		parts := strings.Split(key, " | ")
		if houses[parts[1]] == nil {
			houses[parts[1]] = map[string]bool{}
		}
		lines[parts[1]] += a.count
		houses[parts[1]][parts[0]] = true
	}
	var text []string
	for _, issue := range slices.Sorted(maps.Keys(lines)) {
		text = append(text, fmt.Sprintf("%s %d in %d houses", issue, lines[issue], len(houses[issue])))
	}
	if text == nil {
		return "none"
	}
	return strings.Join(text, ", ")
}

// A few houses for every change, and as many as you like with -houses.
func TestInventedHouses(t *testing.T) {
	from, count := *first, *many
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "seed" {
			from, count = *one, 1
		}
	})
	if *write != "" {
		save(t, Invent(*one), *write)
	}
	if *report != "" {
		listed(t, from, count)
		return
	}
	l := &ledger{rows: map[string]amount{}}
	usual := from == 0 && count == usually
	t.Cleanup(func() { // when the houses, which run beside each other, are through
		fmt.Printf("%d houses, known findings: %s\n", count, l.sum())
		if usual {
			l.compare(t, func(house string) bool { return strings.HasPrefix(house, "seed ") })
		}
	})
	for i := range count {
		seed := from + uint64(i)
		t.Run(fmt.Sprint("seed ", seed), func(t *testing.T) {
			t.Parallel()
			d := Invent(seed)
			left := l.unknown(t, fmt.Sprint("seed ", seed), d, findings(t, d))
			for _, rule := range slices.Sorted(maps.Keys(left)) {
				lines := left[rule]
				t.Errorf("%s:\n  %s\nThe house: %s\nThe simplest one like it: %s\nOnce more: go test ./internal/houses -run InventedHouses -seed %d -v",
					rule, strings.Join(lines[:min(len(lines), 5)], "\n  "), describe(d), describe(simpler(t, d, rule)), seed)
			}
		})
	}
}

// listed is for comparing two versions of the program with the same houses.
func listed(t *testing.T, from uint64, count int) {
	file, err := os.OpenFile(*report, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // never one that is there
	if err != nil {
		t.Fatal(err)
	}
	lines := make([]string, count)
	t.Run("all", func(t *testing.T) {
		for i := range count {
			t.Run(fmt.Sprint("seed ", from+uint64(i)), func(t *testing.T) {
				t.Parallel()
				found := findings(t, Invent(from+uint64(i)))
				for _, rule := range slices.Sorted(maps.Keys(found)) {
					for _, line := range found[rule] {
						lines[i] += fmt.Sprintf("%d, %s: %s\n", from+uint64(i), rule, line)
					}
				}
			})
		}
	})
	if _, err := file.WriteString(strings.Join(lines, "")); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestHousesThatFoundAMistake(t *testing.T) {
	shown := map[int]bool{}
	l := &ledger{rows: map[string]amount{}}
	t.Cleanup(func() {
		if !t.Failed() && !partly() {
			l.compare(t, func(house string) bool { return !strings.HasPrefix(house, "seed ") })
		}
	})
	for _, c := range named {
		shown[c.issue] = true
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			d := Plain()
			c.house(&d)
			found := findings(t, d)
			if c.issue != 0 && found[c.rule] == nil {
				t.Errorf("#%d does not show here any more. If it is corrected, set issue to 0 here and take its lines out of known", c.issue)
			}
			for rule, lines := range l.unknown(t, c.name, d, found) {
				t.Errorf("%s: %s", rule, lines[0])
			}
		})
	}
	for _, k := range known {
		if !shown[k.issue] {
			t.Errorf("no house here shows #%d", k.issue)
		}
	}
}

// partly reports whether -run names only some of the houses.
func partly() bool { return strings.Contains(flag.Lookup("test.run").Value.String(), "/") }

// simpler takes away whatever is not needed for the same finding.
func simpler(t *testing.T, d Design, rule string) Design {
	t.Helper()
	plain := reflect.ValueOf(Plain())
	for changed := true; changed; {
		changed = false
		for i := range plain.NumField() {
			next := d
			field := reflect.ValueOf(&next).Elem().Field(i)
			if reflect.DeepEqual(field.Interface(), plain.Field(i).Interface()) {
				continue
			}
			field.Set(plain.Field(i))
			if next.Possible() && slices.ContainsFunc(findings(t, next)[rule], func(line string) bool { return issueOf(next, rule, line) == 0 }) {
				d, changed = next, true
			}
		}
	}
	return d
}

// describe writes what differs from Plain, ready for the list named.
func describe(d Design) string {
	var parts []string
	is, plain := reflect.ValueOf(d), reflect.ValueOf(Plain())
	for i := range is.NumField() {
		if !reflect.DeepEqual(is.Field(i).Interface(), plain.Field(i).Interface()) {
			parts = append(parts, fmt.Sprintf("d.%s = %#v", is.Type().Field(i).Name, is.Field(i).Interface()))
		}
	}
	return strings.Join(parts, "; ")
}

func save(t *testing.T, d Design, dir string) {
	t.Helper()
	if !filepath.IsAbs(dir) {
		t.Fatal("-write needs the full path of a directory")
	}
	files, err := d.Files()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0o755); err != nil { // never into one that is there
		t.Fatal(err)
	}
	for name, data := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAShortSheetIsFoundUnlessItIsAtAWall(t *testing.T) {
	box := func(x, y, width, depth float64) geometry.Solid {
		ring := func(z float64) []geometry.Point3 {
			return []geometry.Point3{{x, y, z}, {x + width, y, z}, {x + width, y + depth, z}, {x, y + depth, z}}
		}
		return geometry.Solid{Role: "body", Bottom: ring(2000), Top: ring(3000)}
	}
	for y, want := range map[float64]int{200: 0, 500: 1} { // the wall ends at 200
		g := &geometry.Geometry{
			Walls: []*geometry.Wall{{ID: "w-1", State: "existing", Solids: []geometry.Solid{box(0, 0, 3000, 200)}}},
			Roofs: []*geometry.Roof{{ID: "e-dormer", State: "existing", Cheeks: []geometry.Solid{box(1000, y, 5, 100)}}},
		}
		if found := NoSheets(Design{}, g); len(found) != want {
			t.Errorf("a sheet at y %.0f: found %v, want %d", y, found, want)
		}
	}
}
