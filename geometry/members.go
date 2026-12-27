package geometry

import (
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

const steep = 80.0 // degrees; from here on a plumb cut would run along the member

// isPost reports whether a member is a post, upright or leaning a little. Its section lies in the plan. The few
// millimetres by which its foot and its head were measured apart do not say which way it is turned.
func isPost(kind string, a, c Point3) bool {
	run := plane.Dist(a.Plan(), c.Plan())
	return run < 1 || (kind == "core:post" || kind == "core:column") && math.Atan2(math.Abs(c[2]-a[2]), run)*180/math.Pi >= steep
}

// Extent is the length of a member and the width and height of its cross-section, however its size is given: that of
// an upright one placed as a box is width, depth and height, that of every other member begins with the length.
func (e *Element) Extent() (length, width, height float64) {
	if e.Section == "" && (e.Type == "core:column" || e.Type == "core:post") {
		return e.Size[2], e.Size[0], e.Size[1]
	}
	return e.Size[0], e.Size[1], e.Size[2]
}

// Lengthwise reports whether the size begins with the length, which comes from points: that of beams, joists and members.
// SizeProvenance is then about the cross-section alone.
func (e *Element) Lengthwise() bool { return e.Axis != nil || e.Section != "" || e.Spacing != nil }

// trapezoid is a part of a cross-section, measured from the middle of the underside.
type trapezoid struct {
	left, right       float64 // below
	leftTop, rightTop float64
	from, to          float64 // heights
}

const usualMember = 200.0 // mm, height of a member without one

// belowLine is how far the underside of a member lies below its line.
func belowLine(level string, height float64) float64 {
	return map[string]float64{"axis": height / 2, "top": height}[level]
}

// member is a structural part of any inclination and cross-section: single, bent in the plan or repeated.
func (w *work) member(e *building.Element, openings map[string]*Opening) *Element {
	opening := openings[e.Over]
	line := w.memberLine(e, opening)
	if line == nil {
		w.skip(e.ID, "undetermined", e.ID)
		return nil
	}
	usualWidth := 100.0
	if opening != nil {
		usualWidth = plane.Dist(opening.QuadInside[0].Plan(), opening.QuadOutside[0].Plan())
	}
	width, byWidth := w.dims.value(e.ID, "width", usualWidth)
	height, byHeight := w.dims.value(e.ID, "height", usualMember)
	section := e.Section
	if section == "" {
		section = "rectangle"
	}
	parts := crossSection(section, width, height, w.dims.number(e.ID, "web", 10), w.dims.number(e.ID, "flange", 10))
	down := belowLine(e.Level, height)
	places, spacing, ok := w.array(e, line[0])
	if !ok {
		return nil
	}
	bent := len(line) > 2 || e.Closed
	result := &Element{
		SizeProvenance: observation.Weakest(byWidth, byHeight), Section: section, Count: max(len(places), 1),
		Opening: e.Over, Spacing: spacing,
	}
	if bent {
		result.Solids = w.bent(line, e.Closed, parts, width, height, down)
	} else {
		for _, offset := range places {
			a, c := line[0], line[1]
			for i := range offset {
				a[i], c[i] = a[i]+offset[i], c[i]+offset[i]
			}
			if isPost(e.Type, a, c) {
				result.Solids = append(result.Solids, w.post(a, c, parts, height)...)
			} else {
				result.Solids = append(result.Solids, w.straightMember(a, c, parts, height, down, w.cuts(e, a, c, height, down))...)
			}
			if w.Err() != nil {
				return nil
			}
		}
	}
	first, last := line[0], line[len(line)-1]
	if len(places) > 0 && !bent {
		for i, d := range places[0] {
			first[i], last[i] = first[i]+d, last[i]+d
		}
	}
	pitch := math.Atan2(math.Abs(last[2]-first[2]), plane.Dist(first.Plan(), last.Plan())) * 180 / math.Pi
	result.Pitch = pointer(r1(pitch))
	length := 0.0
	for i := range line[1:] {
		length += plane.Dist3(line[i], line[i+1])
	}
	if e.Closed {
		length += plane.Dist3(line[len(line)-1], line[0])
	}
	result.Size = [3]float64{r1(length), r1(width), r1(height)}
	result.Direction = Point2{1, 0}
	stands := isPost(e.Type, line[0], line[1])
	if pitch < 89.9 && !stands {
		result.Direction = vector4(plane.Unit(line[0].Plan(), line[1].Plan()))
	}
	result.Position = line[0].Round()
	if !bent {
		base := Point3{}
		if !stands {
			base = underside3(line[0], line[1], down)
		}
		for _, p := range []*Point3{&first, &last} {
			for i := range p {
				p[i] += base[i]
			}
		}
		result.Axis = &[2]Point3{first.Round(), last.Round()}
		for i := range result.Position {
			result.Position[i] = r1((result.Axis[0][i] + result.Axis[1][i]) / 2)
		}
	}
	if result.Storeys = e.Passes; len(result.Storeys) == 0 && opening != nil && !w.levelKnown(opening.Storey) {
		result.Storeys = []string{opening.Storey}
	} else if len(result.Storeys) == 0 {
		low, high := heightRange(result.Solids, first[2])
		if low, high = low+1, high-1; pitch >= steep { // a column may stand on the raw slab, below the level of its floor
			low = max(low, min(w.floorAbove(low), high))
		}
		result.Storeys = w.storeysBetween(low, high, 0)
		if pitch > 5 && pitch < steep {
			result.Storeys = w.withoutEaves(result.Storeys, first, last)
		}
	}
	result.Storey = result.Storeys[0]
	if e.Room != "" {
		result.Room = &e.Room
	}
	points := slices.Clone(e.Line)
	if e.Towards != "" {
		points = append(points, e.Towards)
	}
	result.Sigma, result.Determined = pointer(r1(w.sigma(points...))), w.determined(points...)
	if len(points) > 0 {
		result.Provenance = w.weakest(points...)
	} else {
		result.Provenance = opening.Provenance
	}
	if e.Towards != "" && !bent { // the places of a row are no better known than what says how far apart they are
		result.Provenance = observation.Weakest(result.Provenance, w.apart(e.ID))
	}
	return result
}

// floorAbove is the level of the floor for a height in its build-up, down to the raw slab, otherwise the height itself.
func (w *work) floorAbove(z float64) float64 {
	for _, s := range w.b.Storeys {
		if !w.levelKnown(s.ID) {
			continue
		}
		thickness := floorBuildUp
		if q := w.storeyBuildUp(s.ID); q != nil {
			thickness = q.number()
		}
		if floor := w.elevation(s.ID); z < floor && z >= floor-thickness {
			return floor
		}
	}
	return z
}

// withoutEaves drops the lowest storeys when an inclined member only passes them outside their rooms: the eaves of a
// rafter hang below the floor of the attic.
func (w *work) withoutEaves(storeys []string, a, c Point3) []string {
	if a[2] > c[2] {
		a, c = c, a
	}
	for len(storeys) > 1 && w.levelKnown(storeys[1]) {
		ceiling := w.elevation(storeys[1])
		inside := false
		const steps = 50
		for k := 0; k <= steps && !inside; k++ {
			t := float64(k) / steps * min(1, (ceiling-a[2])/(c[2]-a[2]))
			at := a.Plan().Add(t, c.Plan().Sub(a.Plan()))
			for _, r := range w.b.Storey(storeys[0]).Rooms {
				ring, drawn := w.rings[r.ID]
				inside = inside || drawn && ring.Contains(at)
			}
		}
		if inside {
			break
		}
		storeys = storeys[1:]
	}
	return storeys
}

func heightRange(solids []Solid, standard float64) (low, high float64) {
	if len(solids) == 0 {
		return standard, standard
	}
	low, high = math.Inf(1), math.Inf(-1)
	for _, s := range solids {
		for _, p := range slices.Concat(s.Bottom, s.Top) {
			low, high = min(low, p[2]), max(high, p[2])
		}
	}
	return low, high
}

// memberLine is the given line, or for a lintel the head of its opening with a bearing on both sides.
func (w *work) memberLine(e *building.Element, opening *Opening) []Point3 {
	if e.Towards != "" && !w.known(e.Towards) {
		return nil
	}
	if e.Over != "" {
		if opening == nil {
			return nil
		}
		inside, outside := opening.QuadInside, opening.QuadOutside
		a, c := plane.Mid(inside[3].Plan(), outside[3].Plan()), plane.Mid(inside[2].Plan(), outside[2].Plan())
		z := max(inside[2][2], inside[3][2], outside[2][2], outside[3][2])
		u, bearing := plane.Unit(a, c), w.dims.number(e.ID, "bearing", 150)
		return []Point3{a.Add(-bearing, u).At(z), c.Add(bearing, u).At(z)}
	}
	var line []Point3
	for _, p := range e.Line {
		z, ok := w.freeZ[p]
		if !ok || !w.known(p) {
			return nil
		}
		here := w.xy[p].At(z)
		if len(line) > 0 && plane.Dist3(line[len(line)-1], here) < 1 {
			return nil
		}
		line = append(line, here)
	}
	return line
}

func crossSection(shape string, width, height, web, flange float64) []trapezoid {
	half := width / 2
	box := func(left, right, from, to float64) trapezoid { return trapezoid{left, right, left, right, from, to} }
	if shape == "round" {
		// twelve corners, as wide and high as the circle
		radius := half / math.Cos(math.Pi/12)
		row := func(k int) (x, y float64) {
			angle := math.Pi/12 + float64(k)*math.Pi/6
			return radius * math.Sin(angle), (1 - math.Cos(angle)/math.Cos(math.Pi/12)) * height / 2
		}
		var parts []trapezoid
		for k := range 5 {
			x0, y0 := row(k)
			x1, y1 := row(k + 1)
			parts = append(parts, trapezoid{-x0, x0, -x1, x1, y0, y1})
		}
		return parts
	}
	below, above := flange, height-flange
	left, right := -web/2, web/2
	switch shape {
	case "i":
	case "t":
		below = 0
	case "u":
		left, right = -half, web-half
	case "l":
		left, right, above = -half, web-half, height
	default:
		return []trapezoid{box(-half, half, 0, height)}
	}
	var parts []trapezoid
	if below > 0 {
		parts = append(parts, box(-half, half, 0, below))
	}
	parts = append(parts, box(left, right, below, above))
	if above < height {
		parts = append(parts, box(-half, half, above, height))
	}
	return parts
}

// apart is the source of the distances within a row of members.
func (w *work) apart(id string) Provenance {
	for _, param := range []string{"spacing", "count"} {
		if q := w.dims.get(id, param); q != nil {
			if start := w.dims.get(id, "start"); start != nil {
				return observation.Weakest(q.Provenance, start.Provenance)
			}
			return q.Provenance
		}
	}
	return observation.Assumed
}

// array returns where a repeated member stands, relative to its line, and the spacing. When the end
// of the row lies higher or lower than its beginning, the members in between rise with it. ok is false when the
// numbers make no sense.
func (w *work) array(e *building.Element, origin Point3) (places []Point3, spacing *float64, ok bool) {
	if e.Towards == "" {
		return []Point3{{}}, nil, true
	}
	end := w.xy[e.Towards]
	total, u := plane.Dist(origin.Plan(), end), plane.Unit(origin.Plan(), end)
	rise := 0.0
	if z, given := w.freeZ[e.Towards]; given && total > 1 {
		rise = (z - origin[2]) / total
	}
	start := w.dims.number(e.ID, "start", 0)
	step, count := w.dims.get(e.ID, "spacing"), w.dims.get(e.ID, "count")
	distance, number := 800.0, 0
	if count != nil {
		if count.number() > float64(w.options.MaxSolids) {
			return nil, nil, w.countable(e.ID, 0, 0)
		}
		number = int(math.RoundToEven(count.number()))
	}
	switch {
	case step != nil:
		distance = step.number()
	case number > 1:
		distance = (total - start) / float64(number-1)
	case count == nil:
		w.skip(e.ID, "undetermined", e.ID)
	}
	if count == nil {
		if !w.countable(e.ID, distance, total-start) {
			return nil, nil, false
		}
		number = int((total-start+1)/distance) + 1
	}
	var at []float64
	for k := range number {
		at = append(at, start+float64(k)*distance)
	}
	if e.Last && len(at) > 0 && total-at[len(at)-1] > 1 {
		at = append(at, total)
	}
	for k, s := range at {
		if !slices.Contains(e.Omit, k+1) {
			places = append(places, Point2{}.Add(s, u).At(s*rise))
		}
	}
	return places, pointer(r1(distance)), true
}

// underside3 leads from the given line down to the underside, at right angles to the member.
func underside3(a, c Point3, down float64) Point3 {
	run := plane.Dist(a.Plan(), c.Plan())
	if run < 1 {
		return Point3{}
	}
	length := plane.Dist3(a, c)
	return Point2{}.Add(down*(c[2]-a[2])/length, plane.Unit(a.Plan(), c.Plan())).At(-down * run / length)
}

// post has its section in the plan at both ends, centred on the line.
func (w *work) post(a, c Point3, parts []trapezoid, height float64) []Solid {
	if a[2] > c[2] {
		a, c = c, a
	}
	lean := c.Plan().Sub(a.Plan())
	if plane.Dist(a.Plan(), c.Plan()) < 1 {
		lean = Point2{}
	}
	var solids []Solid
	for _, t := range parts {
		low, high := t.from-height/2, t.to-height/2
		ring := plane.Ring{
			{a[0] + t.left, a[1] + low}, {a[0] + t.right, a[1] + low},
			{a[0] + t.rightTop, a[1] + high}, {a[0] + t.leftTop, a[1] + high},
		}
		if ring = ring.Clean(); len(ring) < 3 {
			continue
		}
		top := make([]Point3, len(ring))
		for i, p := range ring {
			top[i] = p.Add(1, lean).At(c[2])
		}
		solids = append(solids, w.prism("body", lift(ring, a[2]), top))
	}
	return solids
}

// endCut is how an end of an inclined member is cut: by a word, or by how far the cut moves up along the member for each
// millimetre of its height. Nothing is square. back is how much shorter it is drawn at this end.
type endCut struct {
	word  string
	shift float64
	back  float64
}

// cuts are those of a member from a to c. The lower end of a rafter that says nothing is cut like the eaves above it.
func (w *work) cuts(e *building.Element, a, c Point3, height, down float64) (cuts [2]endCut) {
	for k, word := range e.Ends {
		cuts[k].word = word
	}
	if e.Type != rafterType || e.Ends != (building.Ends{}) {
		return cuts
	}
	if a[2] <= c[2] {
		cuts[0] = w.likeEaves(tail{state: e.State.Or(), at: a, up: c, height: height, down: down})
	} else {
		cuts[1] = w.likeEaves(tail{state: e.State.Or(), at: c, up: a, height: height, down: down})
	}
	return cuts
}

func (w *work) straightMember(a, c Point3, parts []trapezoid, height, down float64, cuts [2]endCut) []Solid {
	if a[2] > c[2] {
		a, c = c, a
		cuts[0], cuts[1] = cuts[1], cuts[0]
	}
	run, length := plane.Dist(a.Plan(), c.Plan()), plane.Dist3(a, c)
	if run < 1 {
		return w.post(a, c, parts, height)
	}
	var solids []Solid
	u := plane.Unit(a.Plan(), c.Plan())
	v := plane.Left(u)
	sin, cos := (c[2]-a[2])/length, run/length
	first, last := cuts[0].back, cuts[1].back
	a, c = a.Plan().Add(first*cos, u).At(a[2]+first*sin), c.Plan().Add(-last*cos, u).At(c[2]-last*sin)
	var up, base [2]Point3
	for k, cut := range cuts {
		up[k], base[k] = Point2{}.Add(-sin, u).At(cos), Point2{}.Add(down*sin, u).At(-down*cos)
		switch pitch := math.Acos(cos) * 180 / math.Pi; {
		case cut.word == building.CutPlumb:
			if pitch < steep {
				up[k], base[k] = Point3{0, 0, 1 / cos}, Point3{0, 0, -down / cos}
			}
			continue
		case cut.word == building.CutLevel && pitch >= leastPitch:
			cut.shift = -cos / sin
		}
		if cut.shift != 0 && math.Abs(cut.shift)*height < length/2 { // else the cut would run along the member
			up[k] = Point2{}.Add(cut.shift*cos-sin, u).At(cos + cut.shift*sin)
			base[k] = Point3{-down * up[k][0], -down * up[k][1], -down * up[k][2]}
		}
	}
	corner := func(p Point3, end int, x, y float64) Point3 {
		side := v.At(0)
		for i := range p {
			p[i] += base[end][i] + y*up[end][i] + x*side[i]
		}
		return p
	}
	for _, t := range parts {
		solids = append(solids, w.prism("body",
			[]Point3{corner(a, 0, t.right, t.from), corner(a, 0, t.left, t.from), corner(c, 1, t.left, t.from), corner(c, 1, t.right, t.from)},
			[]Point3{corner(a, 0, t.rightTop, t.to), corner(a, 0, t.leftTop, t.to), corner(c, 1, t.leftTop, t.to), corner(c, 1, t.rightTop, t.to)}))
	}
	return solids
}

// bent is a level member with mitred corners; where the line rises, or for profiles, one straight piece per side.
func (w *work) bent(line []Point3, closed bool, parts []trapezoid, width, height, down float64) []Solid {
	low, high := line[0][2], line[0][2]
	for _, p := range line {
		low, high = min(low, p[2]), max(high, p[2])
	}
	var solids []Solid
	if len(parts) > 1 || high-low > 1 {
		for i, a := range line {
			if i == len(line)-1 && !closed {
				break
			}
			solids = append(solids, w.straightMember(a, line[(i+1)%len(line)], parts, height, down, [2]endCut{})...)
		}
		return solids
	}
	plan := plane.PlanRing(line)
	var shape plane.Shape
	if closed {
		core := plane.Polygon(plan)
		shape = w.Difference(w.Offset(core, width/2), w.Offset(core, -width/2))
	} else {
		shape = w.Band(plan, width)
	}
	bottom := line[0][2] - down
	for _, p := range w.WithoutHoles(shape) {
		solids = append(solids, w.flatPrism("body", p.Outline(), bottom, bottom+height))
	}
	return solids
}

// slabOpenings finds the holes in slabs that belong to no stair, before the slabs are built.
func (w *work) slabOpenings() {
	stairs := map[string]plane.Ring{}
	for _, s := range w.out.Stairs {
		stairs[s.ID] = s.Footprint
	}
	for _, e := range w.b.Elements {
		if len(e.Slabs) == 0 {
			continue
		}
		w.At(e.ID)
		w.part(NotComputed, e.ID, func() {
			shape := plane.Shape{}
			if len(e.Outline) > 0 {
				if w.known(e.Outline...) {
					shape = plane.Polygon(w.at(e.Outline))
				}
			} else if footprint, ok := stairs[e.Around]; ok {
				shape = plane.Polygon(footprint)
			} else if owner := w.b.Element(e.Around); owner.Placement != nil && len(w.positions[owner.ID]) > 0 {
				if at := w.place(owner.ID, owner.Placement); at != nil {
					size := w.b.Registry.Size(owner.Type)
					width, depth := w.dims.number(owner.ID, "width", size[0]), w.dims.number(owner.ID, "depth", size[1])
					shape = plane.Polygon(at.box(width, depth))
				}
			}
			if clearance := w.dims.number(e.ID, "clearance", 0); clearance != 0 {
				shape = w.Offset(shape, clearance)
			}
			outline := shape.Outline()
			if len(outline) < 3 {
				w.skip(e.ID, "undetermined", e.ID)
				return
			}
			result := &SlabOpening{
				ID: e.ID, Named: e.Named, Type: e.Type, Storeys: e.Slabs, Around: e.Around, Outline: outline, Props: e.Props,
				State: e.State.Or(), Determined: w.determined(e.Outline...), Provenance: observation.Plan,
			}
			if len(e.Outline) > 0 {
				result.Provenance = w.weakest(e.Outline...)
			}
			w.out.SlabOpenings = append(w.out.SlabOpenings, result)
			for _, s := range e.Slabs {
				w.slabCuts[s] = append(w.slabCuts[s], plane.Polygon(outline))
			}
		})
	}
}
