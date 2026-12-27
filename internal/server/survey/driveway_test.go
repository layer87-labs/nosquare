package survey

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

const slopedNew = `outline: ["p-w1", "p-w2", "p-w3", "p-w4"], grade: {from: "p-w1", to: "p-w4", fall: 3, height: -100}}`

// planned is the hillside with a new driveway over the path, and more of its plot.
func planned(t *testing.T, elements string) map[string][]byte {
	t.Helper()
	files := hillside(t)
	files["model/plot.yaml"] = append(files["model/plot.yaml"], `  - {id: "e-new", type: "site:driveway", state: "planned", `+slopedNew+"\n"+elements...)
	return files
}

func in(t *testing.T, p *Pool, files map[string][]byte, language, id string) map[string]any {
	t.Helper()
	answer, _ := asked(t, p, files, Tool{Name: ToolRead, Language: language, Args: []byte(thing(id))})
	return answer["plot"].(map[string]any)
}

// A long list of trees never costs a line. What is left out is counted by its kind.
func TestLinesAreNeverCutFromWhatIsInTheWay(t *testing.T) {
	var trees strings.Builder
	for i := range 45 {
		fmt.Fprintf(&trees, "  - {id: \"e-tree-%d\", type: \"site:tree\", at: \"p-hill-tree\"}\n", i)
	}
	files := planned(t, trees.String()+`  - {id: "e-ditch", type: "site:trench", line: ["p-u1", "p-u2"]}`+"\n")
	var points, nodes, lines strings.Builder
	points.WriteString("points:\n  - {id: \"p-hill-tree\", kind: \"site\"}\n  - {id: \"p-u1\", kind: \"site\"}\n  - {id: \"p-u2\", kind: \"site\"}\n  - {id: \"p-u3\", kind: \"site\"}\n")
	for i := range 45 {
		fmt.Fprintf(&nodes, `  - {id: "n-a%d", type: "elec:junction_box", placement: {host: {point: "p-u1"}}, ports: [{id: "out", role: "out"}]}`+"\n", i)
		fmt.Fprintf(&nodes, `  - {id: "n-b%d", type: "elec:light", placement: {host: {point: "p-u2"}}, ports: [{id: "in", role: "in"}]}`+"\n", i)
		fmt.Fprintf(&lines, `  - {id: "g-u%d", type: "elec:cable", from: "n-a%d/out", to: "n-b%d/in", route: []}`+"\n", i, i, i)
	}
	nodes.WriteString(`  - {id: "n-c", type: "elec:light", placement: {host: {point: "p-u3"}}, ports: [{id: "in", role: "in"}, {id: "out", role: "out"}]}` + "\n")
	files["model/systems/test.yaml"] = []byte("system: {id: \"sys-test\", type: \"elec:circuit\", name: \"Test\", source: \"n-a0\"}\nnodes:\n" + nodes.String() + "segments:\n" + lines.String())
	files["model/plot.yaml"] = bytes.Replace(files["model/plot.yaml"], []byte("points:\n"), []byte(points.String()), 1)
	files["observations/more.jsonl"] = []byte(`{"id":"o-more-1","kind":"coordinate","at":"p-hill-tree","value":[-9000,-7000],"sigma":10,"source":"survey"}
{"id":"o-more-2","kind":"coordinate","at":"p-u1","value":[-9500,-7000],"sigma":10,"source":"survey"}
{"id":"o-more-3","kind":"coordinate","at":"p-u2","value":[-8500,-7000],"sigma":10,"source":"survey"}
`)
	p := pool(usual())
	seen := in(t, p, files, "de", "e-new")
	count := map[string]int{}
	for i, x := range seen["in_the_way"].([]any) {
		x := x.(map[string]any)
		kind := x["kind"].(string)
		count[kind]++
		if i == 0 && kind != "device" || i > 136 && (kind == "line" || kind == "device" || kind == "trench") {
			t.Errorf("%d is %v: what lies in the ground comes first", i, x)
		}
	}
	// two surfaces are there, the meadow and the path, so 38 of 45 trees fit; one light has no place
	if count["line"] != 45 || count["device"] != 91 || count["trench"] != 1 || count["surface"] != 1 || count["object"] != 39 {
		t.Errorf("listed: %v", count)
	}
	expect(t, seen, "in_the_way_not_listed", "map[object:6]")
	if text := fmt.Sprint(seen["before_digging"]); !strings.Contains(text, "Pläne bei den Versorgern holen") {
		t.Error(text)
	}
	if text := fmt.Sprint(seen["in_the_way"]); !strings.Contains(text, "Wo es liegt, hat niemand gemessen. Es kann hier liegen.") || !strings.Contains(text, "Wie tief es hier liegt, ist nicht erfasst.") || strings.Contains(text, "Nobody") {
		t.Error("the reasons are not in German")
	}
}

func TestAPlanWithoutABoundaryOrHeights(t *testing.T) {
	p, files := pool(usual()), planned(t, "")
	seen := in(t, p, files, "en", "e-new")
	expect(t, seen, "outside_the_boundary_m2", 0, "unknown.outside_the_boundary_m2", nil, "new_surface.ground_source", "survey", "new_surface.corners.0.ground_source", "survey")
	if !strings.Contains(fmt.Sprint(seen["before_digging"]), "Ask the utilities for their plans") {
		t.Error("nothing says what the list is worth")
	}
	files["model/plot.yaml"] = bytes.Replace(files["model/plot.yaml"], []byte(`, boundary: ["p-s1", "p-s2", "p-s3", "p-s4"]`), nil, 1)
	seen = in(t, p, files, "en", "e-new")
	expect(t, seen, "outside_the_boundary_m2", nil, "unknown.outside_the_boundary_m2", "nobody has recorded the boundary, so the area of the plot is not known")

	files["model/plot.yaml"] = bytes.Replace(files["model/plot.yaml"], []byte(slopedNew), []byte(`outline: ["p-c1", "p-c2", "p-c4", "p-c3"], grade: {from: "p-c1", to: "p-c3", fall: 3, height: -100}}`), 1)
	seen = in(t, p, files, "de", "e-new")
	expect(t, seen, "new_surface.to_the_surface", nil)
	if text := fmt.Sprint(pick(seen, "new_surface.earth_unknown")); !strings.Contains(text, "mindestens drei Stellen") {
		t.Error(text)
	}
}

// The second variant is computed like the first one, whatever was recorded later.
func TestTwoVariantsOnTheSameGround(t *testing.T) {
	p, files := pool(usual()), planned(t, `  - {id: "e-variant", type: "site:path", state: "planned", `+slopedNew+"\n")
	for id, other := range map[string]string{"e-new": "e-variant", "e-variant": "e-new"} {
		seen := in(t, p, files, "en", id)
		expect(t, seen, "area_m2.value", 10, "new_surface.computed_over_m2", 10, "new_surface.area_m2", 10, "new_surface.left_out_m2", nil, "new_surface.also_planned_here.0.id", other, "new_surface.also_planned_here.0.area_m2", 10,
			"area_is", map[string]string{"e-new": areaPlannedUnder, "e-variant": areaPlanned}[id])
	}
}

func TestAPreviewHasEverySurfaceThatLiesDifferently(t *testing.T) {
	var more strings.Builder
	for i := range 6 {
		fmt.Fprintf(&more, `  - {id: "e-more-%d", type: "site:path", state: "planned", %s`+"\n", i, slopedNew)
	}
	add := func(files map[string][]byte, rows string) map[string]any {
		t.Helper()
		answer, _ := asked(t, pool(usual()), files, Tool{Name: ToolAdd, Language: "en", Args: []byte(`{"observations":[` + rows + `]}`)})
		return answer
	}
	files := planned(t, "")
	lower := `{"kind":"level_transfer","from":"s-ground","to":"p-w3","value":-260,"sigma":1,"source":"survey"}`
	expect(t, add(files, lower), "new_surfaces.0.id", "e-new")
	expect(t, add(files, `{"kind":"coordinate","at":"p-w3","value":[-7900,-10000],"sigma":1,"source":"survey"}`), "new_surfaces.0.id", "e-new")
	expect(t, add(files, `{"kind":"level_transfer","from":"s-ground","to":"p-b3","value":-2400,"sigma":1,"source":"survey"}`), "new_surfaces", nil)

	answer := add(planned(t, more.String()), lower)
	expect(t, answer, "new_surfaces.4.id", "e-more-3", "new_surfaces.5", nil, "new_surfaces_not_listed", "[e-more-4 e-more-5]")

	files["model/plot.yaml"] = bytes.Replace(files["model/plot.yaml"], []byte(`, grade: {from: "p-w1", to: "p-w4", fall: 3, height: -100}`), nil, 1)
	expect(t, add(files, lower), "new_surfaces.0.new_surface", nil, "new_surfaces.0.id", "e-new")
	if text := fmt.Sprint(pick(add(files, lower), "new_surfaces.0.unknown")); !strings.Contains(text, "grade") {
		t.Error(text)
	}
}
