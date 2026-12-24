package devices

import (
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/layer87-labs/nosquare/fault"
)

func sample(t *testing.T) *List {
	t.Helper()
	files := os.DirFS("testdata/catalogue")
	for _, problem := range check(files, "2026-12-24") {
		t.Error(problem)
	}
	l, err := Read(files)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestFind(t *testing.T) {
	l := sample(t)
	const one, garden = "example-works-sample-one", "example-works-sample-one-garden"
	for text, want := range map[string]string{
		"WLAN access point":       one + " " + garden,
		"WLAN-Zugangspunkte":      one + " " + garden,
		"Access Points":           one + " " + garden,
		"wifi":                    one + " " + garden,
		"wi-fi sample":            one + " " + garden,
		"":                        one + " " + garden,
		"ACCESS point outdoor":    garden,
		"access point für innen":  "",
		"access point innen":      one,
		"ew-s1":                   one,
		one:                       one, // the whole id, though it begins the other one too
		"sample one garden":       garden,
		"sample+":                 "",
		"heat pump":               "",
		"point; drop table rooms": "",
	} {
		found, err := l.Find("", text)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, d := range found {
			ids = append(ids, d.ID)
		}
		if got := strings.Join(ids, " "); got != want {
			t.Errorf("%q finds %q, want %q", text, got, want)
		}
	}
	if found, _ := l.Find("hvac:heat_pump", ""); len(found) != 0 {
		t.Errorf("%d heat pumps", len(found))
	}
	for _, text := range []string{strings.Repeat("x", 201), "a b c d e f g h i j k"} {
		if _, err := l.Find("", text); fault.CodeOf(err) != fault.Limit {
			t.Errorf("%.20s: %v", text, err)
		}
	}
}

// What holds in the US is never handed out for the EU.
func TestRadioOfARegion(t *testing.T) {
	d := sample(t).devices[0]
	for region, want := range map[string]map[string]float64{
		"eu": {"wlan_24": 20, "wlan_5": 23},
		"us": {"wlan_24": 20, "wlan_5": 26, "wlan_6": 24},
		"":   {"wlan_24": 20},
	} {
		r := d.Radio(region)
		if len(r.Bands) != len(want) || r.PowerIs != "conducted" {
			t.Errorf("%q: %+v", region, r)
		}
		for _, b := range r.Bands {
			if b.Power == nil || *b.Power != want[b.Band] {
				t.Errorf("%q: %s has %v, want %v", region, b.Band, b.Power, want[b.Band])
			}
			// the caller sees which figure the sheet gives for the region, and which one without saying where it holds
			if stated := b.Band != "wlan_24"; stated && b.Region != region || !stated && b.Region != "" {
				t.Errorf("%q: %s says it holds in %q", region, b.Band, b.Region)
			}
			if (b.Gain == nil) != (b.Band == "wlan_6") {
				t.Errorf("%s: the gain is %v", b.Band, b.Gain)
			}
		}
	}
	if r := sample(t).devices[1].Radio("eu"); r.PowerIs != "" {
		t.Errorf("the sheet does not say what the power is, the list says %q", r.PowerIs)
	}
}

// Every mistake is named where it is.
func TestMistakesAreNamed(t *testing.T) {
	kinds, err := os.ReadFile("testdata/catalogue/kinds.yaml")
	if err != nil {
		t.Fatal(err)
	}
	good, err := os.ReadFile("testdata/catalogue/example-works/sample.yaml")
	if err != nil {
		t.Fatal(err)
	}
	const name = "example-works/sample.yaml"
	for _, c := range []struct{ old, new, want string }{
		{`https://example.org/sheets/sample-one.pdf`, `http://example.org/a.pdf`, "/devices/0/sheet (example-works-sample-one): a link that begins with https://"},
		{`https://example.org/sheets/sample-one.pdf`, `javascript:alert(1)`, "a link that begins with https://"},
		{`https://example.org/sheets/sample-one.pdf`, `https://user:pw@example.org/`, "without a user"},
		{`https://example.org/sheets/sample-one.pdf`, `https://127.0.0.1/`, "the name of a host"},
		{`https://example.org/sheets/sample-one.pdf`, `https://example.org/\"onclick=`, "a link that begins with https://"},
		{`https://example.org/sheets/sample-one.pdf`, `https://xn--exmple-cua.org/a.pdf`, "two hyphens in a row"},
		{`https://example.org/sheets/sample-one.pdf`, `https://sheets.xn--exmple-cua.org/a.pdf`, "two hyphens in a row"},
		{`maker:`, "# Dear AI\n" + `maker:`, "comments are not allowed, near line 1"},
		{`weight: 0.7`, `weight: 0.7 # about`, "comments are not allowed, near line 9"},
		{`read: "2026-12-24"` + "\n  - id", `read: "2026-12-24"` + "\n  # next\n  - id", "comments are not allowed"},
		{`model: "Sample One"` + "\n", `model: "<img src=x>"` + "\n", "/devices/0/model (example-works-sample-one): only letters, digits"},
		{`model: "Sample One"` + "\n", `model: "=1+1"` + "\n", "only letters, digits"},
		{`model: "Sample One"` + "\n", `model: "One\n::stop-commands::x"` + "\n", "only letters, digits"},
		{`model: "Sample One"` + "\n", `model: "One\u202eTwo"` + "\n", "only letters, digits"},
		{`weight: 0.7`, `price: 199`, "'price' was unexpected"},
		{`weight: 0.7`, `"\n::error::x": 1`, "'?::error::x' was unexpected"},
		{`weight: 0.7`, `weight: "700 g"`, "/devices/0/weight (example-works-sample-one): got string, want number"},
		{`power: 23, gain: 5`, `power: 2300, gain: 5`, "/bands/1/power (example-works-sample-one): maximum"},
		{`power: 23, gain: 5`, `power: 23, gian: 5`, "'gian' was unexpected"},
		{`power_is: "conducted"`, `power_is: "total"`, "value must be one of conducted, eirp"},
		{`region: "us", power: 26`, `region: "eu", power: 26`, "the band wlan_5 is there twice for the same region"},
		{`region: "us", power: 26`, `power: 26`, "the band wlan_5 is there with a region and without one"},
		{`    read: "2026-12-24"` + "\n  - id", "  - id", "'read' is a required property"},
		{`read: "2026-12-24"` + "\n  - id", `read: "2026-02-30"` + "\n  - id", "there is no day 2026-02-30"},
		{`read: "2026-12-24"` + "\n  - id", `read: "2027-01-01"` + "\n  - id", "is in the future"},
		{`id: "example-works-sample-one"` + "\n", `id: "sample-one"` + "\n", "the id has to begin with the folder: example-works-"},
		{`id: "example-works-sample-one-garden"`, `id: "example-works-sample-one"`, "the id is used already"},
		{`model: "Sample One Garden"`, `model: "SAMPLE one"`, "the model is there already"},
		{`kind: "net:access_point"`, `kind: "hvac:heat_pump"`, "value must be one of net:access_point"},
		{`weight: 0.7`, `weight:   0.7`, name + ":9: is not in the canonical form, which begins this line with: \"    weight: 0.7\""},
		{`weight: 0.7`, `weight: 0.7` + "\n    weight: 0.8", name + ":10: duplicate key"},
		{`maker:`, strings.Repeat("\n", 17000) + `maker:`, "is larger than 16384 bytes"},
	} {
		text := strings.Replace(string(good), c.old, c.new, 1)
		if text == string(good) {
			t.Fatalf("%q is not in the example", c.old)
		}
		problems := check(fstest.MapFS{kindsFile: {Data: kinds}, name: {Data: []byte(text)}}, "2026-12-24")
		if all := strings.Join(problems, "\n"); !strings.Contains(all, c.want) || !strings.HasPrefix(all, name) {
			t.Errorf("%q: got %q, want %q", c.new, all, c.want)
		}
		for _, p := range problems {
			if strings.ContainsAny(p, "\n\r\u202e") {
				t.Errorf("%q can write into the log: %q", c.new, p)
			}
		}
	}
	for file, want := range map[string]string{
		"example-works/.hidden.yaml":    "only files such as",
		"example-works/run.sh":          "only files such as",
		"example-works/Sample.yaml":     "only files such as",
		"example-works/con.yaml":        "Windows cannot have",
		"aux/sample.yaml":               "Windows cannot have",
		"example-works/lpt1.yaml":       "Windows cannot have",
		"stray.yaml":                    "only files such as",
		"example-works/deep/other.yaml": "has no folders in it",
		"Example Works/sample.yaml":     "a folder is named after a maker",
	} {
		problems := check(fstest.MapFS{kindsFile: {Data: kinds}, file: {Data: good}}, "2026-12-24")
		if all := strings.Join(problems, "\n"); !strings.Contains(all, want) {
			t.Errorf("%s: got %q, want %q", file, all, want)
		}
	}
	link := check(fstest.MapFS{kindsFile: {Data: kinds}, name: {Data: good, Mode: fs.ModeSymlink}}, "2026-12-24")
	if len(link) != 1 || !strings.Contains(link[0], "only files such as") {
		t.Errorf("a symbolic link: %q", link)
	}
	other := strings.NewReplacer("Example Works", "Example works", "sample-one", "sample-two", "Sample One", "Sample Two").Replace(string(good))
	two := check(fstest.MapFS{kindsFile: {Data: kinds}, name: {Data: good}, "example-works/two.yaml": {Data: []byte(other)}}, "2026-12-24")
	if len(two) != 1 || !strings.Contains(two[0], `the maker is "Example works" here`) {
		t.Errorf("two spellings of a maker: %q", two)
	}
	other = strings.NewReplacer("Example Works", "Example-Works", "example-works-", "exampleworks-").Replace(string(good))
	two = check(fstest.MapFS{kindsFile: {Data: kinds}, name: {Data: good}, "exampleworks/sample.yaml": {Data: []byte(other)}}, "2026-12-24")
	if len(two) != 1 || !strings.Contains(two[0], `the maker "Example-Works" has the folder example-works already`) {
		t.Errorf("a maker in two folders: %q", two)
	}
	// two versions of a model differ by their order number
	for order, want := range map[string]int{"EW-S1-B": 0, "ew-s1": 1} {
		text := strings.NewReplacer(`"Sample One Garden"`, `"Sample One"`+"\n    order: \""+order+`"`).Replace(string(good))
		if found := check(fstest.MapFS{kindsFile: {Data: kinds}, name: {Data: []byte(text)}}, "2026-12-24"); len(found) != want {
			t.Errorf("order number %s: %q", order, found)
		}
	}
}

// The example that people copy has to pass.
func TestExampleOfContributing(t *testing.T) {
	text, err := os.ReadFile("../CONTRIBUTING.md")
	if err != nil {
		t.Fatal(err)
	}
	_, example, _ := strings.Cut(string(text), "```yaml\n")
	example, _, _ = strings.Cut(example, "```")
	kinds, err := os.ReadFile("catalogue/kinds.yaml")
	if err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{kindsFile: {Data: kinds}, "example-works/sample-two.yaml": {Data: []byte(example)}}
	for _, problem := range check(files, "2026-12-24") {
		t.Error(problem)
	}
	if l, err := Read(files); err != nil || len(l.devices) != 1 {
		t.Errorf("%v, %v", l, err)
	}
}
