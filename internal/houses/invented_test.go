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
}{
	{243, "rooms empty", regexp.MustCompile(`^piece .* e-dormer stands in r-attic`), func(d Design, f finding) bool { return d.Dormer != "shed" && d.atDormer(f) }},
	{243, "windows free", regexp.MustCompile(`^piece .* e-dormer stands in op-attic`), func(d Design, f finding) bool { return d.Dormer != "shed" && d.atDormer(f) }},
	{243, "walls alone", regexp.MustCompile(`^piece .* e-dormer stands in front of wall w-attic`), func(d Design, f finding) bool { return d.Dormer != "shed" && d.atDormer(f) }},
	{248, "nothing twice", regexp.MustCompile(`^wall (\S+) and wall (\S+) `), func(d Design, f finding) bool {
		if f.part[1] != f.part[2] { // parts of one wall, as it is cut at the edge of a roof
			return false
		}
		return d.atDormer(f) && f.size < litres(d.Wall, d.DormerTo-d.DormerFrom+2*d.DormerVerge, d.Height) ||
			d.atWing(f) && strings.HasPrefix(f.part[1], "w-1-") && f.size < litres(d.Wall, d.Verge+d.Overhang, d.Height+d.WingRaise+1000)
	}},
	{248, "nothing twice", regexp.MustCompile(`^wall w-1-\d+ and roof e-wing`), func(d Design, f finding) bool {
		return d.atWing(f) && f.size < litres(d.Wall, d.Verge+d.Overhang, 2*d.Thick)
	}},
	{248, "nothing twice", regexp.MustCompile(`^ceiling of r-attic`), func(d Design, f finding) bool {
		return d.atDormer(f) && f.size < float64(d.DormerTo-d.DormerFrom+2*d.DormerVerge)*float64(d.Depth)/2e6
	}},
	{248, "windows free", regexp.MustCompile(`^wall .* op-attic`), func(d Design, f finding) bool { return d.DormerSetback > 0 && d.atDormer(f) }},
	{256, "nothing twice", regexp.MustCompile(`^wall \S+ and piece .* e-roof`), func(d Design, f finding) bool { return d.WingRoof == "gable" && d.atWing(f) && f.size < 100 }},
	{249, "walls alone", regexp.MustCompile(`^piece .* e-roof stands in front of wall w-[^1]`), func(d Design, _ finding) bool {
		return d.WingWidth != 0 && slices.ContainsFunc(slices.Collect(maps.Keys(d.Walls)), d.besideWing)
	}},
	{249, "windows free", regexp.MustCompile(`^piece .* e-dormer stands in op-attic`), func(d Design, f finding) bool { return d.openFront() && d.atDormer(f) }},
	{249, "dormer closed", regexp.MustCompile(``), func(d Design, f finding) bool { return d.openFront() && d.atDormer(f) }},
}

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

// litres of a box, a step of the grid of NothingTwice wider and longer: so much more it may count.
func litres(wide, long, high int) float64 {
	return float64((wide+80)*(long+80)*high) / 1e6
}

const beside = 50 // of a piece of a roof, or of the grid that a rule looks at

func (d Design) atDormer(f finding) bool {
	return d.Dormer != "" && f.x >= float64(d.DormerFrom-d.DormerVerge-beside) && f.x <= float64(d.DormerTo+d.DormerVerge+beside) && f.y < float64(d.Depth)/2
}

func (d Design) atWing(f finding) bool {
	return d.WingWidth != 0 && f.x >= float64(d.Width-d.Wall-beside)
}

// bay reports whether the front of a dormer stands in front of the other walls of the attic.
func (d Design) bay() bool { return d.Dormer != "" && d.DormerSetback < d.Setback }

// openFront reports whether a wall in the front of the attic is missing or too low, beside the dormer or below it.
func (d Design) openFront() bool {
	front := []string{"2"}
	if d.bay() {
		front = []string{"1", "2", "3", "4", "5"}
	} else if d.Split != 0 {
		front = []string{"1", "5"}
	}
	return slices.ContainsFunc(front, func(n string) bool { return d.Walls["w-attic-"+n] != "" })
}

// besideWing reports whether this is the right wall of an upper storey.
func (d Design) besideWing(id string) bool {
	n := "3"
	if d.Split != 0 || strings.HasPrefix(id, "w-attic-") && d.bay() {
		n = "6"
	}
	return !strings.HasPrefix(id, "w-1-") && strings.HasSuffix(id, "-"+n)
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
	{"gable dormer", func(d *Design) { attic(d); d.Dormer = "gable" }, "rooms empty", 243},
	{"wall below a dormer", func(d *Design) { attic(d); d.Dormer = "shed" }, "nothing twice", 248},
	{"wall in front of the window of a dormer", func(d *Design) {
		attic(d)
		d.Dormer, d.Setback, d.DormerSetback, d.DormerOverhang = "shed", 500, 500, 500
	}, "windows free", 248},
	{"wing below the overhang of the house", func(d *Design) { d.Storeys, d.WingWidth, d.WingDepth, d.Verge = 2, 3000, 4000, 500 }, "nothing twice", 248},
	{"no wall beside a dormer", func(d *Design) {
		attic(d)
		d.Dormer, d.Setback, d.DormerVerge, d.Walls = "shed", 1000, 150, map[string]string{"w-attic-1": "removed"}
	}, "dormer closed", 249},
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
	}, "nothing twice", 256},
	{"no wall between two roofs", func(d *Design) {
		d.Storeys, d.WingWidth, d.WingDepth, d.Roof, d.Pitch, d.Overhang = 2, 3000, 5000, "hip", 40, 800
		d.Attic, d.Knee, d.Walls = true, 400, map[string]string{"w-attic-3": "low"}
	}, "walls alone", 249},
	{"a wall planned far from a closed dormer", func(d *Design) {
		attic(d)
		d.Dormer, d.DormerOverhang, d.DormerVerge, d.Walls = "shed", 300, 150, map[string]string{"w-1-4": "planned"}
	}, "closed", 0},
	{"wall below a dormer too low", func(d *Design) {
		attic(d)
		d.Dormer, d.DormerOverhang, d.Walls = "shed", 150, map[string]string{"w-attic-2": "low"}
	}, "dormer closed", 249},
}

// attic puts one below a gable, with room for a dormer from 2500 to 5500.
func attic(d *Design) {
	d.Roof, d.Pitch, d.Overhang = "gable", 45, 500
	d.Attic, d.Knee, d.DormerFrom, d.DormerTo = true, 400, 2500, 5500
}

// findings are the lines of every rule that does not hold.
func findings(t *testing.T, d Design) map[string][]string {
	t.Helper()
	_, r := Fresh(t, d.Build(t))
	found := map[string][]string{}
	for _, s := range r.Report.Skipped {
		found["nothing left out"] = append(found["nothing left out"], s.ID+": "+s.Rule)
	}
	for _, rule := range Rules {
		if lines := rule.Check(d, r.Geometry); len(lines) > 0 {
			found[rule.Name] = lines
		}
	}
	_, again := Fresh(t, d.Build(t))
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
