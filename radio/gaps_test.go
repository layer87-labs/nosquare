package radio_test

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/radio"
)

// everything gives every kind of barrier the same loss.
func everything(groups []radio.Group, db float64) map[string]float64 {
	losses := map[string]float64{}
	for _, g := range groups {
		losses[g.ID] = db
	}
	return losses
}

func middle(t *testing.T, g *geometry.Geometry, id string) (string, radio.Place) {
	t.Helper()
	for _, r := range g.Rooms {
		if r.ID == id {
			var p radio.Place
			for _, c := range r.Polygon {
				p[0], p[1] = p[0]+c[0]/float64(len(r.Polygon)), p[1]+c[1]/float64(len(r.Polygon))
			}
			p[2] = 1500
			for _, s := range g.Storeys {
				if s.ID == r.Storey && s.Elevation.Value != nil {
					p[2] += *s.Elevation.Value
				}
			}
			return r.Storey, p
		}
	}
	t.Fatalf("no room %s", id)
	return "", radio.Place{}
}

// from is a level with one strong device in the middle of a room.
func from(t *testing.T, g *geometry.Geometry, room, storey string) (*radio.Level, radio.Question) {
	t.Helper()
	l, groups, err := radio.Of(g, storey, "en")
	if err != nil {
		t.Fatal(err)
	}
	at, place := middle(t, g, room)
	l.Devices = []radio.Device{{ID: "n-a", Storey: at, At: place, Sure: true, Radiated: map[string]float64{"wlan_24": 20}}}
	band, _ := radio.BandOf("wlan_24")
	return l, radio.Question{Band: band, Losses: everything(groups, 3), Height: 1000}
}

func unknown(t *testing.T, l *radio.Level, q radio.Question, g *geometry.Geometry, room string) []string {
	t.Helper()
	_, p := middle(t, g, room)
	ways, err := l.WaysTo(q, p[0], p[1])
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, i := range ways[0].Unknown {
		ids = append(ids, l.Barriers[i].Group)
	}
	return ids
}

func TestAStoreyWithoutAHeightIsNotFree(t *testing.T) {
	_, r := houses.Fresh(t, houses.Example(t, "terraced-house"))
	g := r.Geometry
	g.Storeys[1].Elevation.Value = nil
	l, q := from(t, g, "r-parlour", "s-attic")
	c, err := l.Estimate(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	if c.Shares.Good+c.Shares.Weak > 0 || c.Shares.Unknown < 0.9 {
		t.Errorf("nobody knows what is in between: %+v", c.Shares)
	}
	if len(c.Missing) != 1 || c.Missing[0].Group != "height/s-upper" {
		t.Errorf("the reason is not named: %+v", c.Missing)
	}
	// on the ground floor itself nothing is in question
	l, q = from(t, g, "r-parlour", "s-ground")
	if c, _ = l.Estimate(t.Context(), q); c.Shares.Unknown != 0 {
		t.Errorf("the ground floor: %+v", c.Shares)
	}
}

// withoutRoof is the terraced house before anybody has entered its roof, and with all walls up there going up to it.
func withoutRoof(t *testing.T) *geometry.Geometry {
	t.Helper()
	files := example(t, "terraced-house")
	delete(files, "model/elements/roof.yaml")
	files["model/storeys/attic.yaml"] = bytes.ReplaceAll(files["model/storeys/attic.yaml"], []byte(`top: "ceiling"`), []byte(`top: "roof"`))
	for name, data := range files {
		if strings.HasPrefix(name, "derived/") {
			delete(files, name)
		} else if strings.HasSuffix(name, ".jsonl") {
			lines := slices.DeleteFunc(bytes.SplitAfter(data, []byte("\n")), func(l []byte) bool {
				return bytes.Contains(l, []byte(`"p-roof-`)) || bytes.Contains(l, []byte(`"e-roof"`))
			})
			files[name] = bytes.Join(lines, nil)
		}
	}
	_, g := read(t, files)
	return g
}

func TestAnAtticWithoutARoofHasWalls(t *testing.T) {
	g := withoutRoof(t)
	i := slices.IndexFunc(g.Walls, func(w *geometry.Wall) bool { return w.ID == "w-landing-attic-storage" })
	if len(g.Walls[i].Solids) != 0 {
		t.Fatal("the wall has a body, so this test shows nothing")
	}
	l, q := from(t, g, "r-landing-attic", "s-attic")
	if !slices.Contains(l.Endless, "w-landing-attic-storage") {
		t.Fatalf("not told: %v", l.Endless)
	}
	delete(q.Losses, "wall/"+*g.Walls[i].BuildUp)
	c, err := l.Estimate(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	r := slices.IndexFunc(l.Rooms, func(r radio.Room) bool { return r.ID == "r-storage" })
	if c.Rooms[r].Good > 0.5 {
		t.Errorf("a wall without a loss lets everything through: %+v", c.Rooms[r])
	}
	// through the open door only the door counts
	for _, o := range g.Openings {
		if o.ID != "op-storage-door" {
			continue
		}
		in, out := o.QuadInside, o.QuadOutside
		a := [2]float64{(in[0][0] + in[1][0]) / 2, (in[0][1] + in[1][1]) / 2}
		b := [2]float64{(out[0][0] + out[1][0]) / 2, (out[0][1] + out[1][1]) / 2}
		l.Devices[0].At = radio.Place{a[0] - 2*(b[0]-a[0]), a[1] - 2*(b[1]-a[1]), l.Floor + 1000}
		ways, err := l.WaysTo(q, b[0]+2*(b[0]-a[0]), b[1]+2*(b[1]-a[1]))
		if err != nil {
			t.Fatal(err)
		}
		if len(ways[0].Barriers) != 1 || l.Barriers[ways[0].Barriers[0]].ID != o.ID {
			t.Errorf("%+v", ways[0])
		}
	}
}

func TestRoomsWithoutAWallBetweenThem(t *testing.T) {
	_, r := houses.Fresh(t, houses.Example(t, "terraced-house"))
	g := r.Geometry
	g.Walls = slices.DeleteFunc(g.Walls, func(w *geometry.Wall) bool { return w.ID == "w-parlour-corridor" })
	g.Openings = slices.DeleteFunc(g.Openings, func(o *geometry.Opening) bool { return o.Wall == "w-parlour-corridor" })
	l, q := from(t, g, "r-parlour", "s-ground")
	if got := unknown(t, l, q, g, "r-corridor"); !slices.Equal(got, []string{"gap/s-ground"}) {
		t.Errorf("no wall is entered, and the way counts as known: %v", got)
	}
	q.Losses["gap/s-ground"] = 0
	if got := unknown(t, l, q, g, "r-corridor"); len(got) != 1 {
		t.Error("a loss was taken for something that is not there")
	}
	if len(l.Touching) != 0 {
		t.Error(l.Touching)
	}
}

func TestRoomsThatTouchAreOneSpaceAndTold(t *testing.T) {
	_, r := houses.Fresh(t, houses.Example(t, "terraced-house"))
	g := r.Geometry
	ring := func(x0, x1 float64) [][2]float64 { return [][2]float64{{x0, 0}, {x1, 0}, {x1, 4000}, {x0, 4000}} }
	n := 0
	for _, r := range g.Rooms {
		if r.Storey == "s-ground" && (r.ID == "r-parlour" || r.ID == "r-corridor") {
			r.Polygon = r.Polygon[:4]
			for i, p := range ring(float64(n)*4000, float64(n+1)*4000) {
				r.Polygon[i] = p
			}
			n++
		}
	}
	g.Rooms = slices.DeleteFunc(g.Rooms, func(r *geometry.Room) bool { return r.ID != "r-parlour" && r.ID != "r-corridor" })
	g.Walls, g.Openings = nil, nil
	l, q := from(t, g, "r-parlour", "s-ground")
	if got := unknown(t, l, q, g, "r-corridor"); len(got) != 0 {
		t.Errorf("one open space: %v", got)
	}
	if want := []radio.Open{{Storey: "s-ground", One: "r-corridor", Other: "r-parlour"}}; !slices.Equal(l.Touching, want) {
		t.Errorf("not told: %v", l.Touching)
	}
}
