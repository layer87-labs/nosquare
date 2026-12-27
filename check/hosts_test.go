package check_test

import (
	"encoding/json"
	"io"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/draw"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/heat"
	"github.com/layer87-labs/nosquare/ifc"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/planning"
	"github.com/layer87-labs/nosquare/quantity"
)

// Every kind of thing at every kind of place is refused or comes through all that is made of a building. A table at the
// edge of a roof and one on a point of the plot ended the program.
func TestEveryKindAtEveryHost(t *testing.T) {
	t.Parallel()
	type object = map[string]any
	edge := func(element, a, b string) object {
		return object{"host": object{"element": element, "edge": []string{a, b}}, "anchor": a}
	}
	hosts := map[string]object{
		"point":      {"host": object{"point": "p-apple"}},
		"eaves":      edge("e-roof", "p-roof-1", "p-roof-2"),
		"ridge":      edge("e-roof", "p-roof-3", "p-roof-4"),
		"verge":      edge("e-roof", "p-roof-2", "p-roof-3"),
		"no edge":    {"host": object{"element": "e-roof"}, "anchor": "p-roof-3"},
		"panels":     edge("e-solar-1", "p-roof-1", "p-roof-2"),
		"stairs":     {"host": object{"element": "e-stair"}, "anchor": "p-roof-1"},
		"itself":     {"host": object{"element": "e-probe"}, "anchor": "p-bath-1"},
		"wall":       {"host": object{"room": "r-bath", "edge": []string{"p-bath-5", "p-bath-1"}}, "anchor": "p-bath-1"},
		"not a wall": {"host": object{"room": "r-bath", "edge": []string{"p-bath-1", "p-bath-3"}}, "anchor": "p-bath-1"},
	}
	elements := map[string]object{
		"box": {"type": "core:heater"}, "own": {"type": "my:thing"}, "beam": {"type": "core:beam"}, "niche": {"type": "core:niche"},
		"chimney":     {"type": "core:chimney", "passes": []string{"s-ground", "s-upper"}},
		"object":      {"type": "core:table", "object": "table", "state": "planned"},
		"roof window": {"type": "core:roof_window"}, "canopy": {"type": "core:canopy"},
		"opening around": {"type": "core:chimney"},
	}
	nodes := map[string]string{"socket": "elec:socket", "heat pump": "hvac:heat_pump", "shaft": geometry.ChamberType, "gutter end": "plumb:gutter_end", "way": ""}
	kinds := slices.Concat(slices.Sorted(maps.Keys(elements)), slices.Sorted(maps.Keys(nodes)))

	ctx := t.Context()
	fine := map[string]int{}
	for _, at := range slices.Sorted(maps.Keys(hosts)) {
		for _, kind := range kinds {
			for _, from := range []string{"", "slope", "eaves", "ground"} {
				if from != "" && at != "point" && at != "eaves" {
					continue
				}
				placement := maps.Clone(hosts[at])
				if from != "" {
					placement["from"] = from
				}
				id, path, file := "e-probe", "model/elements/probe.yaml", object{}
				if e, ok := elements[kind]; ok {
					e = maps.Clone(e)
					e["id"], e["placement"] = id, placement
					list := []object{e}
					if kind == "opening around" {
						list = append(list, object{"id": "e-hole", "type": "core:slab_opening", "slabs": []string{"s-ground"}, "around": id})
					}
					file["elements"] = list
				} else {
					path = "model/systems/probe.yaml"
					file = object{"system": object{"id": "sys-probe", "type": "elec:circuit", "name": "x"}, "nodes": []object{}, "segments": []object{}}
					if kind == "way" {
						id = "p-probe"
						file["points"] = []object{{"id": id, "kind": "route", "placement": placement}}
					} else {
						id = "n-probe"
						file["nodes"] = []object{{"id": id, "type": nodes[kind], "placement": placement}}
					}
				}
				name := strings.Join([]string{kind, at, from}, "/")
				house := houses.Example(t, "detached-house")
				data, err := json.Marshal(file)
				if err != nil {
					t.Fatal(err)
				}
				if err := house.Write(ctx, path, data); err != nil {
					t.Fatal(err)
				}
				house.Add(houses.Row{"kind": "position", "target": id, "along": 500, "height": 300, "depth": 100})

				if _, element := elements[kind]; at == "point" && (element || kind == "way") {
					_, err := building.Load(ctx, house, building.Limits{})
					if fault.CodeOf(err) != fault.Ref || !strings.Contains(err.Error(), ": p-apple") {
						t.Errorf("%s: %v", name, err)
					}
				}
				b, stored := building.Load(ctx, house, building.Limits{Stored: true}) // as it was taken in before
				if stored != nil {
					continue
				}
				r, err := geometry.Derive(ctx, b, geometry.Options{})
				if err != nil {
					t.Errorf("%s: %v", name, err)
					continue
				}
				houses.Sound(t, r)
				fine[at]++
				if _, err := check.Run(ctx, b, r, ""); err != nil {
					t.Errorf("%s: %v", name, err)
				}
				if from != "" || at != "point" && at != "eaves" {
					continue
				}
				planning.List(b, r.Geometry, "en")
				_, _ = quantity.Of(b, r, quantity.Selection{}, "en")
				_, _ = heat.Skin(ctx, b, r.Geometry, "en")
				if _, err := ifc.Write(ctx, io.Discard, r.Geometry, ifc.Options{}); fault.CodeOf(err) == fault.Internal {
					t.Errorf("%s: %v", name, err)
				}
				if _, err := draw.New(ctx, r.Geometry, "en", 0); fault.CodeOf(err) == fault.Internal {
					t.Errorf("%s: %v", name, err)
				}
			}
		}
	}
	for _, at := range []string{"point", "eaves", "wall"} {
		if fine[at] == 0 {
			t.Errorf("%s: nothing was ever there", at)
		}
	}
}
