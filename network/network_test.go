package network_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/network"
)

func system(t *testing.T, g *geometry.Geometry, id string) *geometry.System {
	t.Helper()
	return houses.By(t, g.Systems, func(s *geometry.System) string { return s.ID }, id)
}

// segment is the first run from one node to another.
func segment(t *testing.T, g *geometry.Geometry, from, to string) string {
	t.Helper()
	for _, s := range g.Systems {
		for _, x := range s.Segments {
			if strings.HasPrefix(x.From, from+"/") && strings.HasPrefix(x.To, to+"/") {
				return x.ID
			}
		}
	}
	t.Fatalf("no run from %s to %s", from, to)
	return ""
}

func TestValvesThatShutOffAPipe(t *testing.T) {
	_, detached := houses.Example(t, "detached-house").Derive()
	_, terraced := houses.Example(t, "terraced-house").Derive()
	for _, test := range []struct {
		g          *geometry.Geometry
		id, system string
		want       []string
	}{
		{detached.Geometry, segment(t, detached.Geometry, "n-water-entry", "n-main-water-valve"), "", nil}, // only the supplier can help
		{detached.Geometry, segment(t, detached.Geometry, "n-main-water-valve", "n-cold-manifold"), "", []string{"n-main-water-valve"}},
		{detached.Geometry, segment(t, detached.Geometry, "n-cold-riser", "n-cold-water-valve-wc-bath"), "", []string{"n-cold-riser-valve"}},
		// behind the tank: the cold water in front of it
		{detached.Geometry, segment(t, detached.Geometry, "n-hot-water-tank", "n-hot-manifold"), "", []string{"n-tank-valve"}},
		{
			detached.Geometry, segment(t, detached.Geometry, "n-manifold-upper", "n-ufh-bath"), "",
			[]string{"n-manifold-upper-valve-return", "n-manifold-upper-valve-supply"},
		},
		{terraced.Geometry, "n-boiler", "sys-gas", []string{"n-boiler-gas-valve"}},
		{terraced.Geometry, "n-radiator-bath", "", []string{"n-boiler-valve-return", "n-boiler-valve-supply"}},
	} {
		got, err := network.ShutOff(test.g, test.id, test.system)
		if err != nil || !slices.Equal(got, test.want) {
			t.Errorf("%s: got %v %v, want %v", test.id, got, err, test.want)
		}
	}
}

func TestAPlannedValveShutsNothingOff(t *testing.T) {
	_, r := houses.Fresh(t, houses.Example(t, "detached-house"))
	for _, x := range system(t, r.Geometry, "sys-cold-water").Segments {
		if strings.Contains(x.From+x.To, "n-cold-water-valve-wc-bath/") {
			x.State = building.Planned
		}
	}
	pipe := segment(t, r.Geometry, "n-cold-riser", "n-cold-water-valve-wc-bath")
	if got, err := network.ShutOff(r.Geometry, pipe, ""); err != nil || !slices.Equal(got, []string{"n-cold-riser-valve"}) {
		t.Errorf("planned pipe: %v %v", got, err)
	}
	if got, err := network.ShutOff(r.Geometry, "n-wc-bath", "sys-cold-water"); err != nil || got != nil {
		t.Errorf("behind the planned pipe: %v %v", got, err)
	}
}

func TestConnectionsOfAWashbasin(t *testing.T) {
	_, r := houses.Example(t, "detached-house").Derive()
	found, err := network.Connections(r.Geometry, "n-basin-bath")
	if err != nil {
		t.Fatal(err)
	}
	var systems []string
	for _, c := range found {
		systems = append(systems, c.System)
		switch c.System {
		case "sys-hot-water":
			if c.Path[0] != "n-hot-water-tank" || !slices.Equal(c.ShutOff, []string{"n-hot-water-valve-basin-bath"}) {
				t.Errorf("%+v", c)
			}
		case "sys-waste-water":
			var nodes []string
			for i := 0; i < len(c.Path); i += 2 {
				nodes = append(nodes, c.Path[i])
			}
			want := []string{"n-sewer", "n-stack-base", "n-stack-upper", "n-basin-bath"}
			if !slices.Equal(nodes, want) || c.ShutOff != nil {
				t.Errorf("%+v", c)
			}
		}
	}
	slices.Sort(systems)
	if want := []string{"sys-cold-water", "sys-hot-water", "sys-waste-water"}; !slices.Equal(systems, want) {
		t.Errorf("%v, want %v", systems, want)
	}
	if _, err := network.Connections(r.Geometry, "r-bath"); err == nil {
		t.Error("a room is not part of a system")
	}
}

func TestExistingWayGoesBeforeThePlannedOne(t *testing.T) {
	_, r := houses.Example(t, "terraced-house").Derive()
	path := network.Trace(system(t, r.Geometry, "sys-heating"), "n-heating-riser")
	if !slices.Contains(path, "n-heating-branch") || slices.Contains(path, "n-heating-branch-new") {
		t.Error(path)
	}
}

func TestButtonControlsTheLightThroughAnActuator(t *testing.T) {
	_, r := houses.Example(t, "detached-house").Derive()
	for light, want := range map[string][]string{
		"n-light-living-a": {"n-actuator-light", "n-button-living"},
		"n-light-hall":     {"n-actuator-light", "n-presence-hall"},
	} {
		if got := network.ControlledBy(r.Geometry.Systems, light); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", light, got, want)
		}
	}
}
