package web_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The style guide promises the colours of the program: whoever changes one has to change both.
func TestStyleGuideHasTheColours(t *testing.T) {
	guide, err := os.ReadFile("../../../docs/design.md")
	if err != nil {
		t.Fatal(err)
	}
	styles, err := os.ReadFile("assets/app.css")
	if err != nil {
		t.Fatal(err)
	}
	light, dark, _ := strings.Cut(string(styles), ":root[data-theme=dark]")
	dark, _, _ = strings.Cut(dark, "}")
	colour := regexp.MustCompile("`(--[a-z-]+|#[0-9a-f]{3,6})`")
	rows := 0
	for line := range strings.Lines(string(guide)) {
		if !strings.HasPrefix(line, "| `--") {
			continue
		}
		rows++
		cells := strings.Split(line, "|")
		var names []string
		for _, m := range colour.FindAllStringSubmatch(cells[1], -1) {
			names = append(names, m[1])
		}
		for n, theme := range []string{light, dark} {
			values := colour.FindAllStringSubmatch(cells[2+n], -1)
			for k, name := range names {
				if name == "--ring" || !strings.HasPrefix(name, "--") {
					continue
				}
				if k >= len(values) || !strings.Contains(theme, name+": "+values[k][1]+";") {
					t.Errorf("%s is not as docs/design.md says", name)
				}
			}
		}
	}
	if rows != 6 {
		t.Errorf("%d rows of colours, want 6", rows)
	}
}
