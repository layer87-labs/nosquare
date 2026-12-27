package survey

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// A driveway goes in by its middle line, gets wider, and nothing of the outline before stays behind.
func TestACourseThroughTools(t *testing.T) {
	p, files := pool(usual()), hillside(t)
	course := func(width, radius, rest string) string {
		return fmt.Sprintf(`{"op":"course","id":"e-new","course":{"along":[{"at":"7200,-20000"},{"at":"7200,-10000","radius":%q},{"at":"17200,-10000"}],"width":%q%s`, radius, width, rest)
	}
	first := edits(course("4m", "7m", `,"fall_percent":1.5,"height_mm":-900},"values":{"name":"New drive","props":{"site.surface":"gravel"}}}`))
	first.Confirmed = true
	answer, r := asked(t, p, files, first)
	expect(t, answer, "courses.0.id", "e-new", "courses.0.smallest_inner_radius_mm", 5000, "courses.0.smallest_outer_radius_mm", 9000,
		"courses.0.smallest_width_mm", 4000, "courses.0.places.1.turns_deg", 90, "new_surfaces.0.id", "e-new")
	if is := fmt.Sprint(pick(answer, "courses.0.is")); !strings.Contains(is, "None of this says that a car") {
		t.Errorf("nobody has promised that a car fits: %s", is)
	}
	expect(t, read(t, p, r.Files, thing("e-new")), "values.name", "New drive", "values.type", "site:driveway", "values.state", "planned", "values.grade.to", "p-new-to")

	// a kerb takes two of the corners, and then the course has fewer of them
	points, _ := pick(read(t, p, r.Files, thing("e-new")), "values.outline").([]any)
	if len(points) < 12 {
		t.Fatalf("%v", points)
	}
	last := points[len(points)-1].(string)
	kerb := edits(fmt.Sprintf(`{"op":"add","kind":"element","in":"plot","values":{"id":"e-kerb","type":"site:kerb","line":["p-new-1",%q]}}`, last))
	kerb.Confirmed = true
	_, r = asked(t, p, r.Files, kerb)
	second := edits(course("3.5m", "0", "}}"))
	second.Confirmed = true
	answer, r = asked(t, p, r.Files, second)
	expect(t, answer, "courses.0.smallest_inner_radius_mm", 0, "courses.0.smallest_width_mm", 3500)
	model, rows := string(r.Files["model/plot.yaml"]), ""
	for path, data := range r.Files {
		if strings.HasPrefix(path, "observations/") {
			rows += string(data)
		}
	}
	// p-new-1 carries the kerb and stays, so the new outline has the six after it
	if now, _ := pick(read(t, p, r.Files, thing("e-new")), "values.outline").([]any); len(now) != 6 || slices.Contains(now, any("p-new-1")) || !strings.Contains(model, `"p-new-1"`) {
		t.Errorf("the kerb does not move with the surface: %v", now)
	}
	expect(t, answer, "courses.0.points_that_stay", []any{"p-new-1", last})
	for _, id := range points[7 : len(points)-1] {
		if quoted := `"` + id.(string) + `"`; strings.Contains(model, quoted) || strings.Contains(rows, quoted) {
			t.Errorf("%s is needed by nothing any more", id)
		}
	}
	if !strings.Contains(model, `"`+last+`"`) || !strings.Contains(model, `"gravel"`) || !strings.Contains(model, "fall: 1.5") {
		t.Errorf("the kerb, the surface and the fall stay:\n%s", model)
	}

	// taken out, it leaves only the corners that something else needs
	out := edits(`{"op":"remove","kind":"element","id":"e-new"}`)
	out.Confirmed = true
	_, r = asked(t, p, r.Files, out)
	var left []string
	for line := range strings.Lines(string(r.Files["model/plot.yaml"])) {
		if strings.Contains(line, `id: "p-new-`) {
			left = append(left, line)
		}
	}
	if len(left) != 2 || !strings.Contains(strings.Join(left, ""), `"p-new-1"`) || !strings.Contains(strings.Join(left, ""), `"`+last+`"`) {
		t.Errorf("left are %v", left)
	}
}

func TestRefusedCourses(t *testing.T) {
	p, files := pool(usual()), hillside(t)
	for want, args := range map[string]string{
		"course is missing":                   `{"op":"course"}`,
		"operation 1: along 2":                `{"op":"course","course":{"width":"4m","along":[{"at":"7200,-7000"},{"at":"nowhere"}]}}`,
		"operation 1: width":                  `{"op":"course","course":{"width":"wide","along":[]}}`,
		"outline comes from the":              `{"op":"course","course":{"width":"4m","along":[]},"values":{"outline":[]}}`,
		"give the fall once":                  `{"op":"course","course":{"width":"4m","fall_percent":2,"along":[]},"values":{"grade":{}}}`,
		"has no room here: a place beside it": `{"op":"course","course":{"width":"4m","radius":"9m","along":[{"at":"7200,-7000"},{"at":"7200,-2000"},{"at":"2000,-2000"}]}}`,
	} {
		tool := edits(args)
		tool.By, tool.Time = "Ada", "2026-12-23T10:00:00+00:00"
		if _, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &tool}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}
