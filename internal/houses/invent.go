package houses

import (
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/storage"
)

// Design describes an invented house. Lengths are whole millimetres. The front is in the south, x runs along it and y to
// the back. What is zero is not there, so a test sets only what it needs, on top of Plain or of a house from Invent.
type Design struct {
	Width, Depth int // of the main part, outside
	Wall         int // thickness of the outer walls
	Storeys      int // full ones, below the attic
	Height       int // from floor to floor
	Split        int // an inner wall stands this far from the left
	Skew         int // the corner at the back on the right stands this much too far left

	WingWidth, WingDepth int    // a lower part on the right, only on the ground floor
	WingFrom             int    // its front stands this far behind the front of the house
	WingRoof             string // empty for one that slopes to the right, or gable, beside the gable of the house
	WingRaise            int    // its roof lies this much higher than its room needs, for a small step between two gables

	Window int // width of the windows in the front
	Sill   int // their height above the floor; 0 for one down to the floor
	Jambs  int // the outer edges of these windows were measured, this far in front of the wall

	Roof           string // flat, shed, gable or hip
	Pitch          int    // in degrees
	Thick          int    // of the roof
	Overhang       int    // at the front and at the back
	Verge          int    // overhang at the sides
	Attic          bool   // a storey below a gable or a hip
	Knee, Setback  int    // of the attic: height below the roof at the edge of the house, and how far its walls stand back
	Low            bool   // the rooms of the attic end 100 mm below the roof at that edge, so that none goes up into the dormer
	Dormer         string // shed, gable or hip, in front, with a window
	DormerFrom     int    // left side of its front wall
	DormerTo       int    // and the right one
	DormerSetback  int    // of its front wall: Setback, or less by more than the wall is thick
	DormerOverhang int    // in front of it
	DormerVerge    int    // beside it
	DormerShape    string // empty for a usual one. A shed only: short, steps, bent, narrow or tower, see oddDormer

	Walls map[string]string // planned, removed, or low for one that ends 100 mm too early; w-attic-1 is a name

	Panels int // width of the solar panels in front
	Garden int // width of a plot around the house

	Lean      int    // a roof on the left that leans against the house and is so wide
	LeanInto  int    // its upper end lies so far in the wall
	LeanAt    int    // height of that end
	LeanState string // of it: planned, removed, or empty when it is there
	Over      string // planned or removed: a flat roof over the whole house that is not there
	OverAt    int    // its height
	Through   int    // a flat roof runs through the last storey, as if this were a tower: nobody has cut it out; height above that floor
}

// Plain is a house with one room, a window and a flat roof.
func Plain() Design {
	return Design{Width: 8000, Depth: 7000, Wall: 300, Storeys: 1, Height: 2800, Window: 1000, Sill: 900, Roof: "flat", Thick: 300}
}

// Invent makes up the house of a number. It is the same one on every machine.
func Invent(seed uint64) Design {
	random := rand.New(rand.NewPCG(seed, 246))
	between := func(low, high int) int { return (low + random.IntN(high-low+1)) / 10 * 10 }
	chance := func(percent int) bool { return random.IntN(100) < percent }
	pick := func(from ...int) int { return from[random.IntN(len(from))] }
	for {
		d := Design{
			Width: between(6000, 13000), Depth: between(5500, 11000), Wall: between(200, 450), Height: between(2500, 3200),
			Storeys: pick(1, 1, 1, 2, 2, 3), Window: between(600, 1400), Sill: pick(0, 500, 900, 1100),
			Roof:  []string{"flat", "shed", "gable", "gable", "gable", "hip"}[random.IntN(6)],
			Thick: between(150, 450), Overhang: pick(0, 60, 200, 500, 800), Verge: pick(0, 60, 200, 500),
		}
		if chance(50) {
			d.Split = between(d.Width*3/10, d.Width*7/10)
		}
		if chance(20) {
			d.Skew = between(20, 400)
		} else if d.Storeys > 1 && chance(40) {
			d.WingWidth, d.WingDepth = between(2500, 5000), between(2500, d.Depth-1500)
		}
		if chance(15) {
			d.Jambs = between(-30, 30)
		}
		switch d.Roof {
		case "shed":
			d.Pitch = between(50, 250) / 10
		case "gable", "hip":
			d.Pitch = between(200, 550) / 10
			if d.Attic = chance(75); d.Attic {
				d.Setback = pick(0, 0, 500, 1000, 1500)
				d.Knee = between(300, 1300)
			}
		}
		if d.Attic && d.Roof == "gable" && chance(70) {
			d.Dormer = []string{"shed", "gable"}[random.IntN(2)]
			d.DormerFrom = between(d.Wall+600, d.Width/2)
			d.DormerTo = d.DormerFrom + between(1800, 4000)
			d.DormerSetback = pick(0, d.Setback, d.Setback, d.Setback/20*10)
			d.DormerOverhang, d.DormerVerge = pick(0, 60, 150, 300, 600), pick(0, 60, 150, 300)
		}
		if chance(30) {
			d.Walls = map[string]string{}
			for range 1 + random.IntN(3) {
				storey := []string{"1", "attic"}[random.IntN(2)]
				d.Walls[fmt.Sprintf("w-%s-%d", storey, 1+random.IntN(8))] = []string{"planned", "removed", "low"}[random.IntN(3)]
			}
		}
		if d.Pitch > 0 && chance(30) {
			d.Panels = pick(1050, 1134, 1300)
		}
		if chance(30) {
			d.Garden = between(1000, 9000)
		}
		if d.Dormer == "gable" && chance(40) {
			if hip := d; hip.DormerOverhang > 0 {
				if hip.Dormer, hip.DormerVerge = "hip", hip.DormerOverhang; hip.Possible() {
					d = hip
				}
			}
		}
		if d.WingWidth != 0 && chance(20) { // the wall of the house above the roof of the wing
			d.Walls = maps.Clone(d.Walls)
			if d.Walls == nil {
				d.Walls = map[string]string{}
			}
			d.Walls["w-2-3"] = []string{"planned", "removed", "low"}[random.IntN(3)]
		}
		if d.WingWidth != 0 && chance(50) { // a gable beside the gable, or a narrow part in the middle of a long wall
			other := d
			if chance(60) {
				other.WingRoof = "gable"
			}
			switch pick(1, 2, 3) {
			case 1:
				other.WingDepth = d.Depth
			case 2:
				other.WingDepth = between(1500, d.Depth/3)
				other.WingFrom = between(500, d.Depth-other.WingDepth-500)
			case 3:
				other.WingFrom = between(500, d.Depth-d.WingDepth)
			}
			if room := int(other.above()) - 100; room > 0 && chance(70) {
				other.WingRaise = max(0, room-between(0, 500)) / 10 * 10
			}
			if other.Possible() {
				d = other
			}
		}
		if d.WingWidth != 0 && d.Attic && d.Roof == "gable" && chance(40) { // a dormer in front of the attic wall, and a wing: rare by chance
			other := d
			other.Setback, other.DormerSetback = pick(1000, 1500), 0
			if other.Dormer == "" {
				other.Dormer, other.DormerFrom, other.DormerTo = "shed", d.Width/20*10-1200, d.Width/20*10+1200
			}
			if other.Possible() {
				d = other
			}
		}
		if d.Possible() {
			other := d
			switch random.IntN(8) {
			case 0, 1:
				other.Lean, other.LeanInto = between(1500, 4000), pick(0, 5, 99, 100, 101, 200, 300)
				other.LeanAt = between(2300, max(2300, int(d.leanUnder())))
				other.LeanState = []string{"", "", "planned", "removed"}[random.IntN(4)]
			case 2:
				other.Over, other.OverAt = []string{"planned", "removed"}[random.IntN(2)], between(2300, d.Storeys*d.Height+4000)
			case 3:
				other.Height = between(2700, 3500)
				other.Through = between(500, max(500, other.Height-2100))
			}
			if other.Possible() {
				d = other
			}
			d.Low = d.Dormer != "" && chance(20)
			if other := d; d.Dormer == "shed" && chance(15) {
				other.DormerVerge, other.DormerSetback = 0, d.Setback
				other.DormerShape = []string{"short", "steps", "bent", "narrow", "tower"}[random.IntN(5)]
				if other.Possible() {
					d = other
				}
			}
			return d
		}
	}
}

// Without is the same house without what must not change it.
func (d Design) Without() Design {
	d.Lean, d.LeanInto, d.LeanAt, d.LeanState = 0, 0, 0, ""
	d.Over, d.OverAt, d.Through = "", 0, 0
	return d
}

// leanUnder is the height below which a roof on the left stays under that of the house everywhere.
func (d Design) leanUnder() float64 {
	least := math.Inf(1)
	for _, s := range d.mainRoof() {
		for _, p := range s.corners {
			least = min(least, p[2])
		}
	}
	return least - float64(d.Thick)*math.Hypot(1, d.tan()) - 100
}

// above is how much air there is at least between the roof of the wing and the underside of the roof of the house.
func (d Design) above() float64 {
	house, wing := d.mainRoof(), d.wingRoof()
	top := func(slopes []slope, p plane.P2) float64 {
		z := math.Inf(1)
		for _, s := range slopes {
			z = min(z, plane.Fit(s.corners).Z(p))
		}
		return z
	}
	front, back := wing[0].corners[0][1], wing[len(wing)-1].corners[2][1]
	least := math.Inf(1)
	for _, y := range []float64{front, (front + back) / 2, float64(d.Depth) / 2, back} { // where a roof ends or bends
		for _, x := range []float64{float64(d.Width), house[0].corners[1][0]} { // at the wall between them, and at the edge above the wing
			if p := (plane.P2{x, y}); front <= y && y <= back {
				least = min(least, top(house, p)-top(wing, p))
			}
		}
	}
	return least - float64(d.Thick)*math.Hypot(1, d.tan())
}

func (d Design) tan() float64 { return math.Tan(float64(d.Pitch) * math.Pi / 180) }

// eaves is the height of the covering above the front wall of the house.
func (d Design) eaves() float64 {
	z := float64(d.Storeys*d.Height + d.Knee)
	if !d.Attic {
		z += 100 // room for the ceiling below it
	}
	return z + float64(d.Thick)*math.Hypot(1, d.tan())
}

// Of a dormer, and of the wing: thickness of the roof. Of a dormer: slope of a shed and of a gable, and the least height of its front wall above the
// roof below it.
const (
	dormerThick = 150
	wingThick   = 200
	shedSlope   = 0.12
	gableSlope  = 0.7
	leastFront  = 900
	dormerRoom  = 2200 // from the floor to the underside of its roof, at the front wall
	head        = 1900 // of all windows, above the floor
)

// sill of the windows above the floor. Those of a dormer begin above the roof in front of them.
func (d Design) sill(attic bool) int {
	if !attic {
		return d.Sill
	}
	return max(d.Sill, int(d.eaves()+float64(d.DormerSetback)*d.tan())-d.Storeys*d.Height+100)
}

// dormer is where its roof lies: height and slope at the front wall, and the ends at the roof below, of the sides (at
// their edge) and of the ridge.
func (d Design) dormer() (front, slope, sides, ridge float64) {
	slope = shedSlope
	front = float64(d.Storeys*d.Height + dormerRoom + dormerThick)
	if d.Dormer != "shed" {
		slope = gableSlope
		half := float64(d.DormerTo-d.DormerFrom) / 2
		return front, slope, (front - float64(d.DormerVerge)*slope - d.eaves()) / d.tan(), (front + half*slope - d.eaves()) / d.tan()
	}
	end := (front - float64(d.DormerSetback)*slope - d.eaves()) / (d.tan() - slope)
	return front, slope, end, end
}

// Possible reports whether the parts of the house fit together.
func (d Design) Possible() bool {
	wall := d.Wall
	pitched := d.Roof == "gable" || d.Roof == "hip"
	switch {
	case d.Storeys < 1 || wall < 100 || d.Height < 2400 || d.Width < 4000 || d.Depth < 4000 || d.Thick < 100,
		d.Split != 0 && (d.Split < wall+500 || d.Split > d.Width-d.Skew-wall-500),
		d.Skew != 0 && d.WingWidth != 0,
		(d.WingWidth == 0) != (d.WingDepth == 0),
		d.WingWidth == 0 && (d.WingFrom != 0 || d.WingRoof != "" || d.WingRaise != 0),
		d.WingWidth != 0 && (d.Storeys < 2 || d.WingWidth < 2000 || d.WingDepth < 2*wall+800 || d.above() < 100),
		d.WingFrom != 0 && d.WingFrom < wall+100,
		d.WingFrom+d.WingDepth != d.Depth && d.WingFrom+d.WingDepth > d.Depth-wall-100,
		(d.Roof == "flat") != (d.Pitch == 0),
		d.Roof == "hip" && d.Width < d.Depth+500,
		d.Attic && (!pitched || d.Knee < 300 || d.Setback > d.Depth/5),
		!d.Attic && (d.Knee != 0 || d.Setback != 0 || d.Low || d.Dormer != ""),
		d.Jambs != 0 && d.Window == 0,
		d.Lean == 0 && (d.LeanInto != 0 || d.LeanAt != 0 || d.LeanState != ""),
		d.Lean != 0 && (d.Lean < 1000 || d.LeanInto < 0 || d.LeanInto > wall || d.LeanAt < 2300 || float64(d.LeanAt) > d.leanUnder()),
		(d.Over == "") != (d.OverAt == 0),
		// a roof less than 500 mm above the floor is the one that the storey stands on, and below 2200 mm nobody could stand
		d.Through != 0 && (d.Storeys < 2 || d.Attic || d.WingWidth != 0 || d.Through < 500 || d.Through > d.Height-2100):
		return false
	case d.Dormer != "":
		front, slope, sides, ridge := d.dormer()
		if d.DormerShape != "" { // its roofs end 200 mm apart at least, and the narrow and the high part have a width
			end := (front - d.eaves()) / d.tan()
			if d.Dormer != "shed" || d.DormerVerge != 0 || d.DormerSetback != d.Setback || end < float64(d.DormerSetback+wall+800) || d.DormerTo-d.DormerFrom < 2400 ||
				end+1200/d.tan() > float64(d.Depth/2-200) {
				return false
			}
		}
		return d.Roof == "gable" && d.DormerFrom >= wall+300 && d.DormerTo <= d.Width-d.Skew-wall-300 && d.DormerTo-d.DormerFrom >= 2*wall+1000 &&
			(d.DormerSetback == d.Setback || d.DormerSetback+wall+100 <= d.Setback) && d.tan() > slope &&
			front > d.eaves()+float64(d.DormerSetback)*d.tan()+leastFront &&
			sides > float64(d.Setback+wall+100) && ridge < float64(d.Depth/2-200) &&
			(d.Dormer != "hip" || d.DormerOverhang == d.DormerVerge && float64(d.DormerSetback+(d.DormerTo-d.DormerFrom)/2+100) < ridge)
	}
	return true
}

// whole reports whether every wall of a storey stands and is as high as it should be. Otherwise it is open.
func (d Design) whole(storey string) bool {
	for id := range d.Walls {
		if strings.HasPrefix(id, "w-"+storey+"-") {
			return false
		}
	}
	return true
}

// Build writes the files of the house.
func (d Design) Build(t testing.TB) *House {
	t.Helper()
	files, err := d.Files()
	if err != nil {
		t.Fatal(err)
	}
	return &House{Memory: storage.NewMemory(files), t: t}
}

type object = map[string]any

// draft collects the files of a house.
type draft struct {
	Design
	rows []object
}

func (d *draft) add(row object) {
	full := object{"id": fmt.Sprintf("o-survey-%d", len(d.rows)+1), "source": "survey", "sigma": 1}
	maps.Copy(full, row)
	d.rows = append(d.rows, full)
}

func (d *draft) dimension(target, param string, value int) {
	d.add(object{"kind": "dimension", "target": target, "param": param, "value": value})
}

// place measures where a point lies and returns its line in the file.
func (d *draft) place(id, kind string, at ...float64) object {
	for i := range at {
		at[i] = plane.R1(at[i])
	}
	d.add(object{"kind": "coordinate", "at": id, "value": at})
	return object{"id": id, "kind": kind}
}

// level is one storey.
type level struct {
	*draft
	name                           string
	attic                          bool
	outline                        []string // names of its corners
	beside                         []string // edges of windows, on the first side of the outline
	points, rooms, walls, openings []object
}

func (l *level) ring(name string, r plane.Ring) (names []string) {
	for i, p := range r {
		names = append(names, fmt.Sprintf("p-%s-%s-%d", l.name, name, i+1))
		l.points = append(l.points, l.place(names[i], "corner", p[0], p[1]))
	}
	return names
}

// room has a level ceiling, 300 mm below the next floor or, in the attic, below the roof, or one that follows the roof.
func (l *level) room(letter string, r plane.Ring) (id string, corners []string) {
	id, corners = "r-"+l.name+"-"+letter, l.ring(letter, r)
	ceiling, height := "level", l.Height-300
	switch {
	case l.attic && l.Low:
		height = l.Knee - 100
	case l.attic:
		ceiling = "roof"
	}
	l.rooms = append(l.rooms, object{"id": id, "name": "Room " + l.name + letter, "type": "core:room", "lod": 2, "boundary": corners,
		"floor": object{"surface": "level"}, "ceiling": object{"surface": ceiling}})
	l.add(object{"kind": "constraint", "relation": "level", "target": object{"room": id, "surface": "floor"}, "to": "s-" + l.name})
	if ceiling == "level" {
		l.add(object{"kind": "constraint", "relation": "level", "target": object{"room": id, "surface": "ceiling"}})
		l.add(object{"kind": "clear_height", "at": corners[0], "value": height})
	}
	return id, corners
}

func edge(of, id, from, to string) object { return object{of: id, "edge": []string{from, to}} }

// wall stands between a room and another one or a side of the outline.
func (l *level) wall(inside, beyond object) (id string) {
	id = fmt.Sprintf("w-%s-%d", l.name, len(l.walls)+1)
	w := object{"id": id, "type": "core:wall", "faces": []object{inside, beyond}}
	if l.attic || beyond["outline"] != nil {
		w["top"] = "roof"
	}
	switch state := l.Walls[id]; state {
	case "":
	case "low":
		w["top"] = "height"
		height := l.Height - 400
		if l.attic {
			height = l.Knee - 100
			if l.Roof != "hip" { // its left and right walls stand at the edge of the roof
				height += int(float64(l.Setback) * l.tan())
			}
		}
		l.dimension(id, "height", max(height, 100))
	default:
		w["state"] = state
	}
	l.walls = append(l.walls, w)
	return id
}

// window lies in the middle of a wall in the front, between two corners of its room, and in the attic below the dormer.
func (l *level) window(wall string, from, to string, a, b plane.P2) {
	at := plane.Mid(a, b)
	if l.attic {
		at[0] = float64(l.DormerFrom+l.DormerTo) / 2
	}
	if l.Window == 0 || l.attic && l.Dormer == "" || min(at[0]-a[0], b[0]-at[0]) < float64(l.Window/2+200) {
		return
	}
	id := "op" + wall[1:]
	var inside []string
	for i, side := range []float64{-0.5, 0.5} {
		x, y := at[0]+side*float64(l.Window), at[1]
		name := fmt.Sprintf("p-%s-jamb-%d", wall[2:], i+1)
		point := l.place(name, "opening_edge", x, y)
		point["on"] = []string{from, to}
		l.points, inside = append(l.points, point), append(inside, name)
		if l.Jambs != 0 && !l.attic {
			name = fmt.Sprintf("p-%s-outer-%d", wall[2:], i+1)
			point = l.place(name, "opening_edge", x, -float64(l.Jambs))
			point["on"] = l.outline[:2]
			l.points, l.beside = append(l.points, point), append(l.beside, name)
		}
	}
	l.openings = append(l.openings, object{"id": id, "type": "core:window", "host": wall, "reference": "finished", "jambs": object{"inside": inside}})
	sill := l.sill(l.attic)
	l.dimension(id, "height", head-sill)
	l.dimension(id, "sill_height", sill)
}

// outlines gives the outside of a storey and the insides of its rooms.
func (d Design) outlines(name string) (outer plane.Ring, rooms []plane.Ring) {
	w, h, t := float64(d.Width), float64(d.Depth), float64(d.Wall)
	near, far := 0.0, h // front and back
	if name == "attic" {
		near, far = float64(d.Setback), h-float64(d.Setback)
	}
	right := func(y float64) float64 { return w - float64(d.Skew)*y/h }
	outer = plane.Ring{{0, near}, {right(near), near}, {right(far), far}, {0, far}}
	if name == "attic" && d.Dormer != "" {
		if from, to, front := float64(d.DormerFrom), float64(d.DormerTo), float64(d.DormerSetback); front < near {
			outer = slices.Insert(outer, 1, plane.P2{from, near}, plane.P2{from, front}, plane.P2{to, front}, plane.P2{to, near})
		}
	}
	inward := make([]float64, len(outer))
	for i := range inward {
		inward[i] = -t
	}
	inner := outer.Offset(inward)
	switch {
	case d.Split != 0 && len(inner) == 4:
		const half = 60 // of the wall between them
		x := float64(d.Split)
		rooms = []plane.Ring{{inner[0], {x - half, inner[0][1]}, {x - half, inner[2][1]}, inner[3]}, {{x + half, inner[0][1]}, inner[1], inner[2], {x + half, inner[2][1]}}}
	default:
		rooms = []plane.Ring{inner}
	}
	if name == "1" && d.WingWidth != 0 {
		end, from := w+float64(d.WingWidth), float64(d.WingFrom)
		back := from + float64(d.WingDepth)
		// in front of the wing and behind it the wall of the house looks outside
		last := &rooms[len(rooms)-1]
		outer = plane.Ring{{0, 0}}
		if from > 0 {
			outer = append(outer, plane.P2{w, 0}, plane.P2{w, from})
			*last = slices.Insert(*last, 2, plane.P2{w - t, from})
		}
		outer = append(outer, plane.P2{end, from}, plane.P2{end, back})
		if back < h {
			outer = append(outer, plane.P2{w, back}, plane.P2{w, h})
			*last = slices.Insert(*last, len(*last)-2, plane.P2{w - t, back})
		}
		outer = append(outer, plane.P2{0, h})
		rooms = append(rooms, plane.Ring{{w, from + t}, {end - t, from + t}, {end - t, back - t}, {w, back - t}})
	}
	return outer, rooms
}

func (d *draft) level(name string) object {
	l := &level{draft: d, name: name, attic: name == "attic"}
	outer, rings := d.outlines(name)
	l.outline = l.ring("out", outer)
	var ids []string
	var corners [][]string
	for i, r := range rings {
		id, names := l.room(string(rune('a'+i)), r)
		ids, corners = append(ids, id), append(corners, names)
	}
	inside := func(room, side int) object {
		return edge("room", ids[room], corners[room][side], corners[room][(side+1)%len(corners[room])])
	}
	outside := func(side int) object {
		return edge("outline", "s-"+name, l.outline[side], l.outline[(side+1)%len(outer)])
	}
	front := func(room, side int, wall string) {
		l.window(wall, corners[room][side], corners[room][side+1], rings[room][side], rings[room][side+1])
	}
	wing, bay := d.WingWidth != 0 && name == "1", l.attic && len(outer) == 8
	split := d.Split != 0 && !bay
	n, right := len(outer), 0
	if split {
		right = 1
		front(0, 0, l.wall(inside(0, 0), outside(0)))
		l.wall(inside(0, 1), inside(1, len(corners[1])-1))
		l.wall(inside(0, 2), outside(n-2))
		l.wall(inside(0, 3), outside(n-1))
	} else if !bay {
		l.wall(inside(0, len(corners[0])-1), outside(n-1))
	}
	switch {
	case bay:
		for i := range outer {
			if w := l.wall(inside(0, i), outside(i)); i == 2 {
				front(0, i, w)
			}
		}
	case wing:
		front(right, 0, l.wall(inside(right, 0), outside(0)))
		side, first := 1, 0 // of the room, and of the outline at the front of the wing
		if d.WingFrom > 0 {
			l.wall(inside(right, 1), outside(1))
			side, first = 2, 2
		}
		l.wall(inside(right, side), inside(right+1, 3))
		if d.WingFrom+d.WingDepth < d.Depth {
			l.wall(inside(right, side+1), outside(first+3))
		}
		l.wall(inside(right, len(corners[right])-2), outside(n-2))
		front(right+1, 0, l.wall(inside(right+1, 0), outside(first)))
		l.wall(inside(right+1, 1), outside(first+1))
		l.wall(inside(right+1, 2), outside(first+2))
	default:
		front(right, 0, l.wall(inside(right, 0), outside(0)))
		l.wall(inside(right, 1), outside(1))
		l.wall(inside(right, 2), outside(2))
	}
	return object{"storey": object{"id": "s-" + name, "outline": slices.Insert(slices.Clone(l.outline), 1, l.beside...)},
		"rooms": l.rooms, "walls": l.walls, "openings": append([]object{}, l.openings...), "points": l.points}
}

// slope is a plane of a roof with its corners, counter-clockwise.
type slope struct {
	id      string
	corners []plane.P3
}

func (d Design) mainRoof() []slope {
	w, h := float64(d.Width), float64(d.Depth)
	x1, x2, y1, y2 := -float64(d.Verge), w+float64(d.Verge), -float64(d.Overhang), h+float64(d.Overhang)
	if d.Roof == "hip" { // the same all around, or the corners would not lie on the diagonal
		x1, x2 = y1, w-y1
	}
	z := func(y float64) float64 { return d.eaves() + y*d.tan() }
	middle := h / 2
	low, high := z(y1), z(middle)
	switch d.Roof {
	case "gable":
		return []slope{
			{"south", []plane.P3{{x1, y1, low}, {x2, y1, low}, {x2, middle, high}, {x1, middle, high}}},
			{"north", []plane.P3{{x1, middle, high}, {x2, middle, high}, {x2, y2, low}, {x1, y2, low}}},
		}
	case "hip":
		a, b := plane.P3{middle, middle, high}, plane.P3{w - middle, middle, high}
		c := []plane.P3{{x1, y1, low}, {x2, y1, low}, {x2, y2, low}, {x1, y2, low}}
		return []slope{{"south", []plane.P3{c[0], c[1], b, a}}, {"east", []plane.P3{c[1], c[2], b}}, {"north", []plane.P3{c[2], c[3], a, b}}, {"west", []plane.P3{c[3], c[0], a}}}
	}
	return []slope{{"south", []plane.P3{{x1, y1, z(y1)}, {x2, y1, z(y1)}, {x2, y2, z(y2)}, {x1, y2, z(y2)}}}}
}

func (d Design) dormerRoof() []slope {
	front, rise, sides, ridge := d.dormer()
	x1, x2 := float64(d.DormerFrom-d.DormerVerge), float64(d.DormerTo+d.DormerVerge)
	y1 := float64(d.DormerSetback - d.DormerOverhang)
	if d.Dormer == "shed" {
		low, high := front-float64(d.DormerOverhang)*rise, front+(sides-float64(d.DormerSetback))*rise
		return []slope{{"top", []plane.P3{{x1, y1, low}, {x2, y1, low}, {x2, sides, high}, {x1, sides, high}}}}
	}
	low, high, middle := front-float64(d.DormerVerge)*rise, front+float64(d.DormerTo-d.DormerFrom)/2*rise, (x1+x2)/2
	if d.Dormer == "hip" {
		top := float64(d.DormerSetback) + float64(d.DormerTo-d.DormerFrom)/2
		return []slope{
			{"front", []plane.P3{{x1, y1, low}, {x2, y1, low}, {middle, top, high}}},
			{"left", []plane.P3{{x1, y1, low}, {middle, top, high}, {middle, ridge, high}, {x1, sides, low}}},
			{"right", []plane.P3{{middle, top, high}, {x2, y1, low}, {x2, sides, low}, {middle, ridge, high}}},
		}
	}
	return []slope{
		{"left", []plane.P3{{x1, y1, low}, {middle, y1, high}, {middle, ridge, high}, {x1, sides, low}}},
		{"right", []plane.P3{{middle, y1, high}, {x2, y1, low}, {x2, sides, low}, {middle, ridge, high}}},
	}
}

// oddDormer are level roofs of a dormer, each a roof of its own: one that ends short of the main roof, two in steps with the
// higher one behind, one that is steeper at the back, one that is narrower there, or one with a higher part in its middle.
func (d Design) oddDormer() []slope {
	front, _, _, _ := d.dormer()
	x1, x2, y1 := float64(d.DormerFrom), float64(d.DormerTo), float64(d.DormerSetback-d.DormerOverhang)
	meets := func(z float64) float64 { return (z - d.eaves()) / d.tan() }
	level := func(id string, x1, x2, y1, y2, z float64) slope {
		return slope{id, []plane.P3{{x1, y1, z}, {x2, y1, z}, {x2, y2, z}, {x1, y2, z}}}
	}
	end := meets(front)
	switch d.DormerShape {
	case "short":
		return []slope{level("top", x1, x2, y1, end-300, front)}
	case "steps":
		return []slope{level("top", x1, x2, y1, end-200, front), level("back", x1, x2, end-200, meets(front+600), front+600)}
	case "bent":
		from, rise := end-400, d.tan()/2
		to := (front - from*rise - d.eaves()) / (d.tan() - rise)
		high := front + (to-from)*rise
		return []slope{level("top", x1, x2, y1, from, front), {"back", []plane.P3{{x1, from, front}, {x2, from, front}, {x2, to, high}, {x1, to, high}}}}
	case "narrow":
		return []slope{{"top", []plane.P3{{x1, y1, front}, {x2, y1, front}, {x2 - 450, end, front}, {x1 + 450, end, front}}}}
	default:
		return []slope{level("top", x1, x2, y1, end, front), level("tower", x1+800, x2-800, y1, meets(front+600), front+600)}
	}
}

func (d Design) wingRoof() []slope {
	x1, x2 := float64(d.Width), float64(d.Width+d.WingWidth+d.Verge)
	y1, y2 := float64(d.WingFrom-d.Overhang), float64(d.WingFrom+d.WingDepth+d.Overhang)
	low := float64(d.Height+d.WingRaise) + 100 // room for the ceiling below it
	if d.WingRoof == "gable" {
		tan := d.tan()
		if tan == 0 {
			tan = gableSlope
		}
		low += wingThick*(math.Hypot(1, tan)-1) - float64(d.Overhang)*tan
		middle := (y1 + y2) / 2
		high := low + (middle-y1)*tan
		return []slope{
			{"south", []plane.P3{{x1, y1, low}, {x2, y1, low}, {x2, middle, high}, {x1, middle, high}}},
			{"north", []plane.P3{{x1, middle, high}, {x2, middle, high}, {x2, y2, low}, {x1, y2, low}}},
		}
	}
	high := low + (x2-x1)*0.1
	return []slope{{"top", []plane.P3{{x1, y1, high}, {x2, y1, low}, {x2, y2, low}, {x1, y2, high}}}}
}

// Files are the files of the house, as somebody would have measured and written them.
func (d Design) Files() (map[string][]byte, error) {
	if !d.Possible() {
		return nil, fmt.Errorf("the parts of this house do not fit together: %#v", d)
	}
	f := &draft{Design: d}
	content := map[string]any{
		"nosquare.yaml": object{"schema": 1, "nosquare": ">=0.1,<0.2", "locale": "en", "instruments": object{"laser": object{"sigma": 3}}},
	}
	names := []string{}
	for i := range d.Storeys {
		names = append(names, strconv.Itoa(i+1))
	}
	if d.Attic {
		names = append(names, "attic")
	}
	var storeys []object
	for i, name := range names {
		storeys = append(storeys, object{"id": "s-" + name, "name": "Storey " + name})
		content["model/storeys/"+name+".yaml"] = f.level(name)
		if i > 0 {
			f.add(object{"kind": "level_transfer", "from": "s-1", "to": "s-" + name, "value": i * d.Height})
		}
	}
	building := object{"building": object{"id": "bldg-invented", "name": "Invented house",
		"datum": object{"point": "p-1-out-1", "x_axis_to": "p-1-out-2", "storey": "s-1"}}, "storeys": storeys}
	content["model/building.yaml"] = building

	var points, elements []object
	roof := func(id string, thick int, slopes []slope) {
		var planes []object
		known := map[plane.P3]string{} // neighbours share their corners
		for _, s := range slopes {
			var corners []string
			for _, p := range s.corners {
				if known[p] == "" {
					known[p] = fmt.Sprintf("p-%s-%d", id[2:], len(known)+1)
					points = append(points, f.place(known[p], "roof", p[0], p[1], p[2]))
				}
				corners = append(corners, known[p])
			}
			planes = append(planes, object{"id": s.id, "points": corners})
		}
		elements = append(elements, object{"id": id, "type": "core:roof", "planes": planes})
		f.dimension(id, "thickness", thick)
	}
	roof("e-roof", d.Thick, d.mainRoof())
	switch {
	case d.DormerShape != "":
		roof("e-dormer", dormerThick, d.oddDormer()[:1])
		for _, s := range d.oddDormer()[1:] {
			roof("e-dormer-"+s.id, dormerThick, []slope{s})
		}
	case d.Dormer != "":
		roof("e-dormer", dormerThick, d.dormerRoof())
	}
	if d.WingWidth != 0 {
		roof("e-wing", wingThick, d.wingRoof())
	}
	flat := func(id string, over, z float64) {
		w, h := float64(d.Width), float64(d.Depth)
		roof(id, wingThick, []slope{{"top", []plane.P3{{-over, -over, z}, {w + over, -over, z}, {w + over, h + over, z}, {-over, h + over, z}}}})
	}
	if d.Lean != 0 {
		x1, x2, y1, y2 := -float64(d.Lean), float64(d.LeanInto), float64(d.Depth/4), float64(d.Depth*3/4)
		high := float64(d.LeanAt)
		low := high - (x2-x1)*0.1
		roof("e-lean", wingThick, []slope{{"top", []plane.P3{{x1, y1, low}, {x2, y1, high}, {x2, y2, high}, {x1, y2, low}}}})
		if d.LeanState != "" {
			elements[len(elements)-1]["state"] = d.LeanState
		}
	}
	if d.Over != "" {
		flat("e-over", 500, float64(d.OverAt))
		elements[len(elements)-1]["state"] = d.Over
	}
	if d.Through != 0 {
		flat("e-low", 1000, float64((d.Storeys-1)*d.Height+d.Through+wingThick))
	}
	if d.Panels != 0 {
		elements = append(elements, object{"id": "e-panels", "type": "core:solar_panels", "state": "planned", "panels": object{
			"roof": "e-roof", "plane": "south", "size": []int{d.Panels, 1762}, "power": 440, "upright": true, "gap": 20, "edge": 300, "clearance": 200}})
	}
	content["model/elements/roof.yaml"] = object{"points": points, "elements": elements}

	if g := float64(d.Garden); g != 0 {
		var stones []string
		points = nil
		for i, p := range (plane.Ring{{-g, -g}, {float64(d.Width+d.WingWidth) + g, -g * 0.8}, {float64(d.Width+d.WingWidth) + g*0.9, float64(d.Depth) + g}, {-g * 0.7, float64(d.Depth) + g}}) {
			stones = append(stones, fmt.Sprintf("p-stone-%d", i+1))
			points = append(points, f.place(stones[i], "boundary_stone", p[0], p[1]))
		}
		content["model/plot.yaml"] = object{"plot": object{"id": "plot-1", "name": "Garden", "boundary": stones}, "points": points}
	}

	files := map[string][]byte{}
	for name, value := range content {
		node, err := canon.FromValue(value)
		if err != nil {
			return nil, err
		}
		files[name] = node.YAML()
	}
	var rows []*canon.Node
	for _, row := range f.rows {
		node, err := canon.FromValue(row)
		if err != nil {
			return nil, err
		}
		rows = append(rows, node)
	}
	files["observations/survey.jsonl"] = canon.JSONL(rows)
	return files, nil
}
