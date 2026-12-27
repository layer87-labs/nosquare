// Package ifc writes a building as an IFC4 file for BIM programs: storeys, rooms, walls, openings with their windows and
// doors, slabs, roofs, stairs and the parts that carry the house. Pipes, cables, furniture and the plot are not in it.
package ifc

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// Options are what the geometry does not say.
type Options struct {
	Language string // of names; default: the one of the building
	Date     string // year-month-day, the day of the last observation
}

// Count is what a file contains.
type Count struct {
	Storeys  int `json:"storeys"`
	Spaces   int `json:"spaces"`
	Walls    int `json:"walls"`
	Openings int `json:"openings"`
	Windows  int `json:"windows"`
	Doors    int `json:"doors"`
	Slabs    int `json:"slabs"`
	Roofs    int `json:"roofs"`
	Stairs   int `json:"stairs"`
	Elements int `json:"elements"`
}

// Lost is something whose shape could not be computed, or that is in a wall of which that is true. The file says so as well.
type Lost struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`         // in the language of the file
	With   string `json:"with,omitempty"` // of what is only missing because this is
}

// Written says what is in a file.
type Written struct {
	Count
	Lost    []Lost         // a room is there without its shape, everything else is missing
	Defects []*fault.Panic // for the log
}

// elements are the classes of construction that are written; all have the attributes of a building element and a type.
var elements = []string{
	"IfcBeam", "IfcBuildingElementProxy", "IfcChimney", "IfcColumn", "IfcMember", "IfcRailing", "IfcRoof", "IfcTransportElement",
}

const farthest = 1e9 // mm

type writer struct {
	file
	ctx      context.Context
	g        *geometry.Geometry
	kit      *plane.Kit
	language string
	count    Count
	lost     []Lost

	body, reference ref // representation contexts
	building        product
	storey          map[string]product
	parts           map[string][]ref // of a storey, or of the building with the key ""
	walls           map[string]product
	layers          map[string][]ref // products by set of material layers
	sets            map[string]ref
}

// product is an object with a place; everything below it is written relative to that place.
type product struct {
	entity, place ref
	level         float64
}

// Write writes the building. The same building gives the same bytes.
func Write(ctx context.Context, out io.Writer, g *geometry.Geometry, options Options) (Written, error) {
	w := &writer{
		file: file{same: map[string]ref{}}, ctx: ctx, g: g, kit: plane.NewKit(ctx),
		language: cmp.Or(options.Language, g.Locale), storey: map[string]product{}, parts: map[string][]ref{},
		walls: map[string]product{}, layers: map[string][]ref{}, sets: map[string]ref{},
	}
	if err := w.check(); err != nil {
		return Written{}, err
	}
	w.structure()
	w.rooms()
	w.wallsAndOpenings()
	w.slabsAndRoofs()
	w.stairsAndElements()
	w.contained()
	if err := w.kit.Err(); err != nil {
		return Written{}, err
	}
	if err := ctx.Err(); err != nil {
		return Written{}, err
	}
	w.missing()
	date := cmp.Or(options.Date, "1970-01-01") + "T00:00:00" // the format demands a time; without one the epoch says "unknown"
	program := g.Generator.Tool + " " + g.Generator.Version
	_, err := fmt.Fprintf(out, "ISO-10303-21;\nHEADER;\nFILE_DESCRIPTION(('ViewDefinition [ReferenceView_V1.2]'),'2;1');\n"+
		"FILE_NAME(%s,%s,(''),(''),%s,%s,'');\nFILE_SCHEMA(('IFC4'));\nENDSEC;\nDATA;\n%sENDSEC;\nEND-ISO-10303-21;\n",
		quoted(g.Building.ID+".ifc"), quoted(date), quoted(program), quoted(program), w.file.body.Bytes())
	return Written{w.count, w.lost, w.kit.Defects}, err
}

// check refuses what would become a wrong file without a word: a geometry.json may come from anywhere.
func (w *writer) check() error {
	if major, _, _ := strings.Cut(w.g.Version, "."); !nosquare.IsGeometry(w.g.Format) || major != "1" {
		return fault.New(fault.Geometry, "geometry.json", "expected %s version 1.x, got %q", nosquare.GeometryFormat, w.g.Version)
	}
	var problems []error
	if len(w.g.Storeys) == 0 {
		problems = append(problems, fault.New(fault.Geometry, "geometry.json", "has no storeys"))
	}
	levels := map[string]bool{}
	for _, s := range w.g.Storeys {
		if levels[s.ID] = true; s.Elevation.Value == nil {
			problems = append(problems, fault.New(fault.Geometry, s.ID, "has no elevation"))
		}
	}
	for _, r := range w.g.Rooms {
		if !levels[r.Storey] {
			problems = append(problems, fault.New(fault.Geometry, r.ID, "stands on an unknown storey"))
		}
	}
	return errors.Join(problems...)
}

func (w *writer) name(n building.Named) any {
	if name := n.Names[w.language]; name != "" {
		return name
	}
	if n.Name != nil && *n.Name != "" {
		return *n.Name
	}
	return nil
}

// label is the name of an object, or that of its type.
func (w *writer) label(n building.Named, kind string) any {
	if name := w.name(n); name != nil {
		return name
	}
	names := w.g.Types[kind].Names
	return cmp.Or(names[w.language], names["en"], kind)
}

func (w *writer) guid(id string) string { return guid(w.g.Building.ID + "/" + id) }

func existing(s building.State) bool {
	return s == building.Existing || s == building.UnderConstruction
}

func (w *writer) at(above ref, level float64) ref {
	place := w.shared("IFCAXIS2PLACEMENT3D", w.shared("IFCCARTESIANPOINT", []float64{0, 0, level}), ref(0), ref(0))
	return w.add("IFCLOCALPLACEMENT", above, place)
}

// structure is project, site, building and storeys.
func (w *writer) structure() {
	units := w.add("IFCUNITASSIGNMENT", []ref{
		w.add("IFCSIUNIT", derived{}, enum("LENGTHUNIT"), enum("MILLI"), enum("METRE")),
		w.add("IFCSIUNIT", derived{}, enum("AREAUNIT"), nil, enum("SQUARE_METRE")),
		w.add("IFCSIUNIT", derived{}, enum("VOLUMEUNIT"), nil, enum("CUBIC_METRE")),
		w.add("IFCSIUNIT", derived{}, enum("PLANEANGLEUNIT"), nil, enum("RADIAN")),
	})
	origin := w.shared("IFCAXIS2PLACEMENT3D", w.shared("IFCCARTESIANPOINT", []float64{0, 0, 0}), ref(0), ref(0))
	north := ref(0)
	if angle := w.g.Building.North; angle != nil {
		y, x := math.Sincos(*angle * math.Pi / 180)
		north = w.add("IFCDIRECTION", []float64{x, y})
	}
	model := w.add("IFCGEOMETRICREPRESENTATIONCONTEXT", nil, "Model", 3, 0.01, origin, north)
	sub := func(name string) ref {
		return w.add("IFCGEOMETRICREPRESENTATIONSUBCONTEXT", name, "Model", derived{}, derived{}, derived{}, derived{}, model,
			nil, enum("MODEL_VIEW"), nil)
	}
	w.body, w.reference = sub("Body"), sub("Reference")

	name := w.name(w.g.Building.Named)
	project := w.add("IFCPROJECT", w.guid("project"), nil, name, nil, nil, nil, nil, []ref{model}, units)
	site := product{place: w.at(0, 0)}
	site.entity = w.add("IFCSITE", w.guid("site"), nil, nil, nil, nil, site.place, nil, nil, enum("ELEMENT"),
		nil, nil, nil, nil, nil)
	w.building.place = w.at(site.place, 0)
	var terrain *float64
	if ground := w.g.Building.Ground; ground != nil {
		terrain = ground.Value
	}
	var remark any
	if missing := w.g.Incomplete(w.language); missing != "" {
		remark = missing
	}
	w.building.entity = w.add("IFCBUILDING", w.guid(w.g.Building.ID), nil, name, remark, nil, w.building.place, nil, nil,
		enum("ELEMENT"), nil, terrain, nil)
	if ground := w.g.Building.Ground; ground != nil && ground.Value != nil {
		w.describe(w.building.entity, w.g.Building.ID, "Nosquare_Survey", certainty("Terrain", ground.Provenance, ground.Determined)...)
	}
	w.aggregate("project", project, site.entity)
	w.aggregate("site", site.entity, w.building.entity)

	storeys := slices.SortedStableFunc(slices.Values(w.g.Storeys), func(a, b *geometry.Storey) int { return a.Order - b.Order })
	var all []ref
	for _, s := range storeys {
		level := *s.Elevation.Value
		p := product{place: w.at(w.building.place, level), level: level}
		p.entity = w.add("IFCBUILDINGSTOREY", w.guid(s.ID), nil, cmpAny(w.name(s.Named), s.ID), nil, nil, p.place, nil, nil,
			enum("ELEMENT"), level)
		w.storey[s.ID] = p
		all = append(all, p.entity)
		w.count.Storeys++
		w.survey(p.entity, s.ID, s.Elevation.Provenance, s.Elevation.Determined)
	}
	w.aggregate("building", w.building.entity, all...)
}

func cmpAny(name any, otherwise string) any {
	if name == nil {
		return otherwise
	}
	return name
}

func (w *writer) aggregate(id string, whole ref, parts ...ref) {
	if len(parts) > 0 {
		w.add("IFCRELAGGREGATES", w.guid("parts of "+id), nil, nil, nil, whole, parts)
	}
}

// shape writes solids relative to a level. It is zero when nothing has a volume, and when the shape cannot be computed: then
// the object is lost.
func (w *writer) shape(context ref, id string, solids func() []geometry.Solid, level float64) ref {
	var hulls []hull // all before the first line, so that nothing half done gets into the file
	if err := w.kit.Try(func() {
		for _, s := range solids() {
			if h := hullOf(w.ctx, s); len(h.faces) > 0 {
				hulls = append(hulls, h)
			}
		}
	}); err != nil {
		w.lose(id, err)
		return 0
	}
	var items []ref
	for _, h := range hulls {
		points := make([][]float64, len(h.points))
		for i, p := range h.points {
			points[i] = []float64{p[0], p[1], p[2] - level}
			if max(math.Abs(p[0]), math.Abs(p[1]), math.Abs(p[2])) > farthest {
				w.kit.Fail(fault.New(fault.Geometry, "geometry.json", "a point lies more than 1000 km away"))
				return 0
			}
		}
		faces := make([]ref, len(h.faces))
		for i, f := range h.faces {
			corners := make([]int, len(f))
			for k, c := range f {
				corners[k] = c + 1
			}
			faces[i] = w.shared("IFCINDEXEDPOLYGONALFACE", corners)
		}
		list := w.add("IFCCARTESIANPOINTLIST3D", points)
		items = append(items, w.add("IFCPOLYGONALFACESET", list, true, faces, nil))
	}
	if len(items) == 0 {
		return 0
	}
	kind := "Body"
	if context == w.reference {
		kind = "Reference"
	}
	return w.add("IFCPRODUCTDEFINITIONSHAPE", nil, nil,
		[]ref{w.add("IFCSHAPEREPRESENTATION", context, kind, "Tessellation", items)})
}

// these are solids that are there already.
func these(solids ...geometry.Solid) func() []geometry.Solid {
	return func() []geometry.Solid { return solids }
}

func (w *writer) isLost(id string) bool {
	return slices.ContainsFunc(w.lost, func(x Lost) bool { return x.ID == id })
}

func (w *writer) lose(id string, err error) {
	if w.isLost(id) {
		return // a hole and the window in it
	}
	said := i18n.M("%s", err.Error())
	if known := new(fault.Error); errors.As(err, &known) {
		said = known.Text()
	}
	w.lost = append(w.lost, Lost{ID: id, Reason: said.In(w.language)})
}

// missing says at the building what is not in the file as it should be. The remark that begins the file was written before
// anybody knew.
func (w *writer) missing() {
	var lines []property
	for _, x := range w.lost {
		text := x.Reason
		if x.With == "" {
			text = i18n.T(w.language, "The shape could not be computed: %s", text)
		}
		lines = append(lines, property{x.ID, typed{"IFCTEXT", text}})
	}
	w.describe(w.building.entity, w.g.Building.ID, "Nosquare_Missing", lines...)
}

// property is one line of a set; those without a value are left out.
type property struct {
	name  string
	value any
}

// describe gives an object a set of properties.
func (w *writer) describe(object ref, id, set string, properties ...property) {
	var lines []ref
	for _, p := range properties {
		if p.value != nil {
			lines = append(lines, w.shared("IFCPROPERTYSINGLEVALUE", p.name, nil, p.value, nil))
		}
	}
	if len(lines) > 0 {
		s := w.add("IFCPROPERTYSET", w.guid(id+"/"+set), nil, set, nil, lines)
		w.add("IFCRELDEFINESBYPROPERTIES", w.guid(id+"/"+set+"/of"), nil, nil, nil, []ref{object}, s)
	}
}

// survey says how well the place and size of an object are known.
func (w *writer) survey(object ref, id string, source geometry.Provenance, determined bool, more ...property) {
	w.describe(object, id, "Nosquare_Survey", append([]property{
		{"Id", typed{"IFCIDENTIFIER", id}}, {"Provenance", typed{"IFCLABEL", string(source)}},
		{"Determined", typed{"IFCBOOLEAN", determined}},
	}, more...)...)
}

// certainty says the same of one value of an object.
func certainty(value string, source geometry.Provenance, determined bool) []property {
	return []property{
		{value + "Provenance", typed{"IFCLABEL", string(source)}}, {value + "Determined", typed{"IFCBOOLEAN", determined}},
	}
}

func (w *writer) quantities(object ref, id, set string, lines ...ref) {
	s := w.add("IFCELEMENTQUANTITY", w.guid(id+"/"+set), nil, set, nil, nil, lines)
	w.add("IFCRELDEFINESBYPROPERTIES", w.guid(id+"/"+set+"/of"), nil, nil, nil, []ref{object}, s)
}

func length(name string, value *float64) property {
	if value == nil {
		return property{name: name}
	}
	return property{name, typed{"IFCLENGTHMEASURE", *value}}
}

func boolean(name string, value *bool) property {
	if value == nil {
		return property{name: name}
	}
	return property{name, typed{"IFCBOOLEAN", *value}}
}

func (w *writer) rooms() {
	spaces := map[string][]ref{}
	for _, r := range w.g.Rooms {
		storey, known := w.storey[r.Storey]
		if !known || !existing(r.State) {
			continue
		}
		place := w.at(storey.place, 0)
		lost := len(w.lost)
		body := w.shape(w.body, r.ID, func() []geometry.Solid { return spaceOf(w.kit, r, storey.level) }, storey.level)
		var remark any
		if len(w.lost) > lost {
			remark = i18n.T(w.language, "The shape could not be computed: %s", w.lost[lost].Reason)
		}
		space := w.add("IFCSPACE", w.guid(r.ID), nil, r.ID, remark, nil, place, body, w.label(r.Named, r.Type), enum("ELEMENT"),
			enum("INTERNAL"), nil)
		spaces[r.Storey] = append(spaces[r.Storey], space)
		w.count.Spaces++
		height := r.ClearHeight
		w.survey(space, r.ID, r.Provenance, r.Determined, append(certainty("ClearHeight", height.Provenance, height.Determined),
			length("ClearHeightDeviation", height.Sigma))...)
		if !r.Determined {
			continue // its size is a guess: a list of areas must not count it
		}
		lines := []ref{w.add("IFCQUANTITYLENGTH", "NetPerimeter", nil, nil, r.Perimeter, nil)}
		if r.Area.Value != nil {
			lines = append(lines, w.add("IFCQUANTITYAREA", "NetFloorArea", nil, nil, *r.Area.Value, nil))
		}
		if height.Determined {
			lines = append(lines, w.add("IFCQUANTITYVOLUME", "NetVolume", nil, nil, r.Volume, nil))
			if height.Max-height.Min < 1 {
				lines = append(lines, w.add("IFCQUANTITYLENGTH", "FinishCeilingHeight", nil, nil, height.Min, nil))
			}
		}
		w.quantities(space, r.ID, "Qto_SpaceBaseQuantities", lines...)
	}
	for _, id := range slices.Sorted(maps.Keys(spaces)) {
		w.aggregate(id, w.storey[id].entity, spaces[id]...)
	}
}

// element writes a part of the construction and puts it into its storey, or into the building when it has none.
func (w *writer) element(class, id, storey string, name any, solids []geometry.Solid, more ...any) (product, bool) {
	in, known := w.storey[storey]
	if !known {
		in, storey = w.building, ""
	}
	p, ok := w.piece(class, id, in, name, solids, more...)
	if ok {
		w.parts[storey] = append(w.parts[storey], p.entity)
	}
	return p, ok
}

// piece writes a part of the construction without saying what it belongs to.
func (w *writer) piece(class, id string, in product, name any, solids []geometry.Solid, more ...any) (product, bool) {
	body := w.shape(w.body, id, these(solids...), in.level)
	if body == 0 {
		return product{}, false
	}
	p := product{place: w.at(in.place, 0), level: in.level}
	attributes := append([]any{w.guid(id), nil, name, nil, nil, p.place, body, id}, more...)
	p.entity = w.add(strings.ToUpper(class), attributes...)
	return p, true
}

func (w *writer) wallsAndOpenings() {
	for _, x := range w.g.Walls {
		if !existing(x.State) {
			continue
		}
		p, ok := w.element("IfcWall", x.ID, x.Storey, w.label(x.Named, x.Type), x.Solids, nil)
		if !ok {
			continue
		}
		w.walls[x.ID] = p
		w.count.Walls++
		w.survey(p.entity, x.ID, x.Provenance, x.Determined)
		external := x.External
		w.describe(p.entity, x.ID, "Pset_WallCommon", boolean("IsExternal", &external), boolean("LoadBearing", x.LoadBearing))
		if x.Thickness.Determined {
			w.quantities(p.entity, x.ID, "Qto_WallBaseQuantities", w.add("IFCQUANTITYLENGTH", "Width", nil, nil, x.Thickness.Mean, nil))
		}
		w.material(p.entity, x)
	}
	for _, key := range slices.Sorted(maps.Keys(w.layers)) {
		w.add("IFCRELASSOCIATESMATERIAL", w.guid("material/"+key), nil, nil, nil, w.layers[key], w.sets[key])
	}
	for _, o := range w.g.Openings {
		if existing(o.State) {
			w.opening(o)
		}
	}
}

// material records the layers of a wall when the thickness of all is known.
func (w *writer) material(object ref, x *geometry.Wall) {
	var key string
	for _, l := range x.Layers {
		if l.Thickness.Value == nil || *l.Thickness.Value <= 0 {
			return
		}
		key += fmt.Sprintf("%s/%s/%s;", l.Material, l.Function, number(*l.Thickness.Value))
	}
	if key == "" {
		return
	}
	if w.sets[key] == 0 {
		layers := make([]ref, len(x.Layers)) // of this set alone, as the standard demands
		for i, l := range x.Layers {
			layers[i] = w.add("IFCMATERIALLAYER", w.substance(l.Material), *l.Thickness.Value, nil, l.Function, nil, nil, nil)
		}
		w.sets[key] = w.add("IFCMATERIALLAYERSET", layers, nil, nil)
	}
	w.layers[key] = append(w.layers[key], object)
}

func (w *writer) substance(material string) ref {
	known := w.g.Materials[material]
	return w.shared("IFCMATERIAL", cmp.Or(known.Names[w.language], known.Names["en"], material), nil, nil)
}

// opening writes the hole, once for every wall it goes through, and what closes it. The walls have the hole already, so
// it is there for reference: nobody has to cut it again.
func (w *writer) opening(o *geometry.Opening) {
	walls := o.Walls
	if len(walls) == 0 {
		walls = []string{o.Wall}
	}
	class := w.g.Types[o.Type].IFC
	for i, id := range walls {
		wall, ok := w.walls[id]
		if !ok {
			if w.isLost(id) && !w.isLost(o.ID) { // it has no place without the wall
				w.lost = append(w.lost, Lost{o.ID, i18n.T(w.language, "It is in %s, which could not be computed.", id), id})
			}
			continue
		}
		key := o.ID + "/hole"
		if i > 0 {
			key += "/" + id
		}
		place := w.at(wall.place, 0)
		hole := w.add("IFCOPENINGELEMENT", w.guid(key), nil, w.label(o.Named, o.Type), nil, nil, place,
			w.shape(w.reference, o.ID, func() []geometry.Solid { return []geometry.Solid{between(o, 0, 1)} }, wall.level), o.ID, enum("OPENING"))
		w.add("IFCRELVOIDSELEMENT", w.guid(key+"/of"), nil, nil, nil, wall.entity, hole)
		w.count.Openings++
		if i > 0 || class == "IfcOpeningElement" {
			continue
		}
		door := class == "IfcDoor"
		class := "IfcWindow"
		if door {
			class = "IfcDoor"
		}
		p, ok := w.element(class, o.ID, o.Storey, w.label(o.Named, o.Type), filling(o, door),
			o.Height.Value, o.Width.Value, nil, nil, nil)
		if !ok {
			continue
		}
		if door {
			w.count.Doors++
		} else {
			w.count.Windows++
		}
		w.add("IFCRELFILLSELEMENT", w.guid(o.ID+"/fills"), nil, nil, nil, hole, p.entity)
		w.survey(p.entity, o.ID, o.Provenance, o.Determined, length("SillHeight", o.SillHeight.Value))
	}
}

func (w *writer) slabsAndRoofs() {
	rooms := map[string]any{}
	for _, r := range w.g.Rooms {
		rooms[r.ID] = w.label(r.Named, r.Type)
	}
	for _, s := range w.g.Slabs {
		if !existing(s.State) {
			continue
		}
		if p, ok := w.element("IfcSlab", s.ID, s.Storey, rooms[s.Room], s.Solids, enum("FLOOR")); ok {
			w.count.Slabs++
			w.survey(p.entity, s.ID, s.Provenance, s.Determined)
		}
	}
	for _, r := range w.g.Roofs {
		if !existing(r.State) {
			continue
		}
		var parts []ref
		for _, x := range r.Planes {
			id := r.ID + "/" + x.ID // the planes of every roof have names of their own
			solid := []geometry.Solid{{Bottom: x.Underside, Top: x.Ring}}
			if p, ok := w.piece("IfcSlab", id, w.building, w.label(r.Named, r.Type), solid, enum("ROOF")); ok {
				parts = append(parts, p.entity)
				if x.Material != nil {
					w.add("IFCRELASSOCIATESMATERIAL", w.guid(id+"/material"), nil, nil, nil, []ref{p.entity},
						w.substance(*x.Material))
				}
			}
		}
		if p, ok := w.piece("IfcWall", r.ID+"/cheeks", w.building, w.label(r.Named, r.Type), r.Cheeks, nil); ok {
			parts = append(parts, p.entity)
		}
		if len(parts) == 0 {
			continue
		}
		roof := w.add("IFCROOF", w.guid(r.ID), nil, w.label(r.Named, r.Type), nil, nil, w.at(w.building.place, 0), nil, r.ID, nil)
		w.aggregate(r.ID, roof, parts...)
		w.parts[""] = append(w.parts[""], roof)
		w.survey(roof, r.ID, r.Provenance, r.Determined)
		w.count.Roofs++
	}
}

func (w *writer) stairsAndElements() {
	for _, s := range w.g.Stairs {
		if !existing(s.State) {
			continue
		}
		if p, ok := w.element("IfcStair", s.ID, s.From, w.label(s.Named, s.Type), s.Solids, nil); ok {
			w.count.Stairs++
			w.survey(p.entity, s.ID, s.Provenance, s.Determined)
			w.describe(p.entity, s.ID, "Pset_StairCommon", property{"NumberOfRiser", typed{"IFCCOUNTMEASURE", s.Risers}},
				property{"RiserHeight", positive(s.Rise.Value)}, property{"TreadLength", positive(s.Going.Value)})
		}
	}
	for _, e := range w.g.Elements {
		class := w.g.Types[e.Type].IFC
		more := []any{nil}
		switch {
		case !existing(e.State):
			continue
		case class == "IfcWindow": // in a roof
			more = []any{e.Size[1], e.Size[0], nil, nil, nil}
		case !slices.Contains(elements, class):
			continue
		}
		if p, ok := w.element(class, e.ID, e.Storey, w.label(e.Named, e.Type), e.Solids, more...); ok {
			if class == "IfcWindow" {
				w.count.Windows++
			} else {
				w.count.Elements++
			}
			w.survey(p.entity, e.ID, e.Provenance, e.Determined)
		}
	}
	for _, f := range w.g.Solar { // one part for a field, as one takes it down
		if !existing(f.State) || len(f.Panels) == 0 {
			continue
		}
		solids := make([]geometry.Solid, len(f.Panels))
		for i, p := range f.Panels {
			solids[i] = p.Solid
		}
		if p, ok := w.element("IfcBuildingElementProxy", f.ID, "", w.label(f.Named, f.Type), solids, nil); ok {
			w.count.Elements++
			w.survey(p.entity, f.ID, f.Provenance, f.Determined)
		}
	}
}

func positive(value *float64) any {
	if value == nil || *value <= 0 {
		return nil
	}
	return typed{"IFCPOSITIVELENGTHMEASURE", *value}
}

// contained says which parts are in which storey.
func (w *writer) contained() {
	for _, id := range slices.Sorted(maps.Keys(w.parts)) {
		in := w.building
		if id != "" {
			in = w.storey[id]
		}
		w.add("IFCRELCONTAINEDINSPATIALSTRUCTURE", w.guid("in "+cmp.Or(id, "building")), nil, nil, nil, w.parts[id], in.entity)
	}
}
