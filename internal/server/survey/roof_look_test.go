package survey

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
)

func lookBy(t *testing.T, p *Pool, files map[string][]byte, args LookArgs) (*Result, error) {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	return p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolRoofLook, Language: "de", Via: "browser", By: "Ada", Time: "2026-12-26T04:00:00Z", Confirmed: true, Args: raw}})
}

func lookOf(t *testing.T, p *Pool, files map[string][]byte) RoofLook {
	t.Helper()
	page := roofPageOf(t, p, files, "{}")
	if len(page.Looks) != 1 {
		t.Fatalf("%+v", page.Looks)
	}
	return page.Looks[0]
}

// What a roof looks like is entered on its page, goes over to another shape, and can be taken back.
func TestLookOfARoofByHand(t *testing.T) {
	p := pool(usual())
	files := gableHut(t, p)
	first := lookOf(t, p, files)
	kinds := map[string]int{}
	for _, e := range first.Edges {
		kinds[e.Kind]++
	}
	if first.Covering != "" || first.Color != "" || first.Trim != (building.Trim{}) || first.Flat || kinds[EdgeEaves] != 2 || kinds[EdgeVerge] != 4 || len(first.Offered) != len(Coverings) {
		t.Fatalf("%+v", first)
	}
	name := "Schiefer" // as people call it
	all := LookArgs{Roof: first.Roof, Covering: &name, Color: "anthracite", Trim: building.Trim{Front: "wood", Below: "level", Color: "#ffffff"}}
	r, err := lookBy(t, p, files, all)
	if err != nil {
		t.Fatal(err)
	}
	now := lookOf(t, p, r.Files)
	if now.Covering != "slate" || now.Color != "anthracite" || now.Trim != all.Trim {
		t.Errorf("%+v", now)
	}
	hip := mustRoof(t, p, r.Files, roofOf("hip", "outside", "", "eaves", 3000, "plan", "pitch", 38, "plan", "overhang", 500, "survey", "thickness", 300, "survey"))
	if x := lookOf(t, p, hip.Files); x.Covering != "slate" || x.Trim != all.Trim || len(x.Edges) != 4 {
		t.Errorf("another shape: %+v", x)
	}

	all.Covering, all.Edges = nil, []LookSaid{{Edge: first.Edges[0].Edge, Trim: building.Trim{Front: "metal"}}}
	if r, err = lookBy(t, p, r.Files, all); err != nil {
		t.Fatal(err)
	}
	if now = lookOf(t, p, r.Files); now.Covering != "slate" || now.Edges[0].Own == nil || now.Edges[0].Own.Front != "metal" || now.Edges[1].Own != nil {
		t.Errorf("%+v", now)
	}
	name = ""
	if r, err = lookBy(t, p, r.Files, LookArgs{Roof: first.Roof, Covering: &name}); err != nil {
		t.Fatal(err)
	}
	for path, data := range r.Files {
		if strings.HasPrefix(path, "model/") && (strings.Contains(string(data), "covering_color") || strings.Contains(string(data), "trim") || strings.Contains(string(data), "slate")) {
			t.Errorf("%s still speaks of the look: %s", path, data)
		}
	}
}

// A covering that is recorded as a layer is changed there, and its thickness stays.
func TestCoveringThatIsALayer(t *testing.T) {
	p := pool(usual())
	files := mustLayers(t, p, gableHut(t, p), LayersArgs{Layers: []RoofLayer{
		{Function: "rafters", Material: "spruce", Thickness: &RoofValue{Value: 240, Source: "survey"}},
		{Function: "covering", Material: "clay tiles", Thickness: &RoofValue{Value: 60, Source: "survey"}}}}).Files
	look := lookOf(t, p, files)
	if look.Covering != "clay tiles" || look.Shared {
		t.Fatalf("%+v", look)
	}
	name := "concrete roof tiles"
	r, err := lookBy(t, p, files, LookArgs{Roof: look.Roof, Covering: &name})
	if err != nil {
		t.Fatal(err)
	}
	if x := lookOf(t, p, r.Files); x.Covering != name {
		t.Errorf("%+v", x)
	}
	if up := string(r.Files["model/building.yaml"]); !strings.Contains(up, name) || strings.Contains(up, "clay tiles") {
		t.Error(up)
	}
	if strings.Contains(string(r.Files[roofFile]), "material") {
		t.Error("the sides have a material beside the layer")
	}
}

func TestLookOfARoofRefuses(t *testing.T) {
	p := pool(usual())
	files := gableHut(t, p)
	look := lookOf(t, p, files)
	long := strings.Repeat("x", longestName+1)
	for name, args := range map[string]LookArgs{
		"no roof":         {Roof: "e-shed"},
		"another colour":  {Roof: look.Roof, Color: "pink"},
		"no hex colour":   {Roof: look.Roof, Trim: building.Trim{Color: "#12345"}},
		"another front":   {Roof: look.Roof, Trim: building.Trim{Front: "gold"}},
		"no such edge":    {Roof: look.Roof, Edges: []LookSaid{{Edge: [2]string{"p-a", "p-b"}, Trim: building.Trim{Front: "wood"}}}},
		"an endless name": {Roof: look.Roof, Covering: &long},
	} {
		if _, err := lookBy(t, p, files, args); err == nil || fault.All(err)[0].Code == fault.Internal {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The same over the operation that every other field of the model takes.
func TestLookOfARoofOverEditModel(t *testing.T) {
	p := pool(usual())
	files := gableHut(t, p)
	look := lookOf(t, p, files)
	edit := func(files map[string][]byte, values string) (*Result, error) {
		return p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolEdit, Language: "en", Via: "ai", By: "Ada", Time: "2026-12-26T04:00:00Z", Confirmed: true,
			Args: []byte(`{"operations":[{"op":"set","kind":"element","id":"` + look.Roof + `","values":` + values + `}]}`)}})
	}
	edge, _ := json.Marshal(look.Edges[0].Edge)
	r, err := edit(files, `{"covering_color":"anthracite","trim":{"front":"wood","below":"slope"},"trims":[{"edge":`+string(edge)+`,"front":"metal"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if x := lookOf(t, p, r.Files); x.Color != "anthracite" || x.Trim != (building.Trim{Front: "wood", Below: "slope"}) || x.Edges[0].Own == nil || x.Edges[0].Own.Front != "metal" {
		t.Errorf("%+v", x)
	}
	for _, values := range []string{`{"covering_color":"pink"}`, `{"trim":{"front":"gold"}}`, `{"trim":{}}`} {
		if _, err := edit(files, values); err == nil {
			t.Errorf("%s is taken", values)
		}
	}
	if r, err = edit(r.Files, `{"covering_color":null,"trim":null,"trims":null}`); err != nil {
		t.Fatal(err)
	}
	if x := lookOf(t, p, r.Files); x.Color != "" || x.Trim != (building.Trim{}) || x.Edges[0].Own != nil {
		t.Errorf("%+v", x)
	}
}
