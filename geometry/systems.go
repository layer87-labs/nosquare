package geometry

import (
	"encoding/json"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

const floorBuildUp = 130.0 // room for pipes in the floor

func (w *work) systems() {
	gangs := map[string]int{}
	for _, s := range w.b.Systems {
		for _, n := range s.Nodes {
			if n.Gang != nil {
				gangs[n.Gang.ID]++
			}
		}
	}
	for _, p := range w.b.Points {
		if p.Placement != nil {
			if at := w.place(p.ID, p.Placement); at != nil {
				w.placed[p.ID] = at
			}
		}
	}
	nodes := map[string]*Node{}
	ports := map[string]Point3{}
	owned := make([][]*Node, len(w.b.Systems))
	for i, s := range w.b.Systems {
		for _, n := range s.Nodes {
			w.At(n.ID)
			if mistaken(n.State, n.Props) && !w.ended(n.ID) {
				continue
			}
			var node *Node
			if w.part(NotComputed, n.ID, func() { node = w.node(n, gangs) }) && node != nil {
				nodes[n.ID] = node
				owned[i] = append(owned[i], node)
				for _, p := range node.Ports {
					ports[n.ID+"/"+p.ID] = p.Position
				}
			}
			if w.Err() != nil {
				return
			}
		}
	}
	for i, s := range w.b.Systems {
		result := &System{
			ID: s.ID, Named: s.Named, Type: s.Type, Medium: s.Medium, Source: s.Source, FedBy: s.FedBy, Nodes: owned[i],
			Controls: s.Controls,
		}
		for _, g := range s.Segments {
			var segment *Segment
			if !w.part(NotComputed, g.ID, func() { segment = w.segment(g, ports, nodes) }) || segment == nil {
				continue
			}
			result.Segments = append(result.Segments, segment)
			result.Length += segment.Length
			for _, end := range []string{g.From, g.To} {
				id, _, _ := strings.Cut(end, "/")
				if !slices.ContainsFunc(owned[i], func(n *Node) bool { return n.ID == id }) {
					result.ForeignNodes = append(result.ForeignNodes, id)
				}
			}
		}
		result.Length = r1(result.Length)
		slices.Sort(result.ForeignNodes)
		result.ForeignNodes = slices.Compact(result.ForeignNodes)
		w.out.Systems = append(w.out.Systems, result)
	}
}

// ended reports whether a line ends at a device.
func (w *work) ended(id string) bool {
	return slices.ContainsFunc(w.b.Systems, func(s *building.System) bool {
		return slices.ContainsFunc(s.Segments, func(g *building.Segment) bool {
			return strings.HasPrefix(g.From, id+"/") || strings.HasPrefix(g.To, id+"/")
		})
	})
}

func (w *work) node(n *building.Node, gangs map[string]int) *Node {
	at := w.place(n.ID, n.Placement)
	if at == nil {
		return nil
	}
	w.on[n.ID] = at.on
	size, _ := w.sizes(n.ID, n.Type)
	base := 0.0
	var cover *Quantity
	if at.ground != nil {
		base = at.ground.Terrain
		size[1] = w.b.Registry.Size(n.Type)[1] // the dimension "depth" of a device outside is how deep it lies
		if cover = w.cover(n, at); at.ground.buried() || cover != nil {
			at.position[2] = r1(at.position[2] - size[2]/2) // the depth is that of its top
		}
	} else if at.room != "" {
		base = w.floorZ(at.room, at.position.Plan())
	}
	result := &Node{
		ID: n.ID, Named: n.Named, Type: n.Type, Storey: w.b.Owner(at.room), Room: at.room, Element: at.element,
		Position: at.position, Direction: vector4(at.u), Mount: n.Mount, Size: size,
		MountingHeight: r1(at.position[2] - base), Ground: at.ground, Cover: cover, Hidden: n.Hidden, Sigma: at.sigma,
		Props: n.Props, State: n.State.Or(), Provenance: at.provenance, Determined: at.determined,
	}
	if result.Mount == "" {
		result.Mount = w.b.Registry.Mount(n.Type)
		if at.ground != nil && result.Mount == "wall" {
			result.Mount = "floor"
		}
	}
	if at.room == "" && at.ground == nil { // at the edge of a roof
		result.Storey = w.storeysBetween(at.position[2], at.position[2], 0)[0]
		result.MountingHeight = 0
	}
	if n.Gang != nil {
		result.Gang = &Gang{n.Gang.ID, n.Gang.Index, gangs[n.Gang.ID]}
	}
	for _, p := range n.Ports {
		offset := w.b.Registry.PortOffset(n.Type, p.Role)
		q := at.position.Plan().Add(offset[0], at.u).Add(offset[2], at.n)
		result.Ports = append(result.Ports, Port{p.ID, p.Role, q.At(at.position[2] + offset[1]).Round()})
	}
	if at.ground != nil {
		result.Coverage = w.coverage(n, at)
	}
	if n.Surface != nil {
		result.Surface = w.heatedSurface(n)
	}
	return result
}

func (w *work) heatedSurface(n *building.Node) *HeatedSurface {
	s := n.Surface
	surface, below := w.floors[s.Host], -40.0
	if s.On == ceiling {
		surface, below = w.ceilings[s.Host], -20
	}
	parts := w.Parts(w.Offset(w.Sound(w.rings[s.Host]), -s.Inset))
	if surface.Empty() || len(parts) == 0 {
		w.skip(n.ID, "undetermined", n.ID)
		return nil
	}
	outline := parts[0].Outline()
	result := &HeatedSurface{On: s.On, Area: plane.Round(outline.SquareMetres(), 2)}
	for _, p := range outline {
		result.Polygon = append(result.Polygon, p.At(surface.Z(p)).Round())
	}
	for _, p := range w.meander(n.ID, w.rings[s.Host], parts[0], numeric(n.Props["hvac.pipe_spacing"], 150)) {
		result.Pattern = append(result.Pattern, p.At(surface.Z(p)+below).Round())
	}
	return result
}

// Number is the value of a property that is a number, 0 for everything else.
func Number(value any) float64 { return numeric(value, 0) }

// Sizes reads how thick a line was entered to be: its outer diameter, or width and height, in mm. One number may stand
// without brackets. Where only a part of it can be read, the largest number counts for both, and whole is false. nil is
// not known, or nothing that can be read as a size.
func Sizes(value any) (sizes any, whole bool) {
	list, ok := value.([]any)
	if !ok {
		list = []any{value}
	}
	whole = len(list) == 1 || len(list) == 2
	var read []any
	most := 0.0
	for _, x := range list {
		if v := numeric(x, 0); v > 0 && !math.IsInf(v, 0) {
			read, most = append(read, v), max(most, v)
		} else {
			whole = false
		}
	}
	switch {
	case most == 0:
		return nil, value == nil
	case !whole:
		return []any{most}, false
	}
	return read, true
}

func numeric(value any, standard float64) float64 {
	switch v := value.(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case int64:
		return float64(v)
	case json.Number:
		if f, err := v.Float64(); err == nil {
			return f
		}
	}
	return standard
}

// meander is a schematic run parallel to the longest side; only for convex rooms.
func (w *work) meander(id string, room plane.Ring, inner plane.Shape, spacing float64) []Point2 {
	outline := inner.Rings()[0]
	if inner.Area() < 0.98*plane.Hull(outline...).Area() {
		return nil
	}
	longest, u := -1.0, Point2{}
	for i, a := range room {
		c := room[(i+1)%len(room)]
		if d := r1(plane.Dist(a, c)); d > longest {
			longest, u = d, plane.Unit(a, c)
		}
	}
	v := plane.Left(u)
	turned := make(plane.Ring, len(outline)) // the longest side becomes the x axis
	for i, p := range outline {
		turned[i] = Point2{p.Dot(u), p.Dot(v)}
	}
	low, high := turned.Bounds()
	if !w.countable(id, spacing, high[1]-low[1]) {
		return nil
	}
	const within = 1e-3 // mm; a run exactly on the edge still counts
	count := math.Floor((high[1] - low[1] + within) / spacing)
	shape := plane.Polygon(turned)
	var line []Point2
	for k, rows := 0.0, 0; k <= count; k++ {
		y := low[1] + (high[1]-low[1]-count*spacing)/2 + k*spacing
		spans := shape.Crossings(min(max(y, low[1]+within), high[1]-within))
		if len(spans) == 0 {
			continue
		}
		from, to := spans[0][0], spans[len(spans)-1][1]
		if to-from < spacing {
			continue
		}
		if rows++; rows%2 == 0 {
			from, to = to, from
		}
		line = append(line, Point2{}.Add(from, u).Add(y, v), Point2{}.Add(to, u).Add(y, v))
	}
	return line
}

func cutPort(end string) (node, port string) {
	node, port, _ = strings.Cut(end, "/")
	return node, port
}

// waits reports whether a line has no place only because the points of the plot could not be computed.
func (w *work) waits(g *building.Segment) bool {
	if !w.plotLost {
		return false
	}
	at := func(id string) bool { id, _, _ = strings.Cut(id, "/"); return w.b.Outside(id) || w.waiting[id] }
	return at(g.From) || at(g.To) || slices.ContainsFunc(g.Route, func(v building.Via) bool { return at(v.Via) })
}

func (w *work) segment(g *building.Segment, ports map[string]Point3, nodes map[string]*Node) *Segment {
	from, okFrom := ports[g.From]
	to, okTo := ports[g.To]
	missing := func(v building.Via) bool {
		if w.b.Outside(v.Via) {
			return !w.known(v.Via)
		}
		return w.placed[v.Via] == nil
	}
	if !okFrom || !okTo || slices.ContainsFunc(g.Route, missing) {
		w.knownPart(g, ports)
		if w.waits(g) {
			w.waiting[g.ID] = true
		} else {
			w.skip(g.ID, "position_missing", g.ID)
		}
		return nil
	}
	size, _ := Sizes(g.Props["core.size"])
	result := &Segment{
		ID: g.ID, Named: g.Named, Type: g.Type, From: g.From, To: g.To, Points: []*string{nil}, Polyline: []Point3{from},
		Size: size, Props: g.Props, State: g.State.Or(), Determined: true,
	}
	var provenance []Provenance
	var on []string // points that give its places
	use := func(sigma float64, p Provenance, determined bool) {
		result.Sigma, result.Determined = max(result.Sigma, sigma), result.Determined && determined
		provenance = append(provenance, p)
	}
	for _, end := range []string{g.From, g.To} {
		id, _, _ := strings.Cut(end, "/")
		use(nodes[id].Sigma, nodes[id].Provenance, nodes[id].Determined)
		on = append(on, w.on[id]...)
	}
	outside := false
	room := func(end string) string {
		id, _ := cutPort(end)
		return nodes[id].Room
	}
	result.Ground = []*Ground{nil}
	ends := w.routeOutside(g)
	if g.Type == RainPipeType { // stands on the ground, whatever is below its foot
		ends[0], ends[len(ends)-1] = "", ""
		if len(g.Route) == 0 {
			for _, p := range w.downpipe(g.From, result.Width(), from, to) {
				result.Points, result.Polyline = append(result.Points, nil), append(result.Polyline, p)
				result.Ground = append(result.Ground, nil)
			}
		}
	}
	if g.Type == GutterType {
		result.Catchment, result.Fall = w.catchment(g, from, to), w.fall(g, from, to)
	}
	under := func(i int) { // a point of the plot: the line lies below it
		point := ends[i]
		at := w.lineGround(g, ends, i)
		outside = true
		result.Points, result.Polyline = append(result.Points, &point), append(result.Polyline, at.at(w.xy[point]))
		result.Ground = append(result.Ground, at)
		use(at.Sigma, w.weakest(point), w.determined(point) && at.Depth != nil)
		on = append(on, point)
	}
	if ends[0] != "" {
		under(0)
	}
	for i, v := range g.Route {
		if w.b.Outside(v.Via) {
			under(i + 1)
			continue
		}
		at := w.placed[v.Via]
		result.Points, result.Polyline = append(result.Points, pointer(v.Via)), append(result.Polyline, at.position)
		result.Ground = append(result.Ground, nil)
		use(at.sigma, at.provenance, at.determined)
		on = append(on, at.on...)
	}
	if ends[len(ends)-1] != "" {
		under(len(ends) - 1)
	}
	result.Determined = result.Determined && w.together(on...)
	result.Points, result.Polyline = append(result.Points, nil), append(result.Polyline, to)
	result.Ground = append(result.Ground, nil)
	rooms := make([]string, len(result.Polyline)) // from whose floors the heights count, "" for one of its own
	rooms[0], rooms[len(rooms)-1] = room(g.From), room(g.To)
	for i, id := range result.Points {
		if id != nil && result.Ground[i] == nil {
			rooms[i] = w.placed[*id].room
		}
	}
	legs := make([]float64, len(result.Polyline)) // from the point before
	for i, p := range result.Polyline[1:] {
		before := result.Polyline[i]
		if w.sameLevel(rooms[i], rooms[i+1]) {
			legs[i+1] = plane.Dist3(before, p)
		} else { // how far it goes up or down is not known
			legs[i+1], result.Determined = plane.Dist(before.Plan(), p.Plan()), false
		}
	}
	if !outside {
		result.Ground = nil
	} else {
		w.breaks(result.Polyline, result.Ground)
		if t := w.b.System(w.b.Owner(g.ID)).Type; t == "plumb:waste_water" || t == "plumb:rain_water" || t == "plumb:drainage" { // others need none
			falls(result.Polyline, result.Ground)
		}
		result.LengthOutside = w.lengthOutside(result, legs)
	}
	result.Provenance = observation.Weakest(provenance...)
	low, high := math.Inf(1), math.Inf(-1) // inside the house
	first, last := len(w.b.Storeys), -1
	for i, p := range result.Polyline {
		if !outside || result.Ground[i] == nil && (i > 0 || ends[0] == "") && (i < len(result.Polyline)-1 || ends[len(ends)-1] == "") {
			if storey := w.b.Owner(rooms[i]); rooms[i] != "" && !w.levelKnown(storey) {
				at := w.b.StoreyIndex(storey)
				first, last = min(first, at), max(last, at)
			} else {
				low, high = min(low, p[2]), max(high, p[2])
			}
		}
		result.Length += legs[i]
	}
	result.Length = r1(result.Length)
	if low <= high {
		// pipes in the floor belong to the storey they supply, not to the one below
		first, last = min(first, w.storeyAt(low, floorBuildUp)), max(last, w.storeyAt(high, floorBuildUp))
	}
	if result.Storeys = []string{}; first <= last { // otherwise it never enters the house
		result.Storeys = w.storeyRange(first, last)
	}
	return result
}

// sameLevel reports whether heights in two rooms can be compared. A room without a name stands for a height of its own.
func (w *work) sameLevel(a, b string) bool {
	known := func(room string) bool { return room == "" || w.floorKnown(room) }
	if known(a) || known(b) {
		return known(a) && known(b)
	}
	return w.b.Owner(a) == w.b.Owner(b)
}
