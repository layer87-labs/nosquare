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
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/geometry"
)

var (
	many   = flag.Int("houses", 24, "how many invented houses to look at")
	first  = flag.Uint64("first", 0, "number of the first one")
	one    = flag.Uint64("seed", 0, "look only at the invented house with this number")
	report = flag.String("findings", "", "write every finding into this new file, also what is known, and do not fail")
	write  = flag.String("write", "", "write the files of that house into this new directory")
)

// known are mistakes that nobody has corrected yet: findings of this rule that read like this, in such a house. They are
// logged and do not fail; everything else about the house still counts. Each needs an issue, and a house in named that
// shows it.
var known = []struct {
	issue int
	rule  string
	line  *regexp.Regexp
	when  func(Design) bool
}{
	{243, "rooms empty", regexp.MustCompile(`^piece .* e-dormer`), func(d Design) bool { return d.Dormer != "" }},
	{243, "windows free", regexp.MustCompile(`^piece .* e-dormer`), func(d Design) bool { return d.Dormer != "" }},
	{243, "walls alone", regexp.MustCompile(`^piece .* e-dormer`), func(d Design) bool { return d.Dormer == "hip" }},
	{248, "nothing twice", regexp.MustCompile(`^wall \S+ and (wall|roof e-wing)|^ceiling`), func(d Design) bool { return d.Dormer != "" || d.WingWidth != 0 }},
	{248, "windows free", regexp.MustCompile(`^wall .* op-attic`), func(d Design) bool { return d.DormerSetback > 0 }},
	{256, "nothing twice", regexp.MustCompile(`^wall \S+ and piece .* e-roof`), func(d Design) bool { return d.WingRoof == "gable" }},
	{249, "walls alone", regexp.MustCompile(`^piece`), func(d Design) bool { return !d.Complete() }},
	{249, "dormer closed", regexp.MustCompile(``), func(d Design) bool { return !d.Complete() }},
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
		if k.rule == rule && k.line.MatchString(line) && k.when(d) {
			return k.issue
		}
	}
	return 0
}

// unknown are the findings without an issue. The others are logged.
func unknown(t *testing.T, d Design, found map[string][]string) map[string][]string {
	t.Helper()
	left := map[string][]string{}
	for rule, lines := range found {
		for _, line := range lines {
			if issue := issueOf(d, rule, line); issue != 0 {
				t.Logf("known, #%d, %s: %s", issue, rule, line)
			} else {
				left[rule] = append(left[rule], line)
			}
		}
	}
	return left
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
	for i := range count {
		seed := from + uint64(i)
		t.Run(fmt.Sprint("seed ", seed), func(t *testing.T) {
			t.Parallel()
			d := Invent(seed)
			left := unknown(t, d, findings(t, d))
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
	if err := os.WriteFile(*report, []byte(strings.Join(lines, "")), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestHousesThatFoundAMistake(t *testing.T) {
	shown := map[int]bool{}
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
			for rule, lines := range unknown(t, d, found) {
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
