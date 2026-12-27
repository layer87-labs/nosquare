// Package estate makes up large old houses, as untidy as people measure and draw them: two wings with roofs that meet in
// valleys, a dormer, a cross gable, chimneys, rafters, solar panels on every side, a plot on a slope. Nothing in them is
// taken from a real house. Their points lie some millimetres beside where they should be, planes overlap or leave gaps,
// heights are missing. Whatever comes out has to open, see TestEveryInventedHouseOpens in geometry. The houses of
// internal/houses are the opposite: exact, and rules have to hold in them.
package estate

import (
	"fmt"
	"maps"
	"math"
	"math/rand/v2"

	"github.com/layer87-labs/nosquare/canon"
)

type (
	object = map[string]any
	list   = []any
	point  = [2]float64
)

type house struct {
	*rand.Rand
	rows     []object
	content  map[string]any
	rough    float64 // mm by which points are off
	elements list
	points   list

	w, d, ridge float64 // of the main part: width, depth, and where the ridge is
	wall        float64
	tan         float64
	eaves, over float64 // height of the roof above the outer face of the wall in front, and its overhang
	verge       float64
	storeys     []string
	level       map[string]float64
	rooms       map[string][]room
	planes      []plane
}

type room struct {
	id      string
	corners []string
	at      []point
}

type plane struct {
	roof, id string
	edge     [2]string
	corners  [][3]float64
}

func (h *house) chance(percent int) bool           { return h.IntN(100) < percent }
func (h *house) between(low, high float64) float64 { return math.Round(low + h.Float64()*(high-low)) }
func (h *house) pick(from ...float64) float64      { return from[h.IntN(len(from))] }

// off is a number that is a little wrong.
func (h *house) off(x float64) float64 {
	switch h.IntN(4) {
	case 0:
		return math.Round(x)
	case 1:
		return math.Round((x+h.NormFloat64()*h.rough)*10) / 10
	}
	return math.Round(x + h.NormFloat64()*h.rough)
}

func (h *house) row(row object) {
	full := object{"id": fmt.Sprintf("o-survey-%d", len(h.rows)+1), "source": "assumption", "sigma": 30}
	maps.Copy(full, row)
	h.rows = append(h.rows, full)
}

func (h *house) size(target, param string, value float64) {
	h.row(object{"kind": "dimension", "target": target, "param": param, "value": math.Round(value)})
}

func (h *house) at(id string, value ...float64) {
	for i := range value {
		value[i] = h.off(value[i])
	}
	h.row(object{"kind": "coordinate", "at": id, "value": value})
}

func (h *house) point(id, kind string, value ...float64) object {
	h.at(id, value...)
	return object{"id": id, "kind": kind}
}

func (h *house) add(e object) { h.elements = append(h.elements, e) }

// Files are the files of the house of a number. They are the same ones on every machine.
func Files(seed uint64) (map[string][]byte, error) {
	h := &house{Rand: rand.New(rand.NewPCG(seed, 265)), content: map[string]any{}, level: map[string]float64{}, rooms: map[string][]room{}}
	h.rough = h.pick(0, 0, 0.5, 3, 10, 40)
	h.w, h.d, h.wall = h.between(8000, 14000), h.between(7000, 11000), h.between(200, 450)
	h.ridge = h.d/2 + h.pick(0, 0, h.between(-600, 600))
	h.tan = math.Tan(h.pick(45, 45, 45, 38, 52) * math.Pi / 180)
	h.over, h.verge = h.pick(0, 50, 300, 600), h.pick(0, 50, 300)
	h.storeys = []string{"ground", "upper", "attic"}
	h.house()
	h.roofs()
	h.members()
	h.things()
	h.solar()
	h.technology()
	h.plot()
	return h.files()
}

func (h *house) files() (map[string][]byte, error) {
	h.content["nosquare.yaml"] = object{"schema": 1, "nosquare": ">=0.1", "locale": "en", "instruments": object{"laser": object{"sigma": 3}}}
	h.content["model/elements/house.yaml"] = object{"points": h.points, "elements": h.elements}
	files := map[string][]byte{}
	for name, value := range h.content {
		node, err := canon.FromValue(value)
		if err != nil {
			return nil, err
		}
		files[name] = node.YAML()
	}
	var rows []*canon.Node
	for _, row := range h.rows {
		node, err := canon.FromValue(row)
		if err != nil {
			return nil, err
		}
		rows = append(rows, node)
	}
	files["observations/told.jsonl"] = canon.JSONL(rows)
	return files, nil
}

// house has two rows of rooms on every storey.
func (h *house) house() {
	var storeys list
	height := h.between(2500, 3000)
	for i, name := range h.storeys {
		h.level[name] = float64(i) * height
		storeys = append(storeys, object{"id": "s-" + name, "name": name})
		unknown := i > 0 && h.chance(20)
		if i > 0 && !unknown {
			h.row(object{"kind": "level_transfer", "from": "s-ground", "to": "s-" + name, "value": h.off(float64(i) * height)})
		}
		h.storey(name, height, unknown)
	}
	knee := h.pick(300, 800, 1200, 1600)
	h.eaves = h.level["attic"] + knee
	h.content["model/building.yaml"] = object{
		"building": object{"id": "bldg-estate", "name": "Invented estate", "datum": object{"point": "p-ground-x1", "x_axis_to": "p-ground-x2", "storey": "s-ground"}},
		"storeys":  storeys,
		"build_ups": list{object{"id": "b-roof", "name": "Roof", "layers": list{
			object{"id": "boards", "function": "boards", "material": "spruce"}, object{"id": "rafters", "function": "rafters", "material": "spruce", "between": "air"},
			object{"id": "battens", "function": "battens", "material": "spruce", "between": "air"}, object{"id": "tiles", "function": "covering", "material": "clay tiles"}}}},
	}
	for _, x := range []struct {
		layer string
		thick float64
	}{{"boards", 20}, {"rafters", h.between(120, 220)}, {"battens", 40}, {"tiles", 50}} {
		if !h.chance(3) {
			h.size("b-roof/"+x.layer, "thickness", x.thick)
		}
	}
}

func (h *house) storey(name string, height float64, unknown bool) {
	attic := name == "attic"
	back := h.d
	if attic && h.chance(30) { // smaller than what is below
		back -= h.between(500, 1500)
	}
	var points, rooms, walls, openings list
	outline := []string{}
	for i, p := range []point{{0, 0}, {h.w, 0}, {h.w, back}, {0, back}} {
		id := fmt.Sprintf("p-%s-x%d", name, i+1)
		points, outline = append(points, h.point(id, "outline", p[0], p[1])), append(outline, id)
	}
	const half = 60
	columns := []float64{0}
	for range 1 + h.IntN(2) {
		columns = append(columns, columns[len(columns)-1]+h.between(3200, h.w/2-1000))
	}
	columns = append(columns, h.w)
	middle := h.d/2 + h.between(-800, 800)
	unplaced := attic && h.chance(15)
	grid := [2][]room{}
	for r := range 2 {
		for c := range len(columns) - 1 {
			x1, x2, y1, y2 := columns[c]+half, columns[c+1]-half, h.wall, middle-half
			if r == 1 {
				y1, y2 = middle+half, back-h.wall
			}
			if c == 0 {
				x1 = h.wall
			}
			if c == len(columns)-2 {
				x2 = h.w - h.wall
			}
			x := room{id: fmt.Sprintf("r-%s-%d-%d", name, r+1, c+1), at: []point{{x1, y1}, {x2, y1}, {x2, y2}, {x1, y2}}}
			for i, p := range x.at {
				id := fmt.Sprintf("p-%s-%d-%d-%d", name, r+1, c+1, i+1)
				if unplaced && r == 1 {
					points = append(points, object{"id": id, "kind": "corner"})
				} else {
					points = append(points, h.point(id, "corner", p[0], p[1]))
				}
				x.corners = append(x.corners, id)
			}
			ceiling := "level"
			if attic {
				ceiling = "roof"
			}
			kind := "core:room"
			if name == "upper" && r == 1 && c == 0 && h.chance(30) {
				kind = "core:terrace"
			}
			rooms = append(rooms, object{"id": x.id, "name": x.id[2:], "type": kind, "lod": 2, "boundary": x.corners, "floor": object{"surface": "level"}, "ceiling": object{"surface": ceiling}})
			if !h.chance(5) {
				h.row(object{"kind": "constraint", "relation": "level", "target": object{"room": x.id, "surface": "floor"}, "to": "s-" + name})
			}
			if !h.chance(10) {
				h.row(object{"kind": "clear_height", "at": x.corners[0], "value": height - 250})
			}
			grid[r] = append(grid[r], x)
		}
	}
	h.rooms[name] = append(append([]room{}, grid[0]...), grid[1]...)
	inside := func(x room, side int) object {
		return object{"room": x.id, "edge": list{x.corners[side], x.corners[(side+1)%4]}}
	}
	outside := func(side int) object {
		return object{"outline": "s-" + name, "edge": list{outline[side], outline[(side+1)%4]}}
	}
	wall := func(x room, side int, a, b object) {
		id := fmt.Sprintf("w-%s-%d", name, len(walls)+1)
		w := object{"id": id, "type": "core:wall", "faces": list{a, b}}
		if attic || b["outline"] != nil {
			w["top"] = "roof"
		}
		if attic && h.chance(35) {
			switch h.IntN(3) {
			case 0:
				w["state"] = "removed"
			case 1:
				w["state"] = "planned"
			case 2:
				w["top"] = "height"
				h.size(id, "height", h.between(300, 2200))
			}
		}
		walls = append(walls, w)
		if p, q := x.at[side], x.at[(side+1)%4]; h.chance(45) && !(unplaced) {
			var jambs list
			length := math.Hypot(q[0]-p[0], q[1]-p[1])
			width := h.between(700, 1200)
			from := h.between(100, max(length-width-100, 101))
			for i, s := range []float64{from, from + width} {
				j := fmt.Sprintf("p-%s-j%d-%d", name, len(walls), i+1)
				o := h.point(j, "opening_edge", p[0]+(q[0]-p[0])*s/length, p[1]+(q[1]-p[1])*s/length)
				o["on"] = list{x.corners[side], x.corners[(side+1)%4]}
				points, jambs = append(points, o), append(jambs, j)
			}
			o, sill := "op"+id[1:], h.pick(0, 0, 900)
			kind := "core:door"
			if b["outline"] != nil {
				kind = "core:window"
			}
			openings = append(openings, object{"id": o, "type": kind, "host": id, "reference": "finished", "jambs": object{"inside": jambs}})
			h.size(o, "height", h.pick(1100, 2000))
			h.size(o, "sill_height", sill)
		}
	}
	last := len(grid[0]) - 1
	for c := range grid[0] {
		wall(grid[0][c], 0, inside(grid[0][c], 0), outside(0))
		wall(grid[1][c], 2, inside(grid[1][c], 2), outside(2))
		wall(grid[0][c], 2, inside(grid[0][c], 2), inside(grid[1][c], 0))
		if c < last {
			wall(grid[0][c], 1, inside(grid[0][c], 1), inside(grid[0][c+1], 3))
			wall(grid[1][c], 1, inside(grid[1][c], 1), inside(grid[1][c+1], 3))
		}
	}
	for r := range 2 {
		wall(grid[r][last], 1, inside(grid[r][last], 1), outside(1))
		wall(grid[r][0], 3, inside(grid[r][0], 3), outside(3))
	}
	if openings == nil {
		openings = list{}
	}
	h.content["model/storeys/"+name+".yaml"] = object{"storey": object{"id": "s-" + name, "outline": outline}, "rooms": rooms, "walls": walls, "openings": openings, "points": points}
}

type sheet struct {
	id      string
	corners []point
	z       func(point) float64
}

// roof enters planes with all their corners. Neighbours share a corner, or have one each a little apart.
func (h *house) roof(id string, thickness float64, sheets ...sheet) {
	var planes list
	known := map[string]string{}
	apart := h.chance(25)
	for _, s := range sheets {
		var corners list
		var at [][3]float64
		for _, p := range s.corners {
			key := fmt.Sprintf("%.0f %.0f", p[0], p[1])
			if apart {
				key += s.id
			}
			if known[key] == "" {
				known[key] = fmt.Sprintf("p-%s-%d", id[2:], len(known)+1)
				h.points = append(h.points, h.point(known[key], "roof", p[0], p[1], s.z(p)))
			}
			corners, at = append(corners, known[key]), append(at, [3]float64{p[0], p[1], s.z(p)})
		}
		planes = append(planes, object{"id": s.id, "points": corners})
		h.planes = append(h.planes, plane{id, s.id, [2]string{corners[0].(string), corners[1].(string)}, at})
	}
	e := object{"id": id, "type": "core:roof", "planes": planes}
	if thickness > 0 {
		h.size(id, "thickness", thickness)
	} else if thickness < 0 {
		e["build_up"] = "b-roof"
	}
	h.add(e)
}

func (h *house) thick() float64 { return h.pick(-1, -1, -1, 0, h.between(100, 400)) }

func (h *house) roofs() {
	south := func(p point) float64 { return h.eaves + p[1]*h.tan }
	top := south(point{0, h.ridge})
	north := func(p point) float64 { return top - (p[1]-h.ridge)*h.tan }
	x0, x3, y0, y3 := -h.verge, h.w+h.verge, -h.over, h.d+h.over
	var main []sheet

	// in front: four pieces around a shed dormer
	x1, x2 := h.between(300, h.w/2-500), 0.0
	if h.chance(30) {
		x1 = x0 + h.between(5, 200) // eaves of some cm
	}
	x2 = x1 + h.between(1800, h.w/2)
	if h.chance(30) {
		x2 = x3 - h.between(5, 200)
	}
	x2 = min(x2, x3-5)
	front, slope := h.pick(0, 200, 800, h.wall), math.Tan(8*math.Pi/180)
	face := h.level["attic"] + h.between(2100, 2700)
	if face < south(point{0, front})+300 {
		face = south(point{0, front}) + h.between(300, 1500)
	}
	end := (face - front*slope - h.eaves) / (h.tan - slope)
	if end > h.ridge-50 { // the narrow piece above it
		end = h.ridge - h.between(20, 400)
		slope = (south(point{0, end}) - face) / (end - front)
	}
	shed := func(p point) float64 { return face + (p[1]-front)*slope }
	dormer := h.chance(85) && end > front+300
	var out float64
	if dormer {
		out = front - h.pick(0, 0, 60, 300, 600)
		side := h.pick(0, 0, 0, 100, 300)
		main = append(main,
			sheet{"left", []point{{x0, y0}, {x1, y0}, {x1, end}, {x1, h.ridge}, {x0, h.ridge}}, south},
			sheet{"right", []point{{x2, y0}, {x3, y0}, {x3, h.ridge}, {x2, h.ridge}, {x2, end}}, south},
			sheet{"above", []point{{x1, end}, {x2, end}, {x2, h.ridge}, {x1, h.ridge}}, south})
		if front > y0+20 {
			main = append(main, sheet{"below", []point{{x1, y0}, {x2, y0}, {x2, front}, {x1, front}}, south})
		}
		lid := sheet{"dormer", []point{{x1 - side, out}, {x2 + side, out}, {x2 + side, end}, {x1 - side, end}}, shed}
		if h.chance(50) {
			main = append(main, lid)
		} else {
			defer h.roof("e-dormer", h.thick(), lid)
		}
	} else {
		main = append(main, sheet{"left", []point{{x0, y0}, {x3, y0}, {x3, h.ridge}, {x0, h.ridge}}, south})
	}

	// at the back: a cross gable whose planes run up to the ridge
	if h.chance(85) {
		half := h.between(1500, min(h.w/2, h.d-h.ridge)-100)
		cx := h.between(half+100, h.w-half-100)
		if h.chance(30) {
			cx = x0 + half + h.between(5, 150)
		}
		tan := h.tan * h.pick(1, 1, 1, 0.9)
		valley := h.ridge + half*tan/h.tan
		far := h.d + h.pick(0, 300, 1500)
		west := func(p point) float64 { return top - math.Abs(p[0]-cx)*tan }
		cut := func(x float64) []point { // from the ridge down to the eaves
			if valley < y3-10 {
				return []point{{x, valley}, {x, y3}}
			}
			return []point{{x, y3}}
		}
		l, r := cut(cx-half), cut(cx+half)
		left := append([]point{{x0, h.ridge}, {cx, h.ridge}}, l...)
		right := append([]point{{cx, h.ridge}, {x3, h.ridge}, {x3, y3}}, r[len(r)-1])
		if len(r) == 2 {
			right = append(right, r[0])
		}
		main = append(main, sheet{"north-west", append(left, point{x0, y3}), north}, sheet{"north-east", right, north})
		gable := []sheet{
			{"cross-west", []point{{cx - half, far}, {cx, far}, {cx, h.ridge}, {cx - half, min(valley, y3)}}, west},
			{"cross-east", []point{{cx, far}, {cx + half, far}, {cx + half, min(valley, y3)}, {cx, h.ridge}}, west}}
		if h.chance(50) {
			main = append(main, gable...)
		} else {
			defer h.roof("e-cross", h.thick(), gable...)
		}
	} else {
		main = append(main, sheet{"north-west", []point{{x0, h.ridge}, {x3, h.ridge}, {x3, y3}, {x0, y3}}, north})
	}
	h.roof("e-main", h.thick(), main...)

	// a second wing, its planes end at the first one
	length, half := h.between(3000, 6000), h.between(1500, 3000)
	high := h.between(h.eaves+500, top-300)
	switch h.IntN(3) {
	case 0: // beside the gable
		my := h.between(half, h.d-half)
		x := h.w + h.pick(0, h.verge, -h.verge, 5, -5)
		z := func(p point) float64 { return high - math.Abs(p[1]-my)*h.tan }
		h.roof("e-wing", h.thick(), sheet{"south", []point{{x, my - half}, {x + length, my - half}, {x + length, my}, {x, my}}, z},
			sheet{"north", []point{{x, my}, {x + length, my}, {x + length, my + half}, {x, my + half}}, z})
	case 1: // in front, up to the valleys
		cx := h.between(half-500, h.w-half+500)
		z := func(p point) float64 { return high - math.Abs(p[0]-cx)*h.tan }
		meets := (high - h.eaves) / h.tan
		foot := max(meets-half, y0)
		h.roof("e-wing", h.thick(), sheet{"west", []point{{cx - half, -length}, {cx, -length}, {cx, meets}, {cx - half, foot}}, z},
			sheet{"east", []point{{cx, -length}, {cx + half, -length}, {cx + half, foot}, {cx, meets}}, z})
	}
	if h.chance(50) { // above a terrace
		x, z := h.between(0, h.w-3000), h.between(2200, 2700)
		h.roof("e-terrace-roof", h.pick(0, 30, 100), sheet{"glass", []point{{x, -3500}, {x + 3000, -3500}, {x + 3000, 0}, {x, 0}}, func(p point) float64 { return z + p[1]*0.1 }})
	}
}

func (h *house) line(id, kind string, high, wide float64, extra object, at ...[3]float64) {
	var line list
	for i, p := range at {
		name := fmt.Sprintf("p-%s-%d", id[2:], i+1)
		h.points, line = append(h.points, h.point(name, "structure", p[0], p[1], p[2])), append(line, name)
	}
	e := object{"id": id, "type": kind, "line": line}
	maps.Copy(e, extra)
	if last, more := e["towards"].(point); more {
		name := "p-" + id[2:] + "-to"
		h.points, e["towards"] = append(h.points, h.point(name, "structure", last[0], last[1])), name
		h.size(id, "spacing", h.between(500, 900))
		if h.chance(60) {
			e["last"] = true
		}
	}
	h.add(e)
	h.size(id, "width", wide)
	h.size(id, "height", high)
}

// members are rafters in rows below every plane, some of them short, and the timber below them.
func (h *house) members() {
	for i, x := range h.planes {
		low, high := x.corners[0], x.corners[0]
		for _, c := range x.corners {
			if c[2] < low[2] {
				low = c
			}
			if c[2] > high[2] {
				high = c
			}
		}
		if !h.chance(70) || high[2]-low[2] < 300 || x.roof == "e-cross" || x.id[0] == 'c' {
			continue
		}
		wide := x.corners[1][0] - x.corners[0][0]
		if math.Abs(wide) < 200 {
			continue
		}
		down := h.between(80, 250)
		a, b := [3]float64{low[0] + 50, low[1], low[2] - down}, [3]float64{low[0] + 50, high[1], high[2] - down}
		if h.chance(40) { // ends at the valley or at the cross gable
			s := 0.3 + 0.6*h.Float64()
			b = [3]float64{a[0], a[1] + s*(b[1]-a[1]), a[2] + s*(b[2]-a[2])}
		}
		extra := object{}
		if h.chance(60) {
			extra["ends"] = []string{"plumb", "square"}[h.IntN(2)]
		}
		if !h.chance(25) {
			extra["towards"] = point{low[0] + 50 + wide*0.9, low[1]}
			if low[0] > high[0]-10 && low[0] > h.w/2 {
				extra["towards"] = point{low[0] - 50 - math.Abs(wide)*0.9, low[1]}
			}
		}
		h.line(fmt.Sprintf("e-rafter-%d", i+1), "core:rafter", h.between(120, 220), h.between(60, 120), extra, a, b)
	}
	for i := range 4 {
		if h.chance(60) {
			y := h.d * float64(i+1) / 5
			z := h.eaves + min(y, h.d-y)*h.tan - h.between(300, 700)
			h.line(fmt.Sprintf("e-purlin-%d", i+1), []string{"core:purlin", "core:beam"}[i%2], h.between(140, 240), h.between(100, 200), object{"level": []string{"top", "axis", "underside"}[h.IntN(3)]},
				[3]float64{-50, y, z}, [3]float64{h.w + 50, y, z})
		}
	}
	if h.chance(50) {
		h.line("e-post", "core:post", 140, 140, nil, [3]float64{h.w / 2, h.ridge, h.level["attic"]}, [3]float64{h.w / 2, h.ridge, h.eaves + h.ridge*h.tan - 500})
	}
}

func (h *house) place(id string, along, height, depth float64) {
	h.row(object{"kind": "position", "target": id, "along": math.Round(along), "height": math.Round(height), "depth": math.Round(depth)})
}

func edge(x room, side int) (object, string) {
	return object{"room": x.id, "edge": list{x.corners[side], x.corners[(side+1)%4]}}, x.corners[side]
}

// things are chimneys, windows in the roof and furniture.
func (h *house) things() {
	for i := range 2 {
		if !h.chance(80) {
			continue
		}
		x := h.rooms["ground"][h.IntN(len(h.rooms["ground"]))]
		id := fmt.Sprintf("e-chimney-%d", i+1)
		host, anchor := edge(x, h.IntN(4))
		h.add(object{"id": id, "type": "core:chimney", "passes": list{"s-ground", "s-upper", "s-attic"}, "placement": object{"host": host, "anchor": anchor}})
		h.place(id, h.between(300, 2500), 0, h.between(0, 300))
		h.size(id, "width", h.between(380, 700))
		h.size(id, "depth", h.between(380, 700))
		if h.chance(70) {
			h.size(id, "height", h.eaves+h.ridge*h.tan+h.between(-500, 1200))
		}
	}
	for i, x := range h.planes {
		for k := range h.IntN(3) {
			id := fmt.Sprintf("e-roof-window-%d-%d", i+1, k+1)
			h.add(object{"id": id, "type": "core:roof_window", "placement": object{"host": object{"element": x.roof, "edge": list{x.edge[0], x.edge[1]}}, "anchor": x.edge[0], "from": "slope"}})
			h.place(id, h.between(400, 3000), h.between(500, 3500), 0)
			h.size(id, "width", h.pick(550, 780, 1140))
			h.size(id, "height", h.pick(780, 1180, 1400))
		}
	}
	for _, name := range h.storeys {
		for i, x := range h.rooms[name] {
			if !h.chance(40) {
				continue
			}
			host, anchor := edge(x, h.IntN(4))
			id, kind := fmt.Sprintf("e-%s-thing-%d", name, i+1), []string{"table", "chair", "bed", "sofa", "corner-bench", "round-table", "wardrobe", "shelf"}[h.IntN(8)]
			h.add(object{"id": id, "type": "core:object", "object": kind, "state": "planned", "placement": object{"host": host, "anchor": anchor, "turn": h.pick(0, 90, 180, 33)}})
			h.place(id, h.between(500, 2500), h.pick(0, 0, 400), h.between(0, 1500))
		}
	}
}

// solar are panels on every side of the roof, each field with its own distances.
func (h *house) solar() {
	for i, x := range h.planes {
		if x.roof == "e-terrace-roof" || !h.chance(70) {
			continue
		}
		var without list
		for range h.IntN(4) {
			without = append(without, list{h.between(300, 4000), h.between(300, 4000)})
		}
		panels := object{"roof": x.roof, "plane": x.id, "size": list{1134, 1762}, "power": 440, "upright": h.chance(50), "gap": h.pick(0, 20), "edge": h.pick(0, 100, 300), "clearance": h.pick(0, 100, 300)}
		if without != nil {
			panels["without"] = without
		}
		h.add(object{"id": fmt.Sprintf("e-solar-%d", i+1), "type": "core:solar_panels", "state": "planned", "panels": panels})
	}
}

// technology is a unit in the attic, one on the terrace, and the planned lines between them.
func (h *house) technology() {
	var points, nodes, segments list
	node := func(id, kind, storey string, height float64) {
		x := h.rooms[storey][h.IntN(len(h.rooms[storey]))]
		host, anchor := edge(x, h.IntN(4))
		nodes = append(nodes, object{"id": id, "type": kind, "state": "planned", "placement": object{"host": host, "anchor": anchor}, "ports": list{object{"id": "a", "role": "supply"}, object{"id": "b", "role": "return"}}})
		h.place(id, h.between(300, 2500), height, h.pick(0, 300, -500))
		if h.chance(80) {
			h.size(id, "width", h.between(300, 1300))
			h.size(id, "height", h.between(300, 1500))
			h.size(id, "depth", h.between(100, 700))
		}
	}
	node("n-air", "hvac:outdoor_unit", "attic", h.between(300, 2500))
	node("n-pump", "hvac:outdoor_unit", "upper", h.between(0, 600))
	node("n-inside", "hvac:heat_pump", "ground", h.between(0, 1500))
	for i, ends := range [][2]string{{"n-air/a", "n-pump/a"}, {"n-pump/b", "n-inside/b"}, {"n-air/b", "n-inside/a"}} {
		id := fmt.Sprintf("g-line-%d", i+1)
		var route list
		for k := range 1 + h.IntN(4) {
			storey := h.storeys[h.IntN(3)]
			x := h.rooms[storey][h.IntN(len(h.rooms[storey]))]
			host, anchor := edge(x, h.IntN(4))
			p := fmt.Sprintf("p-line-%d-%d", i+1, k+1)
			points, route = append(points, object{"id": p, "kind": "route", "placement": object{"host": host, "anchor": anchor}}), append(route, object{"via": p})
			h.place(p, h.between(100, 3000), h.between(0, 2600), h.between(0, 400))
		}
		s := object{"id": id, "type": "hvac:pipe", "state": "planned", "from": ends[0], "to": ends[1]}
		if h.chance(70) {
			s["props"] = object{"core.size": list{h.pick(16, 22, 110)}}
		}
		s["route"] = route
		segments = append(segments, s)
	}
	h.content["model/systems/air.yaml"] = object{"system": object{"id": "sys-air", "type": "hvac:heating_circuit", "name": "Air", "medium": "water"}, "points": points, "nodes": nodes, "segments": segments}
}

// plot is on a slope; every point of it is only assumed. Next door stand houses.
func (h *house) plot() {
	for i := range h.IntN(4) {
		x, y := h.pick(-14000, h.w+3000), h.between(-9000, 9000)
		shade := object{"outline": list{list{x, y}, list{x + 9000, y}, list{x + 9000, y + 8000}, list{x, y + 8000}}, "height": h.between(4000, 13000)}
		if h.chance(60) {
			shade["eaves"], shade["ridge"] = 3000, "first"
		}
		h.add(object{"id": fmt.Sprintf("e-next-%d", i+1), "type": "core:neighbour", "shade": shade})
	}
	if !h.chance(75) {
		return
	}
	var points, elements list
	fall := h.pick(0, 0.05, 0.15)
	site := func(name string, step float64, at ...point) (ids list) {
		for i, p := range at {
			id := fmt.Sprintf("p-%s-%d", name, i+1)
			points, ids = append(points, h.point(id, "site", p[0], p[1])), append(ids, id)
			if h.chance(80) {
				h.row(object{"kind": "level_transfer", "from": id, "to": "s-ground", "value": h.off(300 + p[1]*fall + step)})
			}
		}
		return ids
	}
	m := h.between(3000, 9000)
	x1, x2, y1, y2 := -m, h.w+6000+m, -7000-m, h.d+3000+m
	stones := site("stone", 0, point{x1, y1}, point{x2, y1 + 500}, point{x2 - 300, y2}, point{x1 + 200, y2})
	n := h.d + 2500
	elements = append(elements,
		object{"id": "e-garden-wall", "type": "site:garden_wall", "line": site("wall-top", 0, point{x1 + 500, n}, point{x2 - 800, n + 200}), "foot": site("wall-foot", -900, point{x1 + 500, n + 250}, point{x2 - 800, n + 450})},
		object{"id": "e-bank", "type": "site:bank", "line": site("bank-top", 0, point{x1 + 500, -5000}, point{h.w / 2, -5200}, point{x2 - 800, -5000}), "foot": site("bank-foot", 1000, point{x1 + 500, -6500}, point{h.w / 2, -6400}, point{x2 - 800, -6500})},
		object{"id": "e-yard", "type": "site:driveway", "outline": site("yard", 0, point{0, -4500}, point{5000, -4500}, point{5000, -300}, point{0, -300})})
	for _, kind := range []string{"car", "bench", "box", "picnic-table", "shade-sail"} {
		if h.chance(50) {
			at := site("thing-"+kind, 0, point{h.between(-2000, h.w), h.between(-4500, h.d+2000)})
			elements = append(elements, object{"id": "e-out-" + kind, "type": "core:object", "object": kind, "at": at[0]})
		}
	}
	h.content["model/plot.yaml"] = object{"plot": object{"id": "plot-1", "name": "Plot", "boundary": stones}, "points": points, "elements": elements}
}
