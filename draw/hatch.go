package draw

import (
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/internal/plane"
)

// family is a set of parallel lines, in mm on paper. The phase shifts them across their direction as a part of the
// spacing.
type family struct {
	angle, spacing float64
	dash           [2]float64 // line and gap, zero for a continuous line
	phase          float64
}

type pattern struct {
	families   []family
	background string
}

// patterns follow common German practice (DIN 1356-1:1995, source textbook).
var patterns = map[string]pattern{
	"masonry":    {families: []family{{angle: 45, spacing: 1.6}}},
	"concrete":   {families: []family{{angle: 45, spacing: 2.4}, {45, 2.4, [2]float64{1.6, 0.8}, 0.5}}},
	"insulation": {families: []family{{angle: 45, spacing: 1.4}, {angle: 135, spacing: 1.4}}},
	"wood":       {families: []family{{angle: 135, spacing: 0.9}}},
	"board":      {families: []family{{angle: 90, spacing: 1.0}}},
	"plaster":    {families: []family{{30, 0.9, [2]float64{0.15, 1.1}, 0}, {30, 0.9, [2]float64{0.15, 1.3}, 0.5}}},
	"screed":     {families: []family{{20, 1.1, [2]float64{0.15, 1.5}, 0}, {20, 1.1, [2]float64{0.15, 1.9}, 0.5}}},
	"gravel":     {families: []family{{0, 1.5, [2]float64{0.5, 1.4}, 0}, {60, 1.7, [2]float64{0.4, 1.6}, 0.4}}},
	"earth": {families: []family{
		{45, 4, [2]float64{3, 3}, 0}, {45, 4, [2]float64{3, 3}, 0.2}, {45, 4, [2]float64{3, 3}, 0.4},
	}},
	"metal":         {background: black},
	"glass":         {background: "#dfe9ee"},
	"contradictory": {background: "#d4d4d4"}, // cut, and what is recorded about its layers does not fit together
	"unknown":       {background: "#d4d4d4"}, // cut, but nobody recorded what it is made of
	"solid":         {background: "#3c3c3c"},
}

var patternByCategory = map[string]string{
	"masonry": "masonry", "concrete": "concrete", "insulation": "insulation", "wood": "wood", "board": "board",
	"plaster": "plaster", "ceramic": "board", "metal": "metal", "glass": "glass", "gravel": "gravel",
	"planting": "gravel", "roof_tile": "board", "textile": "metal", "photovoltaics": "metal", "stone": "masonry",
	"plastic": "metal", "earth": "earth",
}

// solidAreas are the polygons of a shape without slivers.
func solidAreas(s shape) []area {
	return slices.DeleteFunc(s.Areas(), func(a area) bool { return a.Size() <= 1 })
}

// fits reports whether something could be on any sheet: up to 10 m of paper, and not so far out that the next line of a
// pattern falls on the last one. It is false for bounds that are not numbers.
func fits(low, high p2, scale float64) bool {
	const longest, farthest = 10_000, 1e9 // mm on paper
	for i := range low {
		if !(high[i]-low[i] <= longest*scale && math.Abs(low[i]) <= farthest*scale && math.Abs(high[i]) <= farthest*scale) {
			return false
		}
	}
	return true
}

// hatchLines fills areas with the lines of a pattern. The phase is fixed to the origin of the building, so
// neighbouring areas match.
func hatchLines(areas []area, name string, scale float64) []line {
	var result []line
	for _, a := range areas {
		if low, high := a.Bounds(); !fits(low, high, scale) {
			continue
		}
		for _, f := range patterns[name].families {
			sin, cos := sincos(f.angle)
			u, n := p2{cos, sin}, p2{-sin, cos}
			spacing := f.spacing * scale
			turned := make([]ring, len(a)) // along x, across y
			for i, r := range a {
				for _, p := range r {
					turned[i] = append(turned[i], p2{p.Dot(u), p.Dot(n)})
				}
			}
			low, high := turned[0].Bounds()
			first, last := math.Ceil(settled(low[1]/spacing-f.phase)), math.Floor(settled(high[1]/spacing-f.phase))
			for i := first; i <= last; i++ {
				at := (i + f.phase) * spacing
				for _, s := range plane.RowThrough(at, turned) {
					for _, part := range dashed(s, at, f, scale) {
						result = append(result, line{p2{}.Add(part[0], u).Add(at, n), p2{}.Add(part[1], u).Add(at, n)})
					}
				}
			}
		}
	}
	return result
}

// dashed cuts a line of a hatch into dashes; their phase depends on the row only.
func dashed(s [2]float64, at float64, f family, scale float64) [][2]float64 {
	if f.dash[0] == 0 {
		if s[1] <= s[0] {
			return nil
		}
		return [][2]float64{s}
	}
	on, period := f.dash[0]*scale, (f.dash[0]+f.dash[1])*scale
	shift := 0.0
	if f.spacing <= 3 {
		shift = remainder(even(at/(f.spacing*scale))*0.37, 1) * period
	}
	var result [][2]float64
	for i := math.Floor(settled((s[0] - shift) / period)); i <= math.Ceil(settled((s[1]-shift)/period)); i++ {
		start := i*period + shift
		if part := [2]float64{max(start, s[0]), min(start+on, s[1])}; part[1]-part[0] > 1e-6 {
			result = append(result, part)
		}
	}
	return result
}

// zigzag is insulation as a zigzag across a layer that runs along a direction; area is the part of the layer to
// fill. The phase depends on the place in the building only, so the walls of one facade continue each other.
func zigzag(strip ring, direction p2, fill []area, scale float64) []line {
	size := 0.0
	low, high := p2{math.Inf(1), math.Inf(1)}, p2{math.Inf(-1), math.Inf(-1)}
	for _, a := range fill {
		size += a.Size()
		from, to := a.Bounds()
		for i := range from {
			low[i], high[i] = min(low[i], from[i]), max(high[i], to[i])
		}
	}
	if !(size >= 1) || !fits(low, high, scale) {
		return nil
	}
	u := direction
	if u[0] < -1e-6 || (math.Abs(u[0]) <= 1e-6 && u[1] <= 0) {
		u = p2{-u[0], -u[1]}
	}
	n := plane.Left(u)
	from, to := math.Inf(1), math.Inf(-1)
	for _, p := range rectangle(low[0], low[1], high[0], high[1]) {
		from, to = min(from, p.Dot(u)), max(to, p.Dot(u))
	}
	inner, outer := math.Inf(1), math.Inf(-1)
	for _, p := range strip {
		inner, outer = min(inner, p.Dot(n)), max(outer, p.Dot(n))
	}
	step := max((outer-inner)*0.35, 0.7*scale)
	var points line
	for i := math.Floor(settled(from / step)); i <= math.Ceil(settled(to/step)); i++ {
		across := inner
		if math.Mod(i, 2) != 0 {
			across = outer
		}
		points = append(points, p2{}.Add(i*step, u).Add(across, n))
	}
	inside, _ := points.Split(fill)
	return inside
}
