package draw

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

// A building brings types of its own, and with them any text as a colour.
func TestColoursCannotBringMarkup(t *testing.T) {
	kinds := []string{"plan", "site", "outdoor", "systems"}
	for color, want := range map[string]string{
		`#fff"/><script>alert(1)</script><path d="`: "#404040",
		"url(https://example.org/x)":                "#404040",
		"red":                                       "#404040",
		"#12345":                                    "#404040",
		"#1a2B3c":                                   "#1a2B3c",
		"#1aB":                                      "#11aaBB",
	} {
		g := load(t, "detached-house")
		for kind, d := range g.Types {
			d.Color = &color
			g.Types[kind] = d
		}
		m := modelOf(t, g, "en", 0)
		small, err := m.Previews(context.Background(), kinds...)
		if err != nil {
			t.Fatal(err)
		}
		files := [][]byte{small}
		for _, s := range sheets(t, m, Request{Types: []string{"outdoor"}}) {
			var out bytes.Buffer
			if err := s.svg(&out); err != nil {
				t.Fatal(err)
			}
			files = append(files, out.Bytes())
		}
		for i, file := range files {
			text := string(file)
			if strings.Contains(text, "script") || strings.Contains(text, "url(https") || strings.Contains(text, `"red"`) || !strings.Contains(text, `stroke="`+want+`"`) {
				t.Errorf("%s: file %d has the colour as it was written, or not %s", color, i, want)
			}
		}
	}
}
