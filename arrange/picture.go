package arrange

import (
	"bytes"
	"cmp"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/picture"
	"github.com/layer87-labs/nosquare/internal/plane"
)

const (
	pictureWidth  = 960
	pictureHeight = 720
	margin        = 44.0
	nameLength    = 24
	mostFaces     = 6000   // of all furniture in the 3D view; beyond that a piece is drawn as a box
	cutAt         = 1000.0 // mm; where walls end when nobody knows the height of the room
)

var (
	ink     = color.RGBA{38, 40, 44, 255}
	faint   = color.RGBA{120, 124, 130, 255}
	paper   = color.RGBA{252, 252, 250, 255}
	pillow  = color.RGBA{255, 255, 255, 235}
	masonry = color.RGBA{92, 96, 102, 255}
	boards  = color.RGBA{228, 216, 198, 255}
	plaster = color.RGBA{238, 236, 230, 255}
	glass   = color.RGBA{70, 140, 170, 255}
	accent  = color.RGBA{176, 74, 30, 255}
)

func encode(img image.Image) ([]byte, error) {
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, img); err != nil {
		return nil, fault.Wrap(fault.IO, "picture", err)
	}
	return out.Bytes(), nil
}

// label is what a piece is called in a picture. A name is a text of a stranger.
func (p *Piece) label() string {
	number := ""
	if strings.HasSuffix(p.Name, p.number) {
		number = p.number
	}
	name := cmp.Or(picture.Readable(strings.TrimSuffix(p.Name, number), nameLength-len(number)), p.Template) + number
	if slices.Contains([]string{p.Sizes["width"], p.Sizes["depth"], p.Sizes["height"]}, "unknown") {
		name += " (?)"
	}
	return name
}

func (r *Room) notes(view bool) string {
	var notes []string
	if view && r.Height == 0 {
		notes = append(notes, r.t("Height of the room not known, walls cut off."))
	}
	if view && r.Height > 0 && r.Lowest < r.Height-atLeast {
		notes = append(notes, r.t("The ceiling is %s to %s cm high.", r.cm(r.Lowest), r.cm(r.Height)))
	}
	if slices.ContainsFunc(r.Pieces, func(p Piece) bool { return strings.HasSuffix(p.label(), "(?)") }) {
		notes = append(notes, r.t("(?): a size is not known, drawn with a usual one."))
	}
	return strings.Join(notes, " ")
}

func caption(img *image.RGBA, title, note string) {
	picture.Text(img, plane.P2{20, 32}, title, 20, ink)
	if note != "" {
		picture.Text(img, plane.P2{20, pictureHeight - 14}, note, 15, accent)
	}
}

// tag writes a word on a light ground, around a point, a little higher when something is written there already.
func tag(img *image.RGBA, at plane.P2, text string, size float64, taken *[][2]plane.P2) {
	w, h := picture.TextWidth(text, size)+12, size+8
	x := min(max(at[0]-w/2, 4), pictureWidth-w-4)
	y := min(max(at[1]-h/2, 40), pictureHeight-h-34)
	for range 12 {
		i := slices.IndexFunc(*taken, func(b [2]plane.P2) bool { return x < b[1][0] && x+w > b[0][0] && y < b[1][1] && y+h > b[0][1] })
		if i < 0 || (*taken)[i][0][1]-h-2 < 40 {
			break
		}
		y = (*taken)[i][0][1] - h - 2
	}
	*taken = append(*taken, [2]plane.P2{{x, y}, {x + w, y + h}})
	ring := []plane.P2{{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}}
	picture.Fill(img, [][]plane.P2{ring}, pillow)
	picture.Line(img, append(ring, ring[0]), 1, 0, faint)
	picture.Text(img, plane.P2{x + 6, y + h - 4 - size*0.16}, text, size, ink)
}

// View is the room from above its lower side in the plan as a PNG, without the walls that would hide it, so that left in
// the plan is left in the picture, whatever stands in the room. from is the number of a corner to look from instead.
func (r *Room) View(from string) ([]byte, error) {
	low, high := plane.P2{math.Inf(1), math.Inf(1)}, plane.P2{math.Inf(-1), math.Inf(-1)}
	for _, p := range r.ring {
		q := r.frame.to(p)
		low, high = plane.P2{min(low[0], q[0]), min(low[1], q[1])}, plane.P2{max(high[0], q[0]), max(high[1], q[1])}
	}
	middle := plane.Mid(low, high)
	wall := cmp.Or(r.Height, cutAt)
	side, wide := plane.P2{0, -1}, 28.0 // degrees; from far away, so that what is behind something is not moved sideways
	if from != "" {
		i := slices.IndexFunc(r.Corners, func(c Corner) bool { return c.Corner == strings.TrimSpace(from) })
		if i < 0 {
			var known []string
			for _, c := range r.Corners {
				known = append(known, c.Corner)
			}
			return nil, fault.New(fault.Usage, "from", "the room has no such corner, only %s", strings.Join(known, ", "))
		}
		side, wide = plane.Unit(middle, plane.P2{r.Corners[i].X, r.Corners[i].Y}), 38
		// a little beside the diagonal, so that the edges do not fall into one line
		sin, cos := math.Sincos(8 * math.Pi / 180)
		side = plane.P2{side[0]*cos - side[1]*sin, side[0]*sin + side[1]*cos}
	}
	camera := picture.Camera{At: r.frame.from(middle).At(r.floor + wall*0.3), Angle: wide}
	const steep = 42 * math.Pi / 180
	direction := plane.P2{}.Add(side[0], r.frame.u).Add(side[1], plane.Left(r.frame.u))
	aside := plane.Left(direction)
	camera.Light = plane.P2{}.Add(0.75, direction).Add(0.12, aside).At(0.8)
	for away := 1000.0; away < 1e6; away *= 1.04 {
		camera.From = camera.At.Plan().Add(away*math.Cos(steep), direction).At(camera.At[2] + away*math.Sin(steep))
		if !slices.ContainsFunc(r.ring, func(p plane.P2) bool {
			for _, z := range []float64{r.floor, r.floor + wall} {
				at, ahead := camera.Point(p.At(z), pictureWidth, pictureHeight)
				if !ahead || at[0] < margin || at[0] > pictureWidth-margin || at[1] < margin+10 || at[1] > pictureHeight-margin {
					return true
				}
			}
			return false
		}) {
			break
		}
	}
	img := picture.Draw(r.faces(wall), camera, pictureWidth, pictureHeight)
	caption(img, picture.Readable(r.Name, 2*nameLength), r.notes(true))
	for _, o := range r.Openings { // of the walls that are left out only the edges
		if o.inward.Dot(camera.From.Plan().Sub(plane.Mid(o.a, o.b))) > 0 {
			continue
		}
		bottom, top := max(o.low, r.floor), min(o.high, r.floor+wall)
		var edges []plane.P2
		for _, p := range []plane.P3{o.a.At(bottom), o.b.At(bottom), o.b.At(top), o.a.At(top), o.a.At(bottom)} {
			at, _ := camera.Point(p, pictureWidth, pictureHeight)
			edges = append(edges, at)
		}
		if top > bottom {
			picture.Line(img, edges, 1.5, 6, glass)
		}
	}
	var taken [][2]plane.P2
	center, _ := camera.Point(camera.At, pictureWidth, pictureHeight)
	for _, c := range r.Corners { // outside of the room, where no furniture is
		p := r.frame.from(plane.P2{c.X, c.Y})
		z := r.floor
		if r.behind(p, camera.From.Plan()) {
			z = r.top(p)
		}
		at, _ := camera.Point(p.At(z), pictureWidth, pictureHeight)
		at = at.Add(18, plane.Unit(center, at))
		number(img, at, c.Corner)
		taken = append(taken, [2]plane.P2{{at[0] - 11, at[1] - 11}, {at[0] + 11, at[1] + 11}})
	}
	order := make([]int, len(r.Pieces))
	for i := range order {
		order[i] = i
	}
	points := make([]plane.P2, len(r.Pieces))
	for i, p := range r.Pieces {
		lowest, highest := p.hull.Bounds()
		points[i], _ = camera.Point(plane.Mid(lowest, highest).At(p.high), pictureWidth, pictureHeight)
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(math.Round(points[b][1]), math.Round(points[a][1])) })
	for _, i := range order {
		tag(img, points[i], r.Pieces[i].label(), 16, &taken)
	}
	return encode(img)
}

// behind reports whether both walls at a corner of the room are seen from inside.
func (r *Room) behind(corner, eye plane.P2) bool {
	n := len(r.ring)
	for i, p := range r.ring {
		if plane.Dist(p, corner) < 2 {
			before, after := r.ring[(i+n-1)%n], r.ring[(i+1)%n]
			return p.Sub(before).Cross(eye.Sub(p)) > 0 && after.Sub(p).Cross(eye.Sub(p)) > 0
		}
	}
	return false
}

// top is where the wall ends at a place.
func (r *Room) top(p plane.P2) float64 {
	if r.ceiling == nil || r.Height == 0 {
		return r.floor + cutAt
	}
	return max(r.ceiling.Z(p), r.floor)
}

// wall is a side of the room up to the ceiling, seen from inside.
func (r *Room) wall(p, q plane.P2) []plane.P3 {
	face := []plane.P3{q.At(r.floor), p.At(r.floor)}
	steps := math.Ceil(plane.Dist(p, q) / 50)
	for k := 0.0; k <= steps; k++ {
		at := p.Add(k/steps, q.Sub(p))
		next := at.At(r.top(at))
		if n := len(face); n > 3 { // straight on: the last one is not needed
			a, b := face[n-2], face[n-1]
			if along := plane.Dist(a.Plan(), at); along > 0 && math.Abs(a[2]+(next[2]-a[2])*plane.Dist(a.Plan(), b.Plan())/along-b[2]) < 1 {
				face = face[:n-1]
			}
		}
		face = append(face, next)
	}
	return face
}

func number(img *image.RGBA, at plane.P2, text string) {
	picture.Circle(img, at, 11, ink)
	picture.Circle(img, at, 10, paper)
	picture.Text(img, plane.P2{at[0] - picture.TextWidth(text, 13)/2, at[1] + 4.7}, text, 13, ink)
}

func (r *Room) faces(wall float64) (faces []picture.Face) {
	facets, highest := r.facets, r.floor
	for _, f := range r.facets {
		for _, p := range f {
			highest = max(highest, p[2])
		}
	}
	if highest-r.floor <= flat { // an old floor is never level, and its triangles say nothing about furniture
		even := make([]plane.P3, len(r.ring))
		for i, p := range r.ring {
			even[i] = p.At(r.floor)
		}
		facets = [][]plane.P3{even}
	}
	for _, f := range facets {
		faces = append(faces, picture.Face{Corners: f, Color: boards, OneSided: true, Surface: 1})
	}
	for i, p := range r.ring {
		q := r.ring[(i+1)%len(r.ring)]
		faces = append(faces, picture.Face{Corners: r.wall(p, q), Color: plaster, OneSided: true})
	}
	for _, o := range r.Openings {
		paint := picture.Tones["glass"]
		if o.Kind != "window" {
			paint = picture.Tones["light_grey"]
		}
		if o.Kind == "passage" {
			paint = picture.Tones["dark_grey"]
		}
		bottom, top := max(o.low, r.floor), min(o.high, r.floor+wall)
		if top <= bottom {
			continue
		}
		a, b := o.a.Add(6, o.inward), o.b.Add(6, o.inward) // a little in front of the wall
		if b.Sub(a).Cross(o.inward) < 0 {
			a, b = b, a
		}
		faces = append(faces, picture.Face{Corners: []plane.P3{b.At(bottom), a.At(bottom), a.At(top), b.At(top)}, Color: paint, OneSided: true})
	}
	solid := func(s geometry.Solid, c color.RGBA) { faces = append(faces, picture.Prism(s.Bottom, s.Top, c)...) }
	for _, f := range r.Fixed {
		for _, s := range f.solids {
			solid(s, picture.Tones["light_grey"])
		}
		if f.node != nil {
			ring := f.outline()
			solid(prism(ring, f.low, f.high), picture.Tones["white"])
		}
	}
	for _, p := range r.Pieces {
		if parts := len(p.parts); parts*8 > mostFaces/max(len(r.Pieces), 1) {
			solid(prism(p.hull, p.low, p.high), picture.Tones[p.parts[0].color])
			continue
		}
		for _, part := range p.parts {
			solid(part.Solid, picture.Tones[part.color])
		}
	}
	return faces
}

func prism(ring plane.Ring, low, high float64) (s geometry.Solid) {
	for _, p := range ring {
		s.Bottom, s.Top = append(s.Bottom, p.At(low)), append(s.Top, p.At(high))
	}
	return s
}

func (f *Fixed) outline() plane.Ring {
	n := f.node
	u := plane.Unit(plane.P2{}, n.Direction)
	return plane.Rectangle(n.Position.Plan(), u, plane.Left(u), [2]float64{-n.Size[0] / 2, n.Size[0] / 2}, [2]float64{0, max(n.Size[1], 20)})
}

// light is a colour on which a name can be read.
func light(name string) color.RGBA {
	c := picture.Tones[name]
	for _, channel := range []*uint8{&c.R, &c.G, &c.B} {
		*channel = uint8((int(*channel) + 255) / 2)
	}
	return c
}

// Plan is the room from above as a PNG: walls, doors, windows, sockets, radiators and the furniture with its names.
func (r *Room) Plan() ([]byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, pictureWidth, pictureHeight))
	draw.Draw(img, img.Bounds(), image.NewUniform(paper), image.Point{}, draw.Src)
	low, high := plane.P2{math.Inf(1), math.Inf(1)}, plane.P2{math.Inf(-1), math.Inf(-1)}
	for _, p := range r.ring {
		q := r.frame.to(p)
		low, high = plane.P2{min(low[0], q[0]), min(low[1], q[1])}, plane.P2{max(high[0], q[0]), max(high[1], q[1])}
	}
	const edge = 74.0 // walls, corner numbers and the scale lie there
	scale := min((pictureWidth-2*edge)/max(high[0]-low[0], 1), (pictureHeight-2*edge-20)/max(high[1]-low[1], 1))
	middle := plane.Mid(low, high)
	at := func(p plane.P2) plane.P2 {
		q := r.frame.to(p).Sub(middle)
		return plane.P2{pictureWidth/2 + q[0]*scale, pictureHeight/2 + 4 - q[1]*scale}
	}
	ring := func(ring []plane.P2) []plane.P2 {
		out := make([]plane.P2, len(ring))
		for i, p := range ring {
			out[i] = at(p)
		}
		return out
	}
	closed := func(ring []plane.P2) []plane.P2 { return append(slices.Clone(ring), ring[0]) }
	for _, w := range r.walls {
		picture.Fill(img, [][]plane.P2{ring(w)}, masonry)
	}
	room := ring(r.ring)
	picture.Fill(img, [][]plane.P2{room}, color.RGBA{255, 255, 255, 255})
	picture.Line(img, closed(room), 2, 0, ink)
	for _, o := range r.Openings {
		gap := ring([]plane.P2{o.a, o.b, o.outer[0], o.outer[1]})
		if gap[1].Sub(gap[0]).Dot(gap[3].Sub(gap[2])) > 0 {
			gap[2], gap[3] = gap[3], gap[2]
		}
		gap = convex(gap)
		if len(gap) > 0 {
			picture.Fill(img, [][]plane.P2{gap}, color.RGBA{255, 255, 255, 255})
			picture.Line(img, closed(gap), 1, 0, ink)
		}
		if o.Kind == "window" {
			a, b := at(plane.Mid(o.a, nearer(o.a, o.outer))), at(plane.Mid(o.b, nearer(o.b, o.outer)))
			picture.Line(img, []plane.P2{a, b}, 3, 0, glass)
		}
		for _, leaf := range o.leaves {
			picture.Line(img, []plane.P2{at(leaf[0]), at(leaf[2])}, 2.5, 0, ink)
			sweep := angle(leaf[1].Sub(leaf[0]), leaf[2].Sub(leaf[0]))
			var arc []plane.P2
			for i := range 25 {
				sin, cos := math.Sincos(sweep * float64(i) / 24 * math.Pi / 180)
				d := leaf[1].Sub(leaf[0])
				arc = append(arc, at(leaf[0].Add(cos, d).Add(sin, plane.Left(d))))
			}
			picture.Line(img, arc, 1, 0, faint)
		}
	}
	for _, f := range r.Fixed {
		if len(f.hull) > 0 {
			picture.Fill(img, [][]plane.P2{ring(f.hull)}, picture.Tones["light_grey"])
			picture.Line(img, closed(ring(f.hull)), 1.5, 0, ink)
		}
	}
	order := make([]int, len(r.Pieces))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(r.Pieces[a].high, r.Pieces[b].high) })
	for _, i := range order {
		p := &r.Pieces[i]
		parts := make([]int, len(p.parts))
		for k := range parts {
			parts[k] = k
		}
		slices.SortStableFunc(parts, func(a, b int) int {
			_, one := heights(p.parts[a])
			_, other := heights(p.parts[b])
			return cmp.Compare(one, other)
		})
		if len(parts)*8 > mostFaces/len(r.Pieces) {
			picture.Fill(img, [][]plane.P2{ring(p.hull)}, light(p.parts[0].color))
			parts = nil
		}
		for _, k := range parts {
			if len(p.parts[k].hull) > 0 {
				picture.Fill(img, [][]plane.P2{ring(p.parts[k].hull)}, light(p.parts[k].color))
			}
		}
		dash := 0.0
		if !p.flatKnown() {
			dash = 7
		}
		picture.Line(img, closed(ring(p.corner[:])), 1.5, dash, ink)
		picture.Line(img, []plane.P2{at(p.corner[0]), at(p.corner[1])}, 4, 0, ink) // its back
	}
	for _, f := range r.Fixed {
		if f.node == nil {
			continue
		}
		if f.node.Size[0] > 300 {
			picture.Fill(img, [][]plane.P2{ring(f.outline())}, picture.Tones["metal"])
			picture.Line(img, closed(ring(f.outline())), 1.5, 0, ink)
		} else {
			picture.Circle(img, at(f.node.Position.Plan()), 5, accent)
		}
	}
	var taken [][2]plane.P2
	for i := range r.Pieces {
		lowest, highest := r.Pieces[i].hull.Bounds()
		tag(img, at(plane.Mid(lowest, highest)), r.Pieces[i].label(), 15, &taken)
	}
	for _, c := range r.Corners {
		p := plane.P2{c.X, c.Y}
		beside := r.frame.from(p.Add(26/scale, plane.Unit(middle, p)))
		for _, d := range []plane.P2{{1, 1}, {-1, 1}, {-1, -1}, {1, -1}} { // of an L: into the missing part
			if r.ring.Contains(beside) {
				beside = r.frame.from(p.Add(18/scale, d))
			}
		}
		number(img, at(beside), c.Corner)
	}
	for _, y := range [][2]float64{{0, 44}, {pictureHeight - 42, pictureHeight}} { // thick walls end here
		picture.Fill(img, [][]plane.P2{{{0, y[0]}, {pictureWidth, y[0]}, {pictureWidth, y[1]}, {0, y[1]}}}, paper)
	}
	caption(img, picture.Readable(r.Name, 2*nameLength), r.notes(false))
	length := 1000 * scale
	bar := plane.P2{pictureWidth - 24 - length, pictureHeight - 18}
	picture.Line(img, []plane.P2{bar, bar.Add(length, plane.P2{1, 0})}, 3, 0, ink)
	picture.Text(img, plane.P2{bar[0] + length/2 - 12, bar[1] - 7}, "1 m", 14, ink)
	return encode(img)
}

func nearer(p plane.P2, two [2]plane.P2) plane.P2 {
	if plane.Dist(p, two[0]) <= plane.Dist(p, two[1]) {
		return two[0]
	}
	return two[1]
}
