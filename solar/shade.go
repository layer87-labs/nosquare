package solar

import (
	"context"
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/fault"
)

// Vector is a place or a direction: x, y and z upwards, in one unit of length.
type Vector = [3]float64

// Body throws a shadow: a surface of triangles, or an ellipsoid such as the crown of a tree.
type Body struct {
	Triangles [][3]Vector
	Middle    Vector // of the ellipsoid
	Radius    Vector // half its size along x, y and z; zero for triangles
}

// Panel is a flat rectangle: its corners go round it.
type Panel [4]Vector

// Scene is what the sun shines on. North is the angle of north, counter-clockwise from the x axis, in degrees.
type Scene struct {
	Latitude, North float64
	Panels          []Panel // all of one plane
	Bodies          []Body
}

// Season is a day of the year that stands for one.
type Season struct {
	Name string
	Day  int
}

// Seasons are the days on which the sun is lowest, in the middle and highest over the northern half of the earth.
var Seasons = []Season{{"december", 355}, {"march", 79}, {"june", 172}}

// Hours of sun time that are looked at in a season.
const (
	FirstHour = 5
	LastHour  = 19
)

// Result is what shade takes, as shares between 0 and 1.
type Result struct {
	Lost  []float64 // per panel: of the direct sun of a year
	Total float64   // of all panels together
	// Hours has one row per season and one value per full hour from FirstHour to LastHour: how much of the panels lies in
	// the shade. NaN: the sun does not shine on this side then.
	Hours [][]float64
}

// The days that stand for the months, after S. A. Klein, Calculation of monthly average insolation on tilted surfaces
// (1977), and how many days they stand for.
var months = [12][2]int{{17, 31}, {47, 28}, {75, 31}, {105, 30}, {135, 31}, {162, 30}, {198, 31}, {228, 31}, {258, 30}, {288, 31}, {318, 30}, {344, 31}}

const (
	step     = 0.5        // hours of sun time
	maxTests = 60_000_000 // rays against a body or a triangle: a few seconds

	clearly = 2.5 // times maxTests: what is expected to take at least as much is given up
)

// spots is how many places are looked at along each side of a panel: many panels need fewer to say the same.
func spots(panels int) int {
	switch {
	case panels <= 100:
		return 3
	case panels <= 400:
		return 2
	}
	return 1
}

// Effort is what may be spent on several scenes together.
type Effort struct {
	tests   int
	refused bool // one of them took too much, so the others are not followed either
}

// Shade follows the sun over a year. spent is nil for a single scene.
func Shade(ctx context.Context, s Scene, spent *Effort) (*Result, error) {
	if spent == nil {
		spent = &Effort{}
	}
	r := &Result{Lost: make([]float64, len(s.Panels))}
	if len(s.Panels) == 0 {
		return r, nil
	}
	t := newTracer(s)
	t.tests = spent.tests
	defer func() { spent.tests = t.tests }()
	tooMuch := func() error {
		spent.refused = true
		return fault.New(fault.Limit, "", "there is too much on and around this roof to follow the shade; look at fewer panels")
	}
	if spent.refused {
		return nil, tooMuch()
	}
	type place struct {
		direction Vector
		weight    float64
	}
	var places []place
	full, lost := 0.0, make([]float64, len(s.Panels))
	for _, m := range months {
		for hour := step / 2; hour < 24; hour += step {
			sun := AtHour(m[0], hour, s.Latitude)
			direction := s.towards(sun)
			face := dot(t.normal, direction)
			if sun.Altitude <= 0 || face <= 0 {
				continue
			}
			places = append(places, place{direction, face * strength(sun.Altitude) * float64(m[1])})
			full += places[len(places)-1].weight
		}
	}
	// Not in the order of the year, so that the first places already say what all of them will take.
	shares := make([][]float64, len(places))
	var expected forecast
	for i, stride := 0, scattered(len(places)); i < len(places); i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		at, before := i*stride%len(places), t.tests
		shares[at] = slices.Clone(t.shaded(places[at].direction))
		expected.add(t.tests - before)
		if t.tests > maxTests || float64(spent.tests)+expected.least(len(places)) > clearly*maxTests {
			return nil, tooMuch()
		}
	}
	for i, at := range places {
		for k, share := range shares[i] {
			lost[k] += at.weight * share
		}
	}
	if full > 0 {
		for i := range lost {
			r.Lost[i] = round(lost[i] / full)
			r.Total += lost[i] / full / float64(len(lost))
		}
		r.Total = round(r.Total)
	}
	for _, season := range Seasons {
		row := make([]float64, LastHour-FirstHour+1)
		for n := range row {
			sun := AtHour(season.Day, float64(FirstHour+n), s.Latitude)
			direction := s.towards(sun)
			if sun.Altitude <= 0 || dot(t.normal, direction) <= 0 {
				row[n] = math.NaN()
				continue
			}
			for _, share := range t.shaded(direction) {
				row[n] += share / float64(len(s.Panels))
			}
			row[n] = round(row[n])
		}
		if t.tests > maxTests {
			return nil, tooMuch()
		}
		r.Hours = append(r.Hours, row)
	}
	return r, nil
}

// scattered is a stride that visits every one of n places once and spreads the first ones over all of them.
func scattered(n int) int {
	common := func(a, b int) int {
		for b != 0 {
			a, b = b, a%b
		}
		return a
	}
	stride := max(1, n*618/1000)
	for common(stride, n) > 1 {
		stride++
	}
	return stride
}

// forecast says from some places of the sun what all of them will take. It counts tests and no time, so that every
// computer gives up at the same place.
type forecast struct{ count, sum, squares float64 }

func (f *forecast) add(tests int) {
	x := float64(tests)
	f.count, f.sum, f.squares = f.count+1, f.sum+x, f.squares+x*x
}

// least is what n places will probably take at least: three standard errors below the mean. It can still be too much when
// the first places are dear ones, which is why far more than the limit has to be expected before anything is given up. Where only a few of them take
// nearly everything, as with a tower far away, it says little, and nothing is given up.
func (f *forecast) least(n int) float64 {
	if f.count < 8 {
		return 0
	}
	mean := f.sum / f.count
	variance := max(0, f.squares/f.count-mean*mean)
	return float64(n) * (mean - 3*math.Sqrt(variance/f.count))
}

// round keeps three places. A little is not nothing: whoever shows it can say that there is some.
func round(share float64) float64 {
	if share > 0 && share < 0.001 {
		return 0.001
	}
	return math.Round(share*1000) / 1000
}

// towards is the direction to the sun.
func (s Scene) towards(sun Sun) Vector {
	sinA, cosA := math.Sincos((s.North - sun.Azimuth) * degree)
	sinH, cosH := math.Sincos(sun.Altitude * degree)
	return Vector{cosA * cosH, sinA * cosH, sinH}
}

type tracer struct {
	panels [][]Vector // the spots that are looked at
	normal Vector
	bodies []bounded
	middle Vector // of all panels
	reach  float64
	tests  int
	shares []float64
}

type bounded struct {
	Body
	middle Vector
	reach  float64
	// the box around triangles, which fits a chimney or a mast much better than the ball
	low, high Vector
}

// passes says whether a ray goes through the box.
func (b *bounded) passes(from, direction Vector) bool {
	const skin = 0.01
	nearest, farthest := 0.0, math.Inf(1)
	for i := range 3 {
		low, high := b.low[i]-skin-from[i], b.high[i]+skin-from[i]
		if math.Abs(direction[i]) < 1e-12 {
			if low > 0 || high < 0 {
				return false
			}
			continue
		}
		low, high = low/direction[i], high/direction[i]
		nearest, farthest = max(nearest, min(low, high)), min(farthest, max(low, high))
	}
	return nearest <= farthest
}

func newTracer(s Scene) *tracer {
	first := s.Panels[0]
	t := &tracer{normal: unit(cross(sub(first[1], first[0]), sub(first[3], first[0]))), shares: make([]float64, len(s.Panels))}
	if t.normal[2] < 0 {
		t.normal = scale(t.normal, -1)
	}
	n := spots(len(s.Panels))
	var corners []Vector
	for _, p := range s.Panels {
		corners = append(corners, p[:]...)
		along, up := sub(p[1], p[0]), sub(p[3], p[0])
		var all []Vector
		for i := range n {
			for k := range n {
				a, b := (float64(i)+0.5)/float64(n), (float64(k)+0.5)/float64(n)
				all = append(all, add(p[0], add(scale(along, a), scale(up, b))))
			}
		}
		t.panels = append(t.panels, all)
	}
	t.middle, t.reach = ball(corners)
	for _, b := range s.Bodies {
		x := bounded{Body: b, middle: b.Middle, reach: max(b.Radius[0], b.Radius[1], b.Radius[2])}
		if x.reach == 0 {
			corners = corners[:0]
			for _, tri := range b.Triangles {
				corners = append(corners, tri[:]...)
			}
			if len(corners) == 0 {
				continue
			}
			x.middle, x.reach = ball(corners)
			x.low, x.high = corners[0], corners[0]
			for _, p := range corners {
				for i := range 3 {
					x.low[i], x.high[i] = min(x.low[i], p[i]), max(x.high[i], p[i])
				}
			}
		}
		t.bodies = append(t.bodies, x)
	}
	return t
}

// ball is around all of the points.
func ball(points []Vector) (Vector, float64) {
	low, high := points[0], points[0]
	for _, p := range points {
		for i := range 3 {
			low[i], high[i] = min(low[i], p[i]), max(high[i], p[i])
		}
	}
	middle, reach := scale(add(low, high), 0.5), 0.0
	for _, p := range points {
		reach = max(reach, length(sub(p, middle)))
	}
	return middle, reach
}

// near says whether a ray passes a ball.
func near(from, direction, middle Vector, reach float64) bool {
	to := sub(middle, from)
	along := dot(to, direction)
	return along > -reach && dot(to, to)-along*along < reach*reach
}

// shaded is the share of every panel that lies in the shade when the sun stands in this direction.
func (t *tracer) shaded(direction Vector) []float64 {
	var bodies []bounded
	for _, b := range t.bodies {
		if near(t.middle, direction, b.middle, b.reach+t.reach) {
			bodies = append(bodies, b)
		}
	}
	for i, all := range t.panels {
		if t.tests > maxTests {
			break // whoever asked looks at the number and says so
		}
		hit := 0
		for _, from := range all {
			for _, b := range bodies {
				t.tests++
				if near(from, direction, b.middle, b.reach) && t.stops(from, direction, b) {
					hit++
					break
				}
			}
		}
		t.shares[i] = float64(hit) / float64(len(all))
	}
	return t.shares
}

func (t *tracer) stops(from, direction Vector, b bounded) bool {
	if b.Radius != (Vector{}) {
		p, d := sub(from, b.Middle), direction
		for i := range 3 {
			p[i], d[i] = p[i]/b.Radius[i], d[i]/b.Radius[i]
		}
		a, half, c := dot(d, d), dot(p, d), dot(p, p)-1
		root := half*half - a*c
		return root > 0 && math.Sqrt(root) > half // some of it lies ahead
	}
	if !b.passes(from, direction) {
		return false
	}
	for _, tri := range b.Triangles {
		t.tests++
		if ahead(from, direction, tri) {
			return true
		}
	}
	return false
}

// ahead says whether a ray meets a triangle (T. Möller and B. Trumbore, 1997).
func ahead(from, direction Vector, tri [3]Vector) bool {
	e1, e2 := sub(tri[1], tri[0]), sub(tri[2], tri[0])
	p := cross(direction, e2)
	det := dot(e1, p)
	if math.Abs(det) < 1e-9 {
		return false
	}
	s := sub(from, tri[0])
	u := dot(s, p) / det
	if u < 0 || u > 1 {
		return false
	}
	q := cross(s, e1)
	v := dot(direction, q) / det
	return v >= 0 && u+v <= 1 && dot(e2, q)/det > 1
}

func add(a, b Vector) Vector           { return Vector{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }
func sub(a, b Vector) Vector           { return Vector{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func scale(a Vector, k float64) Vector { return Vector{a[0] * k, a[1] * k, a[2] * k} }
func dot(a, b Vector) float64          { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func length(a Vector) float64          { return math.Sqrt(dot(a, a)) }
func unit(a Vector) Vector             { return scale(a, 1/length(a)) }
func cross(a, b Vector) Vector {
	return Vector{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}
