package draw

import (
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/internal/plane"
)

// row is a row of dimensions on a line.
type row struct {
	origin, direction p2
	places            []float64 // along the direction, from the origin
	points            []p2      // the measured points that belong to the places
	through           p2        // a point on the dimension line

	layer    string // empty for the dimensions outside
	id       string
	below    []string     // second texts per interval, e.g. the height of an opening
	openings map[int]bool // intervals that are openings
	at       float64      // place of the text in its interval; 0 is the middle
	step     float64      // rounding in mm
	inside   bool         // without extension lines
	sign     string       // before every number, e.g. ~
}

// rowAlong makes a row whose measured points lie on the line from the origin.
func rowAlong(origin, direction p2, places []float64, through p2, step float64) row {
	r := row{origin: origin, direction: direction, places: places, through: through, step: step}
	for _, t := range places {
		r.points = append(r.points, origin.Add(t, direction))
	}
	return r
}

// chain draws a row of dimensions.
func (c *Canvas) chain(r row) {
	if len(r.places) < 2 {
		return
	}
	if r.layer == "" {
		r.layer = "A-DIMS"
	}
	if r.at == 0 {
		r.at = 0.5
	}
	u := r.direction
	angle := angleOf(u)
	read := upright(angle)
	n := plane.Left(u) // up as seen by the reader
	if math.Abs(remainder(read-angle+180, 360)-180) > 90 {
		n = p2{-n[0], -n[1]}
	}
	style, height := ink(r.layer, "dim").of(r.id), c.mm(c.textHeight())
	shift := r.through.Sub(r.origin).Dot(plane.Left(u))
	ends := make([]p2, len(r.places))
	for i, t := range r.places {
		ends[i] = r.origin.Add(t, u).Add(shift, plane.Left(u))
	}
	marks := make([][]Path, len(ends))
	for i := range ends {
		marks[i] = c.tick(r, ends[i], r.points[i], read, style)
	}
	count := len(ends) - 1
	values := c.Numbers.row(r.places, r.step, r.openings)
	for i := range values {
		values[i] = r.sign + values[i]
	}
	labels := make([]Text, count)
	leaders := make([]*Path, count)
	widths, spans := make([]float64, count), make([]float64, count)
	for i, v := range values {
		widths[i], spans[i] = textWidth(v, height, false), r.places[i+1]-r.places[i]
	}
	middle := func(i int, f float64) p2 { return ends[i].Add(f, ends[i+1].Sub(ends[i])) }
	label := func(i int, up, along, f float64) Text {
		return Text{At: middle(i, f).Add(along, u).Add(up, n), Value: values[i], Height: height, Style: style, Angle: read}
	}
	var placed []ring
	up := height/2 + c.mm(0.7)
	for i := range values {
		if i < len(r.below) && r.below[i] != "" {
			second := label(i, -up, 0, r.at)
			second.Value = r.below[i]
			c.text(second)
			placed = append(placed, second.box(0))
		}
	}
	// texts without space stand beside the row on the side where no extension lines run, with a line to their place
	free := 1.0
	if !r.inside {
		most := 0.0
		for i, p := range ends {
			if lean := p.Sub(r.points[i]).Dot(n); math.Abs(lean) > math.Abs(most)+1e-6 {
				most = lean
			}
		}
		if most < -1 {
			free = -1
		}
	}
	clear := height/2 + c.mm(0.4) + c.mm(1.2)
	if r.inside {
		clear = height/2 + c.mm(0.4) + c.mm(1.0)/1.4142
	}
	// other rows may cross this one
	low, high := (ring{ends[0], ends[count]}).Bounds()
	window := rectangle(low[0]-c.mm(12), low[1]-c.mm(12), high[0]+c.mm(12), high[1]+c.mm(12))
	for _, b := range c.texts {
		if overlap(window, b) {
			placed = append(placed, b)
		}
	}
	order := make([]int, count)
	for i := range order {
		order[i] = i
	}
	fits := func(i int) bool { return settled(widths[i]-spans[i]+c.mm(0.8)) <= 0 }
	slices.SortStableFunc(order, func(a, b int) int {
		switch {
		case fits(a) == fits(b):
			return 0
		case fits(a):
			return -1
		}
		return 1
	})
	for _, i := range order {
		if fits(i) {
			labels[i] = label(i, up, 0, r.at)
			placed = append(placed, labels[i].box(0))
			continue
		}
		along, away := c.beside(label, placed, i, count, widths[i], free, clear, height)
		labels[i] = label(i, away, along, 0.5)
		placed = append(placed, labels[i].box(0))
		if along != 0 || math.Abs(away) > clear {
			near := math.Copysign(max(0, math.Abs(along)-widths[i]/2-c.mm(0.3)), along)
			end := away
			if near == 0 {
				end -= math.Copysign(height/2, away)
			}
			start := middle(i, 0.5)
			leaders[i] = &Path{Points: []p2{start, start.Add(near, u).Add(end, n)}, Style: style, Stroke: true}
		}
	}
	for i, text := range labels {
		parts := append([]Path{{Points: []p2{ends[i], ends[i+1]}, Style: style, Stroke: true}}, marks[i]...)
		if i == count-1 {
			parts = append(parts, marks[count]...)
		}
		if leaders[i] != nil {
			parts = append(parts, *leaders[i])
		}
		c.add(Dimension{
			P: r.points[i], Q: r.points[i+1], Base: ends[i], Angle: angle, Marks: parts, Label: text, Style: style,
			Step: c.Numbers.step(r.step),
		})
		c.takeText(text)
	}
	c.takeLines(c.mm(0.3), 0.4, line{ends[0], ends[count]})
}

// tick is the slanted stroke at the end of a dimension with its extension line.
func (c *Canvas) tick(r row, at, measured p2, read float64, style Style) []Path {
	u, over := r.direction, c.mm(1.2)
	sin, cos := sincos(read + 45)
	half := p2{cos * c.mm(1), sin * c.mm(1)}
	along := at.Sub(measured).Dot(plane.Left(u))
	away := plane.Left(u)
	if along <= 0 {
		away = p2{-away[0], -away[1]}
	}
	// the extension line does not touch the building and is not longer than 6 mm on paper
	start := math.Abs(along) - c.mm(6)
	if math.Abs(along) < c.mm(8) {
		start = min(math.Abs(along), c.mm(1.5))
	}
	foot := measured.Add(start, away)
	if r.inside {
		foot = at.Add(-over, away)
	}
	thin := style
	thin.Pen = "thin"
	return []Path{
		{Points: []p2{at.Add(-1, half), at.Add(1, half)}, Style: thin, Stroke: true},
		{Points: []p2{foot, at.Add(over, away)}, Style: style, Stroke: true},
	}
}

// beside looks for a place next to the row for a text that does not fit into its interval.
func (c *Canvas) beside(label func(i int, up, along, f float64) Text, placed []ring, i, count int,
	width, free, clear, height float64) (along, up float64) {
	out := 1.0
	if 2*i < count {
		out = -1
	}
	shift := width/2 + c.mm(1)
	rows := []float64{clear, clear + height*1.35}
	var tries [][2]float64 // up, along
	for _, up := range rows {
		for _, a := range []float64{0, 1, -1, 2, -2} {
			tries = append(tries, [2]float64{free * up, a * out * shift})
		}
	}
	for _, up := range rows {
		for _, a := range []float64{0, 1, -1} {
			tries = append(tries, [2]float64{-free * up, a * out * shift})
		}
	}
	for _, t := range tries {
		box := label(i, t[0], t[1], 0.5).box(c.mm(0.3))
		if !slices.ContainsFunc(placed, func(p ring) bool { return overlap(box, p) }) {
			return t[1], t[0]
		}
	}
	return tries[0][1], tries[0][0]
}
