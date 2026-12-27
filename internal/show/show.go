// Package show makes pictures of a whole building, a storey or a room, without a browser: for somebody who talks about the
// building with an AI, and for a look at what a change does.
package show

import (
	"bytes"
	"context"
	"errors"
	"image/png"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/picture"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/planning"
)

// What is to be shown, and from where.
type What struct {
	Of      string // house, storey or room; empty: what the ids say, or the house
	Storey  string
	Room    string
	From    string // letter of a side, two of them for the corner between, above, or empty
	Without bool   // the plan
	// FoundLines is how many lines somebody came across. The picture does not have them, and says so.
	FoundLines int
	// Model and Skipped are where the geometry comes from. What has no place is in the model alone, and is named from there.
	Model   *building.Building
	Skipped []geometry.Skipped
}

// Seen says what a picture shows, for somebody who cannot tell from the picture alone.
type Seen struct {
	Of       string  `json:"of"`
	ID       string  `json:"id,omitempty"`
	Name     string  `json:"name,omitempty"`
	From     string  `json:"seen_from"`
	Planned  []Thing `json:"planned"`   // see-through with dashed edges; furniture and solar panels are solid
	Rough    []Thing `json:"estimated"` // their place or size is not known well enough, or nobody has measured it
	NotDrawn []Thing `json:"not_drawn"`
	// More counts what did not fit into the lists.
	More    int      `json:"more,omitempty"`
	Remarks []string `json:"remarks"`
}

// Thing is an object of the building.
type Thing struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	Why  string `json:"why,omitempty"`
}

const (
	width, height = 960, 720
	margin        = 36.0
	listed        = 40
	many          = 10      // so many estimates of a kind are named, more are counted
	widest        = 2e6     // mm; in a larger picture nobody would see a house
	maxWork       = 30e6    // steps along lines, each against a corner of a room
	maxFaces      = 60_000  // the office has 24 000; as many take about 10 MB of the memory of one run
	maxBytes      = 1 << 20 // the examples take up to 160 kB
	cutAt         = 1200.0  // mm above the floor: where the walls of a storey end
	overhead      = 1900.0  // what begins higher hangs over the heads
	above         = "above"
)

type scene struct {
	g        *geometry.Geometry
	what     What
	lang     string
	parts    []picture.Part
	looks    map[string]int // which part a look has
	corners  [2]plane.P3    // of what has to be in the picture
	toEye    plane.P2       // from the middle to the eye, as a direction in plan
	seen     *Seen
	floating geometry.Floating
	told     map[string]bool
	storey   *geometry.Storey
	room     *geometry.Room
	faces    int
	work     int
	rough    map[int]*estimates // by kind
	dashed   bool               // something is
	assumed  bool               // something with closed edges is only assumed
	hidden   int                // devices behind plaster
	glazed   []string           // doors with glass
	unshut   []string           // openings with a shutter of which nothing is drawn
	boxes    bool               // boxes of shutters are drawn, and nothing else of these
	hollow   int                // hollow spaces
	roofs    bool               // a roof is drawn that is not of glass
	current  string             // what is being drawn
	drawn    map[string]bool    // what has a face in the picture
	left     map[string]bool    // what a remark counts or names as a group
}

// estimates are what is only estimated among the things of a kind.
type estimates struct {
	things []Thing
	all    int
}

// Picture draws a building as a PNG.
func Picture(ctx context.Context, g *geometry.Geometry, what What, lang string) ([]byte, *Seen, error) {
	s := newScene(g, what, lang)
	if err := s.choose(); err != nil {
		return nil, nil, err
	}
	steep, err := s.look()
	if err != nil {
		return nil, nil, err
	}
	s.fill()
	if s.full() {
		return nil, nil, s.tooMuch()
	}
	s.legend()
	if len(s.parts) == 0 || math.IsInf(s.corners[0][0], 0) {
		return nil, nil, fault.New(fault.Ref, s.seen.ID, "there is nothing here yet whose place is known, so there is no picture")
	}
	if low, high := s.corners[0], s.corners[1]; max(high[0]-low[0], high[1]-low[1], high[2]-low[2]) > widest {
		return nil, nil, fault.New(fault.Limit, "picture", "what is to be seen lies up to %.0f km apart, so nothing could be recognised. Look at a single room, or look for a wrong measurement",
			max(high[0]-low[0], high[1]-low[1], high[2]-low[2])/1e6)
	}
	img, err := picture.Scene(ctx, s.parts, s.camera(steep), width, height, background)
	if errors.Is(err, picture.ErrTooMuch) || err != nil && errors.Is(context.Cause(ctx), picture.ErrTooMuch) {
		return nil, nil, s.tooMuch()
	} else if err != nil {
		return nil, nil, err
	}
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, img); err != nil {
		return nil, nil, fault.Wrap(fault.IO, "picture", err)
	}
	if out.Len() > maxBytes {
		return nil, nil, s.tooMuch()
	}
	return out.Bytes(), s.seen, nil
}

// full says that the picture will be refused, so that nothing more is prepared for it.
func (s *scene) full() bool { return s.faces > maxFaces || s.work > maxWork }

func (s *scene) tooMuch() error {
	switch s.what.Of {
	case "storey":
		return fault.New(fault.Limit, "picture", "there is too much in this storey for one picture; look at a room instead")
	case "room":
		return fault.New(fault.Limit, "picture", "there is too much in this room for a picture")
	}
	return fault.New(fault.Limit, "picture", "there is too much in it for one picture; look at a storey or a room instead")
}

func newScene(g *geometry.Geometry, what What, lang string) *scene {
	return &scene{g: g, what: what, lang: lang, looks: map[string]int{}, floating: g.Floating(), told: map[string]bool{}, drawn: map[string]bool{}, left: map[string]bool{}, rough: map[int]*estimates{},
		corners: [2]plane.P3{{math.Inf(1), math.Inf(1), math.Inf(1)}, {math.Inf(-1), math.Inf(-1), math.Inf(-1)}},
		seen:    &Seen{Planned: []Thing{}, Rough: []Thing{}, NotDrawn: []Thing{}, Remarks: []string{}}}
}

func (s *scene) fill() {
	switch s.what.Of {
	case "house":
		s.house()
	case "storey":
		s.level()
	case "room":
		s.inside()
	}
	s.absent()
	if s.hidden > 0 {
		s.remark("Devices behind plaster are not drawn (%d).", s.hidden)
	}
	if s.hollow > 0 {
		s.remark("Hollow spaces are not drawn (%d).", s.hollow)
	}
	if s.roofs {
		s.remark("The picture has only the colours of a roof. The 3D view also shows its tiles or sheets, a box below the eaves, rafters in sight, and the usual cladding where nobody has entered one.")
	}
	if s.boxes {
		s.remark("Shutters are not drawn, only their boxes.")
	}
	if len(s.unshut) > 0 {
		s.remark("These windows and doors have shutters, which the picture does not show: %s.", some(s.unshut))
	}
	if len(s.glazed) > 0 {
		s.remark("These doors have glass, which the picture does not show: %s.", some(s.glazed))
	}
	s.estimates()
}

func (s *scene) t(text string, args ...any) string { return i18n.T(s.lang, text, args...) }

func (s *scene) remark(text string, args ...any) {
	s.seen.Remarks = append(s.seen.Remarks, s.t(text, args...))
}

func (s *scene) name(n building.Named) string {
	if name := n.Names[s.lang]; name != "" {
		return name
	}
	if n.Name != nil {
		return *n.Name
	}
	return ""
}

func (s *scene) choose() error {
	w := &s.what
	if w.Of == "" {
		switch {
		case w.Room != "":
			w.Of = "room"
		case w.Storey != "":
			w.Of = "storey"
		default:
			w.Of = "house"
		}
	}
	switch w.Of {
	case "house":
		if w.Room != "" || w.Storey != "" {
			return fault.New(fault.Usage, "of", "a picture of the house takes neither a storey nor a room")
		}
	case "storey":
		if w.Room != "" {
			return fault.New(fault.Usage, "of", "a picture of a storey takes no room")
		}
		if len(s.g.Storeys) == 1 && w.Storey == "" {
			w.Storey = s.g.Storeys[0].ID
		}
		var known []string
		for _, x := range s.g.Storeys {
			if known = append(known, x.ID); x.ID == w.Storey {
				s.storey = x
			}
		}
		if s.storey == nil {
			return fault.New(fault.Ref, "storey", "say which storey: %s", some(known))
		}
		s.seen.ID, s.seen.Name = s.storey.ID, s.name(s.storey.Named)
	case "room":
		if len(s.g.Rooms) == 1 && w.Room == "" {
			w.Room = s.g.Rooms[0].ID
		}
		var known []string
		for _, x := range s.g.Rooms {
			if w.Storey != "" && x.Storey != w.Storey {
				continue
			}
			if known = append(known, x.ID); x.ID == w.Room {
				s.room = x
			}
		}
		if s.room == nil {
			return fault.New(fault.Ref, "room", "say which room: %s", some(known))
		}
		s.seen.ID, s.seen.Name = s.room.ID, s.name(s.room.Named)
	default:
		return fault.New(fault.Usage, "of", "a picture is of house, storey or room")
	}
	s.seen.Of = w.Of
	return nil
}

// legend says what a look means, when it is in the picture.
func (s *scene) legend() {
	if len(s.seen.Planned) > 0 {
		s.remark("What is planned is see-through with dashed edges, a planned line is dashed. Planned furniture and solar panels are drawn like those that are there.")
	}
	if s.assumed {
		s.remark("Some estimates have closed edges: something about them is only assumed, such as the place or the size, and nobody has measured it.")
	}
	if s.dashed {
		s.remark("Dashed edges alone mean that place or size are not known well enough yet.")
	}
	if s.what.Of != "house" {
		s.remark("Only pipes and cables that are recorded are in the picture. There can be others.")
	}
	if s.what.FoundLines > 0 {
		s.remark("Pipes and cables that somebody came across are not in the picture (%d).", s.what.FoundLines)
	}
}

func some(ids []string) string {
	const most = 40
	if len(ids) > most {
		return strings.Join(ids[:most], ", ") + ", …"
	}
	return strings.Join(ids, ", ")
}

// look finds the direction to the eye, and how steep it looks down in degrees.
func (s *scene) look() (steep float64, err error) {
	steep = map[string]float64{"house": 28, "storey": 52, "room": 38}[s.what.Of]
	from := strings.ToUpper(strings.Join(strings.Fields(s.what.From), ""))
	sides := planning.Sides(s.g, s.lang)
	out := func(letter string) (plane.P2, bool) {
		for _, x := range sides {
			if x.Letter == letter {
				u := plane.Unit(plane.P2(x.From), plane.P2(x.To))
				return plane.P2{u[1], -u[0]}, true
			}
		}
		return plane.P2{}, false
	}
	switch {
	case from == strings.ToUpper(above):
		s.toEye, s.seen.From = plane.P2{0, -1}, s.t("from above, with the y axis of the building up")
		return 89.9, nil
	case from == "" && len(sides) < 2:
		sin, cos := math.Sincos(-60 * math.Pi / 180)
		s.toEye, s.seen.From = plane.P2{cos, sin}, s.t("from outside, a little from above")
		return steep, nil
	case from == "":
		from = sides[0].Letter + sides[1].Letter
	}
	first, one := out(from[:1])
	second, two := first, true
	if len(from) > 1 {
		second, two = out(from[1:])
	}
	sum := first.Add(1, second)
	if !one || !two || math.Hypot(sum[0], sum[1]) < 0.1 {
		var known []string
		for _, x := range sides {
			known = append(known, x.Letter)
		}
		return 0, fault.New(fault.Usage, "from", "look from a side of the house (%s), from a corner such as AB, or from above", strings.Join(known, ", "))
	}
	s.toEye = plane.Unit(plane.P2{}, sum)
	if len(from) == 1 {
		s.seen.From = s.t("from side %s of the house, a little from above", from)
		if s.what.Of == "house" {
			steep = 16
		}
		return steep, nil
	}
	// a little beside the diagonal, so that the edges of the house do not fall into one line
	sin, cos := math.Sincos(-7 * math.Pi / 180)
	s.toEye = plane.P2{s.toEye[0]*cos - s.toEye[1]*sin, s.toEye[0]*sin + s.toEye[1]*cos}
	s.seen.From = s.t("from the corner between side %s and side %s of the house, from above", from[:1], from[1:])
	return steep, nil
}

func (s *scene) camera(steep float64) picture.Camera {
	low, high := s.corners[0], s.corners[1]
	middle := plane.P3{(low[0] + high[0]) / 2, (low[1] + high[1]) / 2, (low[2] + high[2]) / 2}
	c := picture.Camera{At: middle, Angle: 26}
	sin, cos := math.Sincos(steep * math.Pi / 180)
	aside := plane.P2{-s.toEye[1], s.toEye[0]}
	c.Light = s.toEye.Add(0.55, aside).At(1.5)
	fits := func() bool {
		for k := range 8 {
			p := plane.P3{s.corners[k&1][0], s.corners[k>>1&1][1], s.corners[k>>2&1][2]}
			at, ahead := c.Point(p, width, height)
			if !ahead || at[0] < margin || at[0] > width-margin || at[1] < margin || at[1] > height-margin {
				return false
			}
		}
		return true
	}
	size := math.Sqrt(math.Pow(high[0]-low[0], 2) + math.Pow(high[1]-low[1], 2) + math.Pow(high[2]-low[2], 2))
	for away := max(size/2, 500); away < 1e8; away *= 1.02 {
		c.From = middle.Plan().Add(away*cos, s.toEye).At(middle[2] + away*sin)
		if fits() {
			break
		}
	}
	return c
}

// wanted says whether something in this state belongs into the picture.
func (s *scene) wanted(state building.State) bool {
	return state != building.Removed && (state != building.Planned || !s.what.Without)
}

// Kinds of what is counted when much of it is estimated.
const (
	rooms = iota
	walls
	openings
	floors
	lines
	devices
	others
)

// thing says what happens to an object: whether it is drawn, and it is told once when it is planned or an estimate. It is one
// when a value is missing, and also when one of the sources of its place and size is nobody's measurement.
func (s *scene) thing(kind int, id string, n building.Named, state building.State, determined bool, sources ...geometry.Provenance) bool {
	if !s.wanted(state) {
		return false
	}
	s.current = id
	if s.told[id] {
		return true
	}
	s.told[id] = true
	assumed := slices.Contains(sources, observation.Assumed)
	e := s.rough[kind]
	if e == nil {
		e = &estimates{}
		s.rough[kind] = e
	}
	e.all++
	switch {
	case state == building.Planned:
		s.list(&s.seen.Planned, Thing{ID: id, Name: s.name(n)})
	case !determined || assumed:
		e.things = append(e.things, Thing{ID: id, Name: s.name(n)})
		s.dashed, s.assumed = s.dashed || !determined, s.assumed || determined
	}
	return true
}

// guessed is for something whose place and size are known, but not all of its look.
func (s *scene) guessed(kind int, id string, n building.Named, why string) {
	e := s.rough[kind]
	if e == nil || slices.ContainsFunc(e.things, func(x Thing) bool { return x.ID == id }) || slices.ContainsFunc(s.seen.Planned, func(x Thing) bool { return x.ID == id }) {
		return
	}
	e.things = append(e.things, Thing{ID: id, Name: s.name(n), Why: s.t(why)})
	s.assumed = true
}

// estimates names what is estimated, or counts it when there is much of it.
func (s *scene) estimates() {
	var counted []string
	for kind := range others + 1 {
		e := s.rough[kind]
		if e == nil || len(e.things) == 0 {
			continue
		}
		n := len(e.things)
		if n <= many && kind != floors { // the construction of a floor has no name
			for _, x := range e.things {
				s.list(&s.seen.Rough, x)
			}
			continue
		}
		switch kind {
		case rooms:
			counted = append(counted, s.t("rooms: %d of %d", n, e.all))
		case walls:
			counted = append(counted, s.t("walls: %d of %d", n, e.all))
		case openings:
			counted = append(counted, s.t("windows and doors: %d of %d", n, e.all))
		case floors:
			counted = append(counted, s.t("floor constructions: %d of %d", n, e.all))
		case lines:
			counted = append(counted, s.t("pipes and cables: %d of %d", n, e.all))
		case devices:
			counted = append(counted, s.t("devices: %d of %d", n, e.all))
		default:
			counted = append(counted, s.t("other things: %d of %d", n, e.all))
		}
	}
	if len(counted) > 0 {
		s.remark("These are estimates as well and only counted here: %s.", strings.Join(counted, "; "))
	}
}

func (s *scene) list(to *[]Thing, x Thing) {
	if len(*to) == listed {
		s.seen.More++
		return
	}
	*to = append(*to, x)
}

// missing names something that belongs into the picture and is not drawn.
func (s *scene) missing(id string, n building.Named, state building.State, why string) {
	if s.wanted(state) && !s.told[id] {
		s.told[id] = true
		s.list(&s.seen.NotDrawn, Thing{ID: id, Name: s.name(n), Why: s.t(why)})
	}
}

// frame makes the picture wide enough for some places.
func (s *scene) frame(places ...plane.P3) {
	for _, q := range places {
		for k := range q {
			s.corners[0][k], s.corners[1][k] = min(s.corners[0][k], q[k]), max(s.corners[1][k], q[k])
		}
	}
}

// into is the part for a look; what counts for the size of the picture is framed.
func (s *scene) into(p picture.Part, name string, frame bool, faces ...[]plane.P3) {
	if s.faces += len(faces); len(faces) == 0 || s.full() { // then the picture is refused
		return
	}
	for _, f := range faces {
		if slices.ContainsFunc(f, func(p plane.P3) bool { return math.IsNaN(p[0] + p[1] + p[2]) }) {
			return
		}
	}
	if frame {
		for _, f := range faces {
			s.frame(f...)
		}
	}
	s.drawn[s.current] = true
	i, ok := s.looks[name]
	if !ok || p.Smooth {
		i = len(s.parts)
		s.looks[name], s.parts = i, append(s.parts, p)
	}
	s.parts[i].Faces = append(s.parts[i].Faces, faces...)
}

// put adds faces with the colour of a token.
func (s *scene) put(token string, state building.State, known, furniture, frame bool, faces ...[]plane.P3) {
	p := look(token, state, known, furniture)
	key := token
	if p.Dashed {
		key += " dashed"
	}
	if state == building.Planned && !furniture || state == building.UnderConstruction {
		key += " " + string(state)
	}
	s.into(p, key, frame, faces...)
}

func ring(points []geometry.Point3) []plane.P3 {
	result := make([]plane.P3, len(points))
	for i, p := range points {
		result[i] = plane.P3(p)
	}
	return result
}

func lifted(points []geometry.Point3, by float64) []plane.P3 {
	result := ring(points)
	for i := range result {
		result[i][2] += by
	}
	return result
}

// bodies are the faces of solids, cut off at a height.
func bodies(solids []geometry.Solid, end float64) (faces [][]plane.P3) {
	for _, x := range solids {
		if len(x.Bottom) != len(x.Top) || len(x.Top) < 3 {
			continue
		}
		bottom, top := ring(x.Bottom), ring(x.Top)
		if !slices.ContainsFunc(bottom, func(p plane.P3) bool { return p[2] < end }) {
			continue
		}
		for i := range top {
			top[i][2], bottom[i][2] = min(top[i][2], end), min(bottom[i][2], end)
		}
		var p picture.Part
		p.Add(bottom, top)
		faces = append(faces, p.Faces...)
	}
	return faces
}

// box stands with the middle of its back at a place; direction runs along the back.
func box(at plane.P3, direction plane.P2, size [3]float64) [][]plane.P3 {
	u := plane.Unit(plane.P2{}, direction)
	var bottom, top []plane.P3
	for _, p := range plane.Rectangle(at.Plan(), u, plane.Left(u), [2]float64{-size[0] / 2, size[0] / 2}, [2]float64{0, max(size[1], 5)}) {
		bottom, top = append(bottom, p.At(at[2])), append(top, p.At(at[2]+max(size[2], 5)))
	}
	var p picture.Part
	p.Add(bottom, top)
	return p.Faces
}

// tube is a square bar along a line; those thinner than least are drawn that thick, or they would not be seen.
func tube(line []plane.P3, thick float64) (faces [][]plane.P3) {
	r := thick / 2
	for i := 0; i+1 < len(line); i++ {
		a, b := line[i], line[i+1]
		along := plane.Dist(a.Plan(), b.Plan())
		if along < 1 {
			if math.Abs(a[2]-b[2]) < 1 {
				continue
			}
			low, high := a, b
			if low[2] > high[2] {
				low, high = high, low
			}
			faces = append(faces, box(plane.P3{low[0], low[1] - r, low[2] - r}, plane.P2{1, 0}, [3]float64{thick, thick, high[2] - low[2] + thick})...)
			continue
		}
		u := plane.Unit(a.Plan(), b.Plan())
		v := plane.Left(u)
		end := func(p plane.P3, by float64) []plane.P2 {
			q := p.Plan().Add(by, u)
			return []plane.P2{q.Add(-r, v), q.Add(r, v)}
		}
		s, e := end(a, -r), end(b, r)
		var p picture.Part
		p.Add([]plane.P3{s[0].At(a[2] - r), e[0].At(b[2] - r), e[1].At(b[2] - r), s[1].At(a[2] - r)},
			[]plane.P3{s[0].At(a[2] + r), e[0].At(b[2] + r), e[1].At(b[2] + r), s[1].At(a[2] + r)})
		faces = append(faces, p.Faces...)
	}
	return faces
}
