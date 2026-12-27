package draw

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
)

// A building brings types of its own, and with them any text as a colour.
func TestColoursCannotBringMarkup(t *testing.T) {
	t.Parallel()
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
		small, _, err := m.Previews(context.Background(), kinds...)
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

// An empty place looks as if there were no such drawing. One that is too fine for a small picture says so.
func TestAPictureThatIsTooFineSaysSo(t *testing.T) {
	g := load(t, "detached-house")
	cable := &geometry.Found{ID: "found-1", Number: 1, Kind: "cable"}
	for i := range 1000 {
		at := geometry.Point3{float64(i%40) * 200, float64(i/40) * 200, 300}
		cable.Points = append(cable.Points, &geometry.FoundPoint{P: at, HeightKnown: true, Storey: "s-ground", Room: "r-living"})
	}
	pictures := func(language string) string {
		out, _, err := modelOf(t, g, language, 0).Previews(context.Background(), "plan", "section")
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	if strings.Contains(pictures("en"), "<text") {
		t.Error("a word although there is a picture")
	}
	g.Found = []*geometry.Found{cable}
	for language, want := range map[string]string{
		"en": `<tspan x="200" y="140.7">Too many lines for a</tspan><tspan x="200" y="183.2">small picture</tspan>`,
		"de": `<tspan x="200" y="140.7">Zu viele Linien für ein</tspan><tspan x="200" y="183.2">kleines Bild</tspan>`,
	} {
		if got := pictures(language); strings.Count(got, "<text") != 1 || !strings.Contains(got, want) || !strings.Contains(got, "<path") {
			t.Errorf("%s: %d bytes, %.600s", language, len(got), got)
		}
	}
}
