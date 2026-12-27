package survey

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/furniture"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/object"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/plot"
	"github.com/layer87-labs/nosquare/property"
	"github.com/layer87-labs/nosquare/registry"
	"github.com/layer87-labs/nosquare/schema"
	"github.com/layer87-labs/nosquare/skill"
	"github.com/layer87-labs/nosquare/storage"
	"github.com/layer87-labs/nosquare/survey"
)

const (
	maxOperations = 200
	addedElements = "model/elements/added.yaml"
	buildingFile  = "model/building.yaml"
	systemsDir    = "model/systems/"
)

var systemName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// kinds of objects that can be edited: the list that holds them, and the part of the schema that describes them.
var kinds = map[string]struct{ list, dir, part string }{
	"room":     {"rooms", "model/storeys/", "room"},
	"wall":     {"walls", "model/storeys/", "wall"},
	"opening":  {"openings", "model/storeys/", "opening"},
	"point":    {"points", "model/", "point"},
	"element":  {"elements", "model/elements/", "element"},
	"node":     {"nodes", "model/systems/", "node"},
	"segment":  {"segments", "model/systems/", "segment"},
	"control":  {"controls", "model/systems/", "control"},
	"build_up": {"build_ups", buildingFile, "build_up"},
	"storey":   {"storeys", buildingFile, ""},
	"axis":     {"grid", buildingFile, ""},
}

// Kinds are the names of all of them, and the building itself.
func Kinds() []string { return append(slices.Sorted(maps.Keys(kinds)), "system", "building", "plot") }

// EditArgs are the steps of one change.
type EditArgs struct {
	Operations   []Operation      `json:"operations" jsonschema:"steps in order; all of them or none take effect"`
	Observations []map[string]any `json:"observations,omitempty" jsonschema:"measurements that belong to the change, e.g. the size and position of a new object, as in add_observations"`
}

// Operation is one step.
type Operation struct {
	Op string `json:"op" jsonschema:"add, set, remove, place, arrange, set_properties, save_template, add_fixture, rough_plot, bank, course, roof, roof_layers or floor_layers"`
	// Kind is one of Kinds.
	Kind      string         `json:"kind,omitempty" jsonschema:"building, storey, room, wall, opening, point, element, node, segment, control, system, build_up, axis or plot"`
	ID        string         `json:"id,omitempty" jsonschema:"object to change, or the name of a template"`
	In        string         `json:"in,omitempty" jsonschema:"add: id of the storey (room, wall, opening, point) or of the system (node, segment, control, point on the way of a line) it belongs to, or plot for a point outside"`
	Values    map[string]any `json:"values,omitempty" jsonschema:"add: the whole object as read_model part=schema describes it, with its id, and for a system id, type and name, e.g. sys-kitchen, elec:circuit, Kitchen, before the nodes and segments that go into it; set: a JSON merge patch, so objects are merged, lists and values replaced, and null removes; set with kind plot: name, and boundary with the ids of the points one after the other; set_properties: known or own properties such as glazing or my.paint, null for not known; save_template: the template as guide chapter objects describes it, its name as id"`
	Place     *Place         `json:"place,omitempty" jsonschema:"place: a free object such as a shelf, a table or a bench, made from a template; with id: change the object that is there"`
	Source    string         `json:"source,omitempty" jsonschema:"set_properties: survey (seen or measured), plan, statement (somebody said so; default) or assumption"`
	Arrange   *Arrangement   `json:"arrange,omitempty" jsonschema:"arrange: stores what try_arrangement has shown, with the same room, pieces and without"`
	Fixture   *Fixture       `json:"fixture,omitempty" jsonschema:"add_fixture: a thing that stands against a wall, such as a chimney, a shelf or a kitchen unit"`
	RoughPlot *RoughPlot     `json:"rough_plot,omitempty" jsonschema:"rough_plot: a guessed boundary for a plot of which only area, width and distance to the street are known; remarks in the answer say how it was computed"`
	Bank      *Bank          `json:"bank,omitempty" jsonschema:"bank: a slope of the ground of which the pitch is known and one edge, with the level distance, the height or the points of the other edge; the rest is computed and named under remarks"`
	Course    *Course        `json:"course,omitempty" jsonschema:"course: a planned driveway, path or terrace from its middle line, width and radius; the program works out the outline. id: that of the new surface, or of a planned one that gets a new outline; values: name, props, build_up. The answer has the radii, the widths and what lies at both ends under courses"`
	// Roof and RoofLayers stand alone, because each computes the whole building twice.
	Roof       *RoofEdit   `json:"roof,omitempty" jsonschema:"roof: a gable, hipped, shed or flat roof over a house with four sides, made or changed as a whole from the measures that people know. read_model part=roof lists what it needs; the only operation, without observations"`
	RoofLayers *LayersEdit `json:"roof_layers,omitempty" jsonschema:"roof_layers: the layers of a roof, as the only operation and without observations; read_model part=roof_layers shows what is there, guide chapter roof explains the questions"`
	// FloorLayers stands alone as well.
	FloorLayers *FloorLayersArgs `json:"floor_layers,omitempty" jsonschema:"floor_layers: the layers of a floor or ceiling as it is, as the only operation and without observations; read_model part=floor_layers shows what is there, guide chapter floors explains the questions"`
}

// Fixture is placed by the core, with its measurements. Lengths are mm.
type Fixture struct {
	Room     string    `json:"room"`
	Type     string    `json:"type" jsonschema:"e.g. core:chimney, core:kitchen_unit; core:roof_window lies in the slope above the wall it is measured from; any namespace:name works and is drawn as a box"`
	Name     string    `json:"name"`
	Wall     [2]string `json:"wall" jsonschema:"the two corner numbers of the wall, as in marks of the room"`
	Corner   string    `json:"corner" jsonschema:"corner number the distance is measured from, one of the two"`
	Edge     string    `json:"edge" jsonschema:"near or far: which edge of the thing the distance goes to"`
	Distance float64   `json:"distance"`
	Width    float64   `json:"width"`
	Depth    float64   `json:"depth,omitempty" jsonschema:"into the room; needed, but not for a core:roof_window"`
	Height   float64   `json:"height,omitempty" jsonschema:"default: up to the ceiling; of a core:roof_window up the slope, needed"`
	Sill     float64   `json:"sill,omitempty" jsonschema:"height of its lower edge above the floor"`
	Assumed  bool      `json:"assumed,omitempty" jsonschema:"estimated, not measured"`
}

// step is an Operation with its values in their exact form.
type step struct {
	Op, Kind, ID, In string
	Values           json.RawMessage
	Place            *Place
	Source           string
	Fixture          *Fixture
	Arrange          *Arrangement
	Roof             *RoofEdit
	RoofLayers       *LayersEdit      `json:"roof_layers"`
	FloorLayers      *FloorLayersArgs `json:"floor_layers"`
	RoughPlot        *RoughPlot       `json:"rough_plot"`
	Bank             *Bank
	Course           *Course
}

// Place puts a free object into a room. Lengths are texts as people give them: 2400, 240cm, 2.4m, with ~ in front when
// they are estimated.
type Place struct {
	Template string            `json:"template,omitempty" jsonschema:"name from read_model part=objects; only for a new object"`
	Room     string            `json:"room,omitempty"`
	Wall     *[2]string        `json:"wall,omitempty" jsonschema:"the two corner numbers of the wall behind it, as in marks of the room"`
	Corner   string            `json:"corner,omitempty" jsonschema:"corner number the distance is measured from; default: the first"`
	Distance string            `json:"distance,omitempty" jsonschema:"from the corner to the near side, 0: in the corner. Lengths: 2400 (mm), 240cm or 2.4m; ~2400 when estimated, without ~ it is not marked as an estimate"`
	Middle   string            `json:"middle,omitempty" jsonschema:"instead of distance: from the corner to the middle of its back"`
	Out      string            `json:"out,omitempty" jsonschema:"gap between the wall and its back"`
	Above    string            `json:"above,omitempty" jsonschema:"height of its bottom above the floor"`
	Turn     *float64          `json:"turn,omitempty" jsonschema:"degrees counter-clockwise from above; 0: its back is at the wall"`
	Mirror   *bool             `json:"mirror,omitempty" jsonschema:"left and right exchanged; default: as the corner needs it"`
	Fixed    *bool             `json:"fixed,omitempty" jsonschema:"true: part of the house, such as a railing or a wall made from a box; false: can be carried away; default: as its type says"`
	Sizes    map[string]string `json:"sizes,omitempty" jsonschema:"parameters of the template, e.g. width: 2400, depth: ~45cm, shelves: 5"`
	Colors   map[string]string `json:"colors,omitempty" jsonschema:"e.g. seat: wood"`
	Name     string            `json:"name,omitempty"`
	Note     string            `json:"note,omitempty"`
	Planned  *bool             `json:"planned,omitempty" jsonschema:"true: the person does not have it yet, false: they have it; default for an object that is there: as it was"`
}

// editor changes the files of the model. What it leaves behind is read by the core like every other building.
type editor struct {
	files map[string][]byte
	roots map[string]*canon.Node // parsed files, by path
	dirty map[string]bool
}

func (j *job) edit(ctx context.Context, now *state) (*Result, error) {
	var args struct {
		Operations   []step
		Observations json.RawMessage
	}
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	if len(args.Operations) == 0 && len(args.Observations) == 0 || len(args.Operations) > maxOperations {
		return nil, fault.New(fault.Usage, "operations", "give 1 to %d operations", maxOperations)
	}
	if i := slices.IndexFunc(args.Operations, func(s step) bool { return s.Op == "roof_layers" || s.Op == "roof" }); i >= 0 {
		if len(args.Operations) > 1 || len(args.Observations) > 0 {
			return nil, fault.New(fault.Usage, "operations", "%s stands alone: no other operation and no observations in the same call", args.Operations[i].Op)
		}
		if args.Operations[0].Op == "roof" {
			return j.editRoof(ctx, now, args.Operations[0].Roof)
		}
		return j.editLayers(ctx, now, args.Operations[0].RoofLayers)
	}
	if slices.ContainsFunc(args.Operations, func(s step) bool { return s.Op == "floor_layers" }) {
		if len(args.Operations) > 1 || len(args.Observations) > 0 {
			return nil, fault.New(fault.Usage, "operations", "floor_layers stands alone: no other operation and no observations in the same call")
		}
		return j.editFloorLayers(ctx, now, args.Operations[0].FloorLayers)
	}
	e := newEditor(now.files)
	var removed []string
	c := Change{}
	for i, s := range args.Operations {
		var err error
		switch s.Op {
		case "add_fixture":
			err = j.addFixture(ctx, e, s.Fixture)
		case "place":
			err = j.place(ctx, e, s.ID, s.Place)
		case "arrange":
			var notes []string
			notes, err = j.storeArrangement(ctx, e, s.Arrange)
			c.Remarks = append(c.Remarks, notes...)
		case "rough_plot":
			var how []string
			how, err = j.roughPlot(ctx, e, s.RoughPlot)
			c.Remarks = append(c.Remarks, how...)
		case "bank":
			var how []string
			how, err = j.addBank(ctx, e, s.Bank)
			c.Remarks = append(c.Remarks, how...)
		case "course":
			var laid *CourseLaid
			laid, err = j.addCourse(ctx, e, s)
			c.Courses = append(c.Courses, laid)
		case "set_properties":
			err = j.setProperties(ctx, e, s)
		case "save_template":
			err = e.saveTemplate(s.ID, s.Values)
		default:
			if s.Op == "set" && s.Kind == "plot" {
				s.Values, err = e.byName(now, s.Values)
			}
			if err == nil {
				err = e.step(s)
			}
			if err == nil && s.Op == "set" && s.Kind == "plot" {
				c.Remarks = append(c.Remarks, e.around(boundaryOf(now.b))...)
			}
		}
		if err != nil {
			return nil, at(err, fmt.Sprintf("operation %d", i+1))
		}
		if s.Op == "remove" {
			removed = append(removed, s.ID)
		}
	}
	corners, err := e.cornersOf(now, removed, args.Observations)
	if err != nil {
		return nil, err
	}
	for _, laid := range c.Courses {
		corners = append(corners, laid.Leftover...)
	}
	unused, err := e.withoutLeftovers(corners)
	if err != nil {
		return nil, err
	}
	if removed = append(removed, unused...); len(removed) > 0 {
		n, err := e.forget(now.b, removed)
		if err != nil {
			return nil, err
		}
		if n > 0 {
			c.Remarks = append(c.Remarks, fmt.Sprintf("%d observations of the removed objects are removed too", n))
		}
	}
	files := e.write()
	if len(args.Observations) > 0 {
		if err := foreign(args.Observations); err != nil {
			return nil, err
		}
		b, err := building.Load(ctx, storage.NewMemory(files), j.limits())
		if err != nil {
			return nil, err
		}
		// the preview shows every value, and nothing is stored without a confirmation: no second question for them
		var doubtful []string
		if files, c.Added, doubtful, err = j.observe(ctx, &state{files: files, b: b, result: now.result}, "", args.Observations); err != nil {
			return nil, err
		}
		c.Doubtful = doubtful
	}
	c.NeedsConfirm = !j.Input.Tool.Confirmed
	if slices.ContainsFunc(args.Operations, func(s step) bool { return s.Op == "rough_plot" || s.Op == "set" && s.Kind == "plot" }) {
		return j.changedPlot(ctx, now, files, c)
	}
	return j.changed(ctx, now, files, c)
}

func at(err error, place string) error {
	var list fault.List
	for _, p := range fault.All(err) {
		list = append(list, &fault.Error{Code: p.Code, Message: p.Message, Place: strings.TrimSuffix(place+": "+p.Place, ": ")})
	}
	return list
}

func newEditor(files map[string][]byte) *editor {
	return &editor{files: files, roots: map[string]*canon.Node{}, dirty: map[string]bool{}}
}

func (e *editor) root(path string) (*canon.Node, error) {
	if root := e.roots[path]; root != nil {
		return root, nil
	}
	root, err := canon.ParseYAML(e.files[path], path)
	if err == nil {
		e.roots[path] = root
	}
	return root, err
}

// paths are the model files below a directory, or the one file of that name.
func (e *editor) paths(dir string) []string {
	var result []string
	for path := range e.files {
		if path == dir || strings.HasPrefix(path, "model/") && strings.HasPrefix(path, dir) && strings.HasSuffix(path, ".yaml") {
			result = append(result, path)
		}
	}
	for path := range e.roots {
		if e.files[path] == nil && strings.HasPrefix(path, dir) {
			result = append(result, path)
		}
	}
	slices.Sort(result)
	return result
}

func text(n *canon.Node, key string) string {
	if v := n.Get(key); v != nil && v.Kind == canon.String {
		return v.Text
	}
	return ""
}

// find returns the list that holds an object, and its place there.
func (e *editor) find(kind, id string) (path string, list *canon.Node, index int, err error) {
	k := kinds[kind]
	paths := e.paths(k.dir)
	if kind == "element" { // those outside are in the file of the plot
		paths = append(paths, e.paths(plot.File)...)
	}
	for _, path := range paths {
		root, err := e.root(path)
		if err != nil {
			return "", nil, 0, err
		}
		list := root.Get(k.list)
		if list == nil || list.Kind != canon.List {
			continue
		}
		if i := slices.IndexFunc(list.Items, func(n *canon.Node) bool { return text(n, "id") == id }); i >= 0 {
			return path, list, i, nil
		}
	}
	return "", nil, 0, noSuch(kind, kind, id, e.ids(paths, k.list))
}

// noSuch refuses an id and names those there are.
func noSuch(place, kind, id string, there []string) error {
	if len(there) == 0 {
		return fault.New(fault.Ref, place, "there is no %s %q", kind, id)
	}
	return fault.New(fault.Ref, place, "there is no %s %q; there are: %s", kind, id, building.Nearest(id, there))
}

// ids are those of all objects in a list of some files, or of what the files themselves describe, such as a storey.
func (e *editor) ids(paths []string, list string) (ids []string) {
	for _, path := range paths {
		root, err := e.root(path)
		if err != nil {
			continue // whoever looked for something there has said so
		}
		switch x := root.Get(list); {
		case x == nil:
		case x.Kind == canon.List:
			for _, n := range x.Items {
				ids = append(ids, text(n, "id"))
			}
		default:
			ids = append(ids, text(x, "id"))
		}
	}
	return ids
}

func (e *editor) step(s step) error {
	if !slices.Contains(Kinds(), s.Kind) {
		return fault.New(fault.Usage, "", "kind has to be one of %s", strings.Join(Kinds(), ", "))
	}
	var values *canon.Node
	if s.Op != "remove" {
		var err error
		if values, err = canon.ParseJSON(s.Values, "values"); err != nil || values.Kind != canon.Map {
			return fault.New(fault.Usage, "", "values have to be an object")
		}
	}
	switch s.Op {
	case "add":
		return e.add(s.Kind, s.In, values)
	case "set":
		if s.Kind == "plot" {
			return e.setPlot(s.ID, values)
		}
		return e.set(s.Kind, s.ID, values)
	case "remove":
		if s.Kind == "building" || s.Kind == "storey" || s.Kind == "plot" {
			return fault.New(fault.Usage, "", "a %s cannot be removed here", s.Kind)
		}
		if s.Kind == "system" {
			return e.removeSystem(s.ID)
		}
		path, list, i, err := e.find(s.Kind, s.ID)
		if err != nil {
			return err
		}
		list.Items = slices.Delete(list.Items, i, i+1)
		e.dirty[path] = true
		return nil
	}
	return fault.New(fault.Usage, "", "op has to be add, set, remove, place, arrange, set_properties, save_template, add_fixture, rough_plot, bank, course, roof, roof_layers or floor_layers")
}

func (e *editor) set(kind, id string, values *canon.Node) error {
	var target *canon.Node
	path := buildingFile
	if kind == "system" {
		file, root, err := e.fileOf(systemsDir, "system", id)
		if err != nil {
			return err
		}
		path, target = file, root.Get("system")
	} else if kind == "building" {
		root, err := e.root(path)
		if err != nil {
			return err
		}
		target = root.Get("building")
	} else {
		var list *canon.Node
		var i int
		var err error
		if path, list, i, err = e.find(kind, id); err != nil {
			return err
		}
		target = list.Items[i]
	}
	if given := values.Get("id"); given != nil && given.Text != text(target, "id") {
		return fault.New(fault.Usage, "", "an id cannot be changed; add a new object and remove the old one")
	}
	if kind == "storey" { // its outline is in the file of the storey
		for _, key := range []string{"outline", "outline_parts"} {
			ring := values.Get(key)
			if ring == nil {
				continue
			}
			values.Delete(key)
			own, described, err := e.storeyFile(id)
			if err != nil {
				return err
			}
			patch := &canon.Node{Kind: canon.Map}
			patch.Set(key, ring)
			merge(described.Get("storey"), patch)
			e.dirty[own] = true
		}
	}
	merge(target, values)
	e.dirty[path] = true
	return nil
}

// merge applies a JSON merge patch (RFC 7396).
func merge(target, patch *canon.Node) {
	for i, key := range patch.Keys {
		value, old := patch.Items[i], target.Get(key)
		switch {
		case value.Kind == canon.Null:
			target.Delete(key)
		case value.Kind == canon.Map && old != nil && old.Kind == canon.Map:
			merge(old, value)
		default:
			target.Set(key, value)
		}
	}
}

func (e *editor) storeyFile(id string) (string, *canon.Node, error) {
	return e.fileOf("model/storeys/", "storey", id)
}

func (e *editor) fileOf(dir, key, id string) (string, *canon.Node, error) {
	for _, path := range e.paths(dir) {
		root, err := e.root(path)
		if err != nil {
			return "", nil, err
		}
		if text(root.Get(key), "id") == id {
			return path, root, nil
		}
	}
	return "", nil, noSuch("in", key, id, e.ids(e.paths(dir), key))
}

func (e *editor) add(kind, in string, values *canon.Node) (err error) {
	path, root := buildingFile, (*canon.Node)(nil)
	switch kind {
	case "plot":
		return fault.New(fault.Usage, "", "a building has one plot: set its name and boundary with op set")
	case "building", "storey":
		return fault.New(fault.Usage, "", "a %s cannot be added here; upload the files instead", kind)
	case "system":
		return e.addSystem(values)
	case "point":
		if path, root, err = e.plotFile(in); root != nil || err != nil {
			break
		}
		if path, root, err = e.fileOf(systemsDir, "system", in); err == nil {
			break
		}
		if path, root, err = e.storeyFile(in); err != nil {
			err = fault.New(fault.Ref, "in", "%q is no place for a point. A point outside has in: plot, a corner of a room or an end of a beam its storey (%s), one on the way of a line inside its system (%s)",
				in, building.Nearest(in, e.ids(e.paths("model/storeys/"), "storey")), building.Nearest(in, e.ids(e.paths(systemsDir), "system")))
		}
	case "room", "wall", "opening":
		path, root, err = e.storeyFile(in)
	case "node", "segment", "control":
		path, root, err = e.fileOf(systemsDir, "system", in)
	case "element":
		if strings.HasPrefix(text(values, "type"), "site:") {
			in = "plot"
		}
		if path, root, err = e.plotFile(in); root != nil || err != nil {
			break
		}
		storeys := e.ids(e.paths("model/storeys/"), "storey")
		if id := text(values, "id"); values.Get("at") != nil {
			return fault.New(fault.Ref, "in", "%s has at, so it stands outside: that needs in: plot", id)
		} else if in != "" && !slices.Contains(storeys, in) { // a storey says nothing, and never did any harm
			return fault.New(fault.Ref, "in", "%q is no place for an element. What stands outside has in: plot; everything else leaves in out, its placement says where it is", in)
		}
		if path = addedElements; e.files[path] == nil && e.roots[path] == nil {
			root = &canon.Node{Kind: canon.Map}
			e.roots[path] = root
			break
		}
		fallthrough
	default:
		root, err = e.root(path)
	}
	if err != nil {
		return err
	}
	list := root.Get(kinds[kind].list)
	if list == nil || list.Kind != canon.List {
		list = &canon.Node{Kind: canon.List}
		root.Set(kinds[kind].list, list)
	}
	list.Items = append(list.Items, values)
	e.dirty[path] = true
	return nil
}

// plotFile is the file of the plot when in names it; the first thing outside begins it.
func (e *editor) plotFile(in string) (string, *canon.Node, error) {
	if len(e.paths(plot.File)) == 0 {
		if in != "plot" {
			return "", nil, nil
		}
		about, root := &canon.Node{Kind: canon.Map}, &canon.Node{Kind: canon.Map}
		about.Set("id", canon.NewString("plot-1"))
		root.Set("plot", about)
		e.roots[plot.File] = root
		return plot.File, root, nil
	}
	root, err := e.root(plot.File)
	if err != nil {
		return "", nil, err
	}
	if in != "plot" && in != text(root.Get("plot"), "id") || in == "" {
		return "", nil, nil
	}
	return plot.File, root, nil
}

// addSystem begins the file of a circuit or a network of pipes.
func (e *editor) addSystem(values *canon.Node) error {
	id := text(values, "id")
	name, ok := strings.CutPrefix(id, "sys-")
	if !ok || len(name) > 60 || !systemName.MatchString(name) {
		return fault.New(fault.Usage, id, "the id of a system is sys- and at most 60 lower-case letters, digits and dashes, e.g. sys-kitchen")
	}
	if _, _, err := e.fileOf(systemsDir, "system", id); err == nil {
		return fault.New(fault.Exists, id, "is there already")
	}
	path := systemsDir + name + ".yaml"
	if e.files[path] != nil || e.roots[path] != nil {
		return fault.New(fault.Exists, path, "is there already")
	}
	root := &canon.Node{Kind: canon.Map}
	root.Set("system", values)
	root.Set("nodes", &canon.Node{Kind: canon.List})
	root.Set("segments", &canon.Node{Kind: canon.List})
	e.roots[path], e.dirty[path] = root, true
	return nil
}

// removeSystem takes a system away that has nothing in it.
func (e *editor) removeSystem(id string) error {
	path, root, err := e.fileOf(systemsDir, "system", id)
	if err != nil {
		return err
	}
	for _, list := range []string{"nodes", "segments", "controls", "points"} {
		if n := root.Get(list); n != nil && len(n.Items) > 0 {
			return fault.New(fault.Usage, id, "remove what is in the system first")
		}
	}
	e.files = maps.Clone(e.files)
	delete(e.files, path)
	delete(e.roots, path)
	delete(e.dirty, path)
	return nil
}

// write returns all files with the changes so far.
func (e *editor) write() map[string][]byte {
	files := maps.Clone(e.files)
	for path := range e.dirty {
		files[path] = e.roots[path].YAML()
	}
	return files
}

// forget takes out the observations that speak of removed objects; the core refuses rows about something that is not
// there. The version before keeps them. Links to other programs go too, unless there is something of this id again.
func (e *editor) forget(b *building.Building, removed []string) (count int, err error) {
	there, err := e.there()
	if err != nil {
		return 0, err
	}
	for _, path := range e.paths("model/bindings/") {
		root, err := e.root(path)
		if err != nil {
			return 0, err
		}
		if l := root.Get("bindings"); l != nil {
			before := len(l.Items)
			l.Items = slices.DeleteFunc(l.Items, func(x *canon.Node) bool {
				target := text(x, "target")
				return slices.Contains(removed, target) && !there[target]
			})
			e.dirty[path] = e.dirty[path] || len(l.Items) < before
		}
	}
	return e.drop(b, func(o *observation.Observation) bool {
		return slices.ContainsFunc(o.Mentioned(), func(id string) bool { return slices.Contains(removed, id) })
	})
}

// there are the ids of all that is in the model as it is now.
func (e *editor) there() (map[string]bool, error) {
	ids := map[string]bool{}
	var walk func(*canon.Node)
	walk = func(n *canon.Node) {
		ids[text(n, "id")] = true
		for _, x := range n.Items {
			walk(x)
		}
	}
	for _, path := range e.paths("model/") {
		root, err := e.root(path)
		if err != nil {
			return nil, err
		}
		walk(root)
	}
	return ids, nil
}

// drop takes out observations.
func (e *editor) drop(b *building.Building, unwanted func(*observation.Observation) bool) (count int, err error) {
	files := maps.Clone(e.files)
	for _, s := range b.Sessions {
		gone := map[string]bool{}
		for _, o := range s.Rows {
			if unwanted(o) {
				gone[o.ID] = true
			}
		}
		if len(gone) == 0 {
			continue
		}
		var kept [][]byte
		for line := range bytes.Lines(files[s.Path]) {
			if len(bytes.TrimSpace(line)) > 0 {
				row, err := canon.ParseJSON(line, s.Path)
				if err != nil {
					return 0, err
				}
				if gone[text(row, "id")] {
					count++
					continue
				}
			}
			kept = append(kept, line)
		}
		files[s.Path] = bytes.Join(kept, nil)
	}
	e.files = files
	return count, nil
}

// placing lets the core change the files. It needs the building as it is after the steps before.
func (j *job) placing(ctx context.Context, e *editor, change func(*survey.Catalogue, building.Store) error) error {
	store := storage.NewMemory(e.write())
	files, err := j.readBack(ctx, store)
	if err != nil {
		return err
	}
	b, derived, err := j.derive(ctx, files)
	if err != nil {
		return err
	}
	catalogue, err := survey.NewCatalogue(ctx, b, survey.FactsFrom(b, derived))
	if err != nil {
		return err
	}
	catalogue.Derived = derived
	if err := change(catalogue, store); err != nil {
		return err
	}
	if files, err = j.readBack(ctx, store); err != nil {
		return err
	}
	*e = *newEditor(files)
	return nil
}

func (j *job) addFixture(ctx context.Context, e *editor, f *Fixture) error {
	if f == nil {
		return fault.New(fault.Usage, "", "fixture is missing")
	}
	return j.placing(ctx, e, func(catalogue *survey.Catalogue, store building.Store) error {
		_, err := catalogue.AddFixture(ctx, store, survey.NewFixture{Room: f.Room, Type: f.Type, Name: f.Name, Wall: f.Wall, Corner: f.Corner,
			Edge: f.Edge, Distance: f.Distance, Width: f.Width, Depth: f.Depth, Height: f.Height, Sill: f.Sill, Assumed: f.Assumed,
			Date: j.Input.Tool.Time[:10]})
		return err
	})
}

func (j *job) place(ctx context.Context, e *editor, id string, p *Place) error {
	if p == nil {
		return fault.New(fault.Usage, "", "place is missing")
	}
	c := furniture.Change{Name: p.Name, Note: p.Note, Turn: p.Turn, Mirror: p.Mirror, Fixed: p.Fixed, Colors: p.Colors, Params: map[string]furniture.Measure{},
		Middle: p.Middle != "", Origin: furniture.Origin{Source: "survey", By: j.Input.Tool.By, Date: j.Input.Tool.Time[:10]}, Planned: p.Planned}
	for _, length := range []struct {
		text   string
		target **furniture.Measure
	}{{p.Distance, &c.Along}, {p.Middle, &c.Along}, {p.Out, &c.Out}, {p.Above, &c.Above}} {
		if length.text != "" {
			m, err := furniture.ParseMeasure(length.text)
			if err != nil {
				return err
			}
			*length.target = &m
		}
	}
	for name, text := range p.Sizes {
		m, err := furniture.ParseMeasure(text)
		if err != nil {
			return err
		}
		c.Params[name] = m
	}
	return j.placing(ctx, e, func(catalogue *survey.Catalogue, store building.Store) error {
		if p.Wall != nil {
			rooms := catalogue.Rooms()
			i := slices.IndexFunc(rooms, func(r *survey.Room) bool { return r.ID == p.Room })
			if i < 0 {
				return noSuch("room", "room", p.Room, catalogue.Building.IDs("room"))
			}
			c.Room = p.Room
			var err error
			if c.Edge, c.Anchor, err = rooms[i].Wall(catalogue.Building.Room(p.Room).Boundary, *p.Wall, p.Corner); err != nil {
				return err
			}
		}
		if wished(catalogue.Building, id, p.Planned) {
			c.Told, c.Origin.Source = true, "statement"
		}
		if id != "" {
			return furniture.Set(ctx, store, catalogue.Building, id, c)
		}
		_, err := furniture.Add(ctx, store, catalogue.Building, p.Template, c)
		return err
	})
}

// wished says whether a piece is only planned after a change, so that nobody can have measured it. Without planned it stays
// what it was, also when it was taken out and comes back.
func wished(b *building.Building, id string, planned *bool) bool {
	if planned != nil {
		return *planned
	}
	e := b.Element(id)
	if e != nil && e.State == building.Removed {
		was, _ := e.Props[building.WasPlanned].(bool)
		return was
	}
	return e != nil && e.State == building.Planned
}

var sources = []string{"survey", "plan", "statement", "assumption"}

// setProperties records what somebody knows about an object, with its source, like the command prop set.
func (j *job) setProperties(ctx context.Context, e *editor, s step) error {
	values, err := canon.ParseJSON(s.Values, "values")
	if err != nil || values.Kind != canon.Map || len(values.Keys) == 0 {
		return fault.New(fault.Usage, "", "properties are missing")
	}
	source := cmp.Or(s.Source, "statement")
	if !slices.Contains(sources, source) {
		return fault.New(fault.Usage, "source", "the source is survey, plan, statement or assumption")
	}
	files := e.write()
	b, err := building.Load(ctx, storage.NewMemory(files), j.limits())
	if err != nil {
		return err
	}
	var settings []property.Setting
	for i, name := range values.Keys {
		key, err := property.Key(b.Registry, name)
		if err != nil {
			return err
		}
		var text string
		switch v := values.Items[i]; v.Kind {
		case canon.Null:
		case canon.String:
			text = v.Text
		case canon.Map, canon.List:
			return fault.New(fault.Usage, name, "a value is a text, a number, yes or no, or null")
		default:
			data, err := v.MarshalJSON()
			if err != nil {
				return err
			}
			text = string(data)
		}
		value, err := property.Read(b.Registry, key, text)
		if err != nil {
			return err
		}
		settings = append(settings, property.Setting{Target: s.ID, Key: key, Value: value})
	}
	t := j.Input.Tool
	rows, err := property.Rows(b, settings, property.Origin{Source: source, By: t.By, Date: t.Time[:10]})
	if err != nil || len(rows) == 0 {
		return err
	}
	store := storage.NewMemory(files)
	if _, err := b.Add(ctx, store, t.Time[:10]+"-properties", rows, building.AddOptions{By: t.By, Time: t.Time}); err != nil {
		return err
	}
	if files, err = j.readBack(ctx, store); err != nil {
		return err
	}
	*e = *newEditor(files)
	return nil
}

var templateName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,59}$`)

func (e *editor) saveTemplate(name string, values json.RawMessage) error {
	if !templateName.MatchString(name) || len(values) == 0 {
		return fault.New(fault.Usage, "id", "a template with a name of small letters, digits and - is needed")
	}
	path := object.Dir + name + ".yaml"
	node, err := canon.ParseJSON(values, "values")
	if err != nil {
		return err
	}
	if _, _, err := object.Parse(node.YAML(), path); err != nil {
		return err
	}
	e.roots[path], e.dirty[path] = node, true
	return nil
}

// Differences --------------------------------------------------------------------------------------------------------------

// Difference lists what differs between two states of a model.
type Difference struct {
	Added        []AddedObject   `json:"added"`
	Changed      []ChangedObject `json:"changed"`
	Removed      []Named         `json:"removed"`
	Observations struct {
		Added   int `json:"added"`
		Removed int `json:"removed"`
	} `json:"observations"`
	Also      []string `json:"also_changes,omitempty"` // what differs besides, without its details
	MovedLess int      `json:"points_moved_less_than_1_mm,omitempty"`
	More      int      `json:"more,omitempty"` // objects that are not listed

	tally map[string]Tally // all of them, and the observations
}

// Named is an object by its id.
type Named struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

// AddedObject is a new one. A new plot has its area, as a changed one has under Moved.
type AddedObject struct {
	Named
	Area *float64 `json:"area_m2,omitempty"`
}

// ChangedObject names the fields that differ. Fields is empty when only new measurements move the object.
type ChangedObject struct {
	Named
	Fields map[string]FieldChange `json:"fields"`
	Moved  *Moved                 `json:"moved,omitempty"`
}

// FieldChange is a value before and after; missing means that there was none.
type FieldChange struct {
	Before *canon.Node `json:"before,omitempty"`
	After  *canon.Node `json:"after,omitempty"`
}

const shownObjects = 100

type described struct {
	Named
	node *canon.Node
}

// objects of a building by id, from all of its model files.
func objects(b *building.Building) map[string]described {
	result := map[string]described{}
	for _, f := range b.Found {
		if node, err := canon.FromValue(f); err == nil {
			result[f.ID] = described{Named{"found line", f.ID, f.Guess}, node}
		}
	}
	if b.Heat != nil {
		if node, err := canon.FromValue(b.Heat); err == nil {
			result["heat"] = described{Named{"heat", "heat", ""}, node}
		}
	}
	for _, x := range b.Boards {
		box := *x
		box.Devices = nil
		if node, err := canon.FromValue(&box); err == nil {
			result["board "+x.Node] = described{Named{"board", x.Node, ""}, node}
		}
		for _, d := range x.Devices {
			if node, err := canon.FromValue(d); err == nil {
				result[d.ID] = described{Named{"device", d.ID, d.Label}, node}
			}
		}
	}
	for _, f := range b.Files {
		if info := f.Root.Get("building"); f.Path == buildingFile && info != nil {
			result[text(info, "id")] = described{Named{"building", text(info, "id"), text(info, "name")}, info}
		}
		if name, ok := strings.CutPrefix(f.Path, object.Dir); ok {
			name = strings.TrimSuffix(name, ".yaml")
			result["template "+name] = described{Named{"template", name, text(f.Root.Get("object"), "name")}, f.Root}
			continue
		}
		for kind, k := range kinds {
			list := f.Root.Get(k.list)
			if list == nil || !strings.HasPrefix(f.Path, k.dir) && (kind != "element" || f.Path != plot.File) {
				continue
			}
			for _, n := range list.Items {
				id := text(n, "id")
				result[id] = described{Named{kind, id, text(n, "name")}, n}
			}
		}
		if s := f.Root.Get("storey"); s != nil && text(s, "id") != "" { // the outline; the name is in the list of storeys
			result[text(s, "id")+" outline"] = described{Named{"storey", text(s, "id"), ""}, s}
		}
		if s := f.Root.Get("plot"); s != nil && f.Path == plot.File {
			result[text(s, "id")] = described{Named{"plot", text(s, "id"), text(s, "name")}, s}
		}
		if s := f.Root.Get("system"); s != nil {
			result[text(s, "id")] = described{Named{"system", text(s, "id"), text(s, "name")}, s}
		}
	}
	return result
}

// wordsOf is what people have said or decided beside the model, and what counts for the radio estimate. objects leaves it
// out, because its ids are none of the model.
func wordsOf(b *building.Building) map[string]described {
	result := map[string]described{}
	add := func(key string, n Named, value any) {
		if node, err := canon.FromValue(value); err == nil {
			result[key] = described{n, node}
		}
	}
	for _, e := range b.Entries {
		name := e.Text
		// Who wrote it and who clears it can be an address. As a field of a difference it would lose the name that says so.
		e.By = ""
		if strings.ContainsRune(e.Who, '@') {
			e.Who = "an e-mail address"
		}
		add("entry "+e.ID, Named{"entry", e.ID, name}, e)
	}
	for _, f := range b.Findings {
		add("answer "+f.ID, Named{"finding", f.ID, ""}, f)
	}
	for _, l := range b.RadioLosses {
		add("radio "+l.Barrier+" "+l.Range, Named{"radio loss", l.Barrier, l.Range}, l)
	}
	return result
}

// besides are the files whose content a difference does not list object by object.
var besides = []struct{ path, says string }{
	{nosquare.ConfigFile, "settings of the model"}, {"model/bindings/", "links to home automation"},
	{"model/fittings.yaml", "fittings that are only counted by room"}, {"types/", "types and properties of its own"},
}

// tellFiles names what differs beside the objects. Without anything else it names the files, so that a preview never says
// that nothing changes while something does.
func (d *Difference) tellFiles(before, after map[string][]byte) {
	var changed []string
	for path := range after {
		if !bytes.Equal(before[path], after[path]) {
			changed = append(changed, path)
		}
	}
	for path := range before {
		if _, still := after[path]; !still {
			changed = append(changed, path)
		}
	}
	changed = slices.DeleteFunc(changed, func(path string) bool { return !building.IsFile(path) && path != nosquare.ConfigFile })
	slices.Sort(changed)
	for _, x := range besides {
		if slices.ContainsFunc(changed, func(path string) bool { return strings.HasPrefix(path, x.path) }) {
			d.Also = append(d.Also, x.says)
		}
	}
	if len(d.tally) == 0 && len(d.Also) == 0 && len(changed) > 0 {
		const most = 10
		if len(changed) > most {
			changed = append(changed[:most], "…")
		}
		d.Also = changed
	}
	if len(d.Also) > 0 {
		d.tally["other"] = Tally{Changed: len(d.Also)}
	}
}

func difference(before, after *building.Building) Difference {
	d := Difference{Added: []AddedObject{}, Changed: []ChangedObject{}, Removed: []Named{}}
	was, is := objects(before), objects(after)
	maps.Copy(was, wordsOf(before))
	maps.Copy(is, wordsOf(after))
	d.tally = map[string]Tally{}
	counted := map[Named]bool{} // the outline of a storey is an entry of its own, but no other storey
	tell := func(n Named, one Tally) {
		if n.Name = ""; counted[n] {
			return
		}
		counted[n] = true
		sum := d.tally[n.Kind]
		d.tally[n.Kind] = Tally{sum.Added + one.Added, sum.Changed + one.Changed, sum.Removed + one.Removed}
	}
	room := func() bool {
		if len(d.Added)+len(d.Changed)+len(d.Removed) < shownObjects {
			return true
		}
		d.More++
		return false
	}
	for _, id := range slices.Sorted(maps.Keys(is)) {
		old, known := was[id]
		if !known {
			tell(is[id].Named, Tally{Added: 1})
			if room() {
				d.Added = append(d.Added, AddedObject{Named: is[id].Named})
			}
			continue
		}
		fields := map[string]FieldChange{}
		for _, key := range slices.Concat(old.node.Keys, is[id].node.Keys) {
			a, b := old.node.Get(key), is[id].node.Get(key)
			if !same(a, b) {
				fields[key] = FieldChange{a, b}
			}
		}
		if len(fields) > 0 {
			tell(is[id].Named, Tally{Changed: 1})
			if room() {
				d.Changed = append(d.Changed, ChangedObject{Named: is[id].Named, Fields: fields})
			}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(was)) {
		if _, still := is[id]; !still {
			tell(was[id].Named, Tally{Removed: 1})
			if room() {
				d.Removed = append(d.Removed, was[id].Named)
			}
		}
	}
	rows := map[string]bool{}
	for _, o := range before.Rows() {
		rows[o.ID] = true
	}
	for _, o := range after.Rows() {
		if rows[o.ID] {
			delete(rows, o.ID)
		} else {
			d.Observations.Added++
		}
	}
	d.Observations.Removed = len(rows)
	if d.Observations.Added+d.Observations.Removed > 0 {
		d.tally["observation"] = Tally{Added: d.Observations.Added, Removed: d.Observations.Removed}
	}
	return d
}

func same(a, b *canon.Node) bool {
	if a == nil || b == nil {
		return a == b
	}
	x, errX := a.MarshalJSON()
	y, errY := b.MarshalJSON()
	return errX == nil && errY == nil && bytes.Equal(x, y)
}

// Parts of the model --------------------------------------------------------------------------------------------------------

// ReadArgs name a part of the model.
type ReadArgs struct {
	Part   string `json:"part" jsonschema:"overview: storeys, rooms, systems, things, the plot with the places of its points (id=plot for the plot alone); storey: every object of one storey; object: one object with its geometry and observations, on the plot also area, slope, heights and why something is not known; observations: the rows, latest first, those that no longer count with superseded_by or outdated_by; shutters: all windows with their shutters, measures and what is missing; roof: what a simple roof needs, and the one that is there, with id the storey whose outline it covers when covers asks for it; roof_layers: what a roof is made of, with id one of several roofs, or roof/side for a side that is built differently; floor_layers: what a floor or ceiling is made of, with id <room>/floor or <room>/ceiling, without id a list; versions: the earlier states of the building with their ids, latest first; and for editing: objects: the templates of free objects, with id the source of one; properties: the known properties; schema: the format of a kind of object; types: registered types; guide: how a survey is done"`
	ID     string `json:"id,omitempty" jsonschema:"overview: plot, or nothing; storey and object: its id; observations: only those about this object; schema: a kind such as opening, or observation; types: a category such as element or opening; guide: a chapter"`
	Offset int    `json:"offset,omitempty" jsonschema:"continue at next_offset of the last answer"`
}

type item struct {
	Kind   string      `json:"kind"`
	Values *canon.Node `json:"values"`
}

type brief struct {
	ID     string   `json:"id"`
	Name   string   `json:"name,omitempty"`
	Type   string   `json:"type,omitempty"`
	Room   string   `json:"room,omitempty"`
	Storey string   `json:"storey,omitempty"`
	Area   *float64 `json:"area_m2,omitempty"`
}

func (j *job) read(ctx context.Context, now *state) (*Result, error) {
	var args ReadArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	switch args.Part {
	case "overview":
		return j.overview(ctx, now, args)
	case "storey":
		return j.storey(now, args)
	case "object":
		return j.object(ctx, now, args)
	case "shutters":
		return j.shutterPage(now, args.Offset)
	case "roof":
		return j.roofPart(now, args.ID)
	case "roof_layers":
		return j.layersPart(ctx, now, args.ID)
	case "floor_layers":
		return j.floorLayersPart(ctx, now, args.ID)
	case "objects":
		return j.templates(now, args.ID)
	case "observations":
		rows := rowsAbout(now.b, args.ID)
		slices.Reverse(rows)
		slices.SortStableFunc(rows, func(a, b *canon.Node) int { return cmp.Compare(text(b, "time"), text(a, "time")) })
		shown, next := page(rows, args.Offset, 200, pageBytes)
		return answered(struct {
			Total        int           `json:"total"`
			Observations []*canon.Node `json:"observations"`
			Next         int           `json:"next_offset,omitempty"`
		}{len(rows), shown, next})
	}
	return nil, noPart(args.Part)
}

func (j *job) overview(ctx context.Context, now *state, args ReadArgs) (*Result, error) {
	if args.ID != "" && (now.b.Plot == nil || args.ID != "plot" && args.ID != now.b.Plot.ID) {
		return nil, fault.New(fault.Ref, "id", "there is no object %q", args.ID)
	}
	g := now.result.Geometry
	name := func(n building.Named) string {
		if n.Name != nil {
			return *n.Name
		}
		return ""
	}
	var all []listed
	for _, r := range g.Rooms {
		all = append(all, listed{Kind: "room", brief: brief{ID: r.ID, Name: name(r.Named), Type: r.Type, Storey: r.Storey, Area: r.Area.Value}})
	}
	for _, s := range now.b.Storeys {
		for _, o := range s.Openings {
			all = append(all, listed{Kind: "opening", brief: brief{ID: o.ID, Name: name(o.Named), Type: o.Type, Storey: s.ID}})
		}
	}
	for _, e := range now.b.Elements {
		room := e.Room
		if room == "" && e.Placement != nil {
			room = e.Placement.Host.Room
		}
		all = append(all, listed{Kind: "element", brief: brief{ID: e.ID, Name: name(e.Named), Type: e.Type, Room: room}})
	}
	storeys, systems := []brief{}, []brief{}
	for _, s := range now.b.Storeys {
		storeys = append(storeys, brief{ID: s.ID, Name: name(s.Named)})
	}
	for _, s := range now.b.Systems {
		systems = append(systems, brief{ID: s.ID, Name: name(s.Named), Type: s.Type})
	}
	if args.ID != "" { // only the plot
		all = nil
	}
	if now.b.Plot != nil {
		area := map[string]*float64{}
		if g.Site != nil {
			today := g.Today(plane.NewKit(ctx))
			for _, a := range g.Site.Areas {
				area[a.ID] = today.Area(a)
			}
			if err := today.Err(); err != nil {
				return nil, err
			}
		}
		for _, e := range now.b.Plot.Elements {
			all = append(all, listed{Kind: "element", brief: brief{ID: e.ID, Name: name(e.Named), Type: e.Type, Area: area[e.ID]}})
		}
		places := spotsOf(now)
		for _, p := range now.b.Plot.Points { // where a line outside may run
			label := ""
			if p.Label != nil {
				label = *p.Label
			}
			all = append(all, listed{"plot_point", brief{ID: p.ID, Name: label, Type: p.Kind}, new(places.of(p.ID))})
		}
	}
	of := &systems
	if args.ID != "" {
		of = nil
	}
	shown, next := page(all, args.Offset, 400, pageBytes)
	return answered(struct {
		Building building.Info `json:"building"`
		Summary  Summary       `json:"summary"`
		Storeys  []brief       `json:"storeys"`
		Systems  *[]brief      `json:"systems,omitempty"` // not with the plot alone
		Plot     *PlotEdge     `json:"plot,omitempty"`
		Objects  []listed      `json:"objects"`
		Next     int           `json:"next_offset,omitempty"`
	}{now.b.Info, summaryOf(now.b, now.result), storeys, of, plotEdge(now), shown, next})
}

// templates lists what free objects can be made from, or shows the source of one.
func (j *job) templates(now *state, name string) (*Result, error) {
	if name != "" {
		if own := now.files[object.Dir+name+".yaml"]; own != nil {
			return answered(map[string]string{"source": string(own)})
		}
		source, err := object.Source(name)
		if err != nil {
			return nil, fault.New(fault.Ref, "id", "there is no object %q", name)
		}
		return answered(map[string]string{"source": string(source)})
	}
	type template struct {
		Name       string            `json:"name"`
		Title      string            `json:"title"`
		Own        bool              `json:"own,omitempty"`
		Parameters []object.Param    `json:"parameters"`
		Colors     map[string]string `json:"colors,omitempty"`
	}
	list := []template{}
	own := now.b.Templates()
	names := append(slices.Collect(maps.Keys(object.Library())), own...)
	slices.Sort(names)
	for _, name := range slices.Compact(names) {
		t := now.b.Template(name)
		list = append(list, template{name, t.Object.Name, slices.Contains(own, name), t.Params, t.Colors})
	}
	return answered(map[string]any{"templates": list})
}

type listed struct {
	Kind string `json:"kind"`
	brief
	*Spot // of a point outside
}

func (j *job) storey(now *state, args ReadArgs) (*Result, error) {
	e := newEditor(now.files)
	_, root, err := e.storeyFile(args.ID)
	if err != nil {
		return nil, err
	}
	var all []item
	for _, kind := range []string{"room", "wall", "opening", "point"} {
		if list := root.Get(kinds[kind].list); list != nil {
			for _, n := range list.Items {
				all = append(all, item{kind, n})
			}
		}
	}
	shown, next := page(all, args.Offset, 400, pageBytes)
	return answered(struct {
		Storey  *canon.Node `json:"storey"`
		Objects []item      `json:"objects"`
		Next    int         `json:"next_offset,omitempty"`
	}{root.Get("storey"), shown, next})
}

// rowsAbout are the rows as they were recorded. One that no longer counts names the row that came next: a correction,
// which can have been corrected again, or the same value from a later drawing.
func rowsAbout(b *building.Building, id string) []*canon.Node {
	rows := []*canon.Node{}
	replaced, outdated := map[string]string{}, map[string]string{}
	var all []*observation.Observation
	for _, s := range b.Sessions {
		all = append(all, s.Rows...)
	}
	for _, o := range all {
		if o.Supersedes != "" {
			replaced[o.Supersedes] = o.ID
		}
	}
	for _, c := range observation.SameValue(observation.NotSuperseded(all)) {
		if c.Decided {
			outdated[c.Older.ID] = c.Newer.ID
		}
	}
	for _, s := range b.Sessions {
		about := map[string]bool{}
		for _, o := range s.Rows {
			about[o.ID] = id == "" || slices.Contains(o.Mentioned(), id)
		}
		for line := range bytes.Lines(s.Raw) {
			if row, err := canon.ParseJSON(line, s.Path); err == nil && about[text(row, "id")] {
				for _, by := range [][2]string{{"superseded_by", replaced[text(row, "id")]}, {"outdated_by", outdated[text(row, "id")]}} {
					if by[1] != "" {
						row.Set(by[0], canon.NewString(by[1]))
					}
				}
				rows = append(rows, row)
			}
		}
	}
	return rows
}

func (j *job) object(ctx context.Context, now *state, args ReadArgs) (*Result, error) {
	o, ok := objects(now.b)[args.ID]
	if !ok {
		return nil, fault.New(fault.Ref, "id", "there is no object %q; some that there are: %s", args.ID,
			building.Nearest(args.ID, slices.DeleteFunc(slices.Collect(maps.Keys(objects(now.b))), func(id string) bool { return strings.Contains(id, " ") })))
	}
	rows, next := page(rowsAbout(now.b, args.ID), args.Offset, 100, pageBytes/2)
	answer := struct {
		Kind         string            `json:"kind"`
		Values       *canon.Node       `json:"values"`
		Marks        map[string]string `json:"marks,omitempty"`    // of a room: corner numbers as on the measuring sheet
		Geometry     any               `json:"geometry,omitempty"` // computed, in mm
		Plot         *PlotShape        `json:"plot,omitempty"`     // of what lies outside
		Observations []*canon.Node     `json:"observations"`
		Next         int               `json:"next_offset,omitempty"`
		Remark       string            `json:"remark,omitempty"`
	}{Kind: o.Kind, Values: o.node, Observations: rows, Next: next}
	if o.Kind == "room" {
		catalogue, err := survey.NewCatalogue(ctx, now.b, survey.FactsFrom(now.b, now.result))
		if err != nil {
			return nil, err
		}
		for _, r := range catalogue.Rooms() {
			if r.ID == args.ID {
				answer.Marks = r.Marks
			}
		}
	}
	var err error
	if answer.Plot, err = plotShape(ctx, now, j.Input.Tool.Language, args.ID); err != nil {
		return nil, err
	}
	if answer.Plot != nil {
		if data, err := canon.JSON(answer.Plot); err != nil {
			return nil, err
		} else if len(data) > pageBytes {
			answer.Plot.Points, answer.Remark = []EdgeSpot{}, "there are too many points to show here; read_model part=overview id=plot tells where they are"
		}
	}
	if shape := j.shape(now, args.ID); shape != nil {
		if data, err := canon.JSON(shape); err != nil {
			return nil, err
		} else if len(data) <= pageBytes {
			answer.Geometry = shape
		} else {
			answer.Remark = "the geometry is too large to show here"
		}
	}
	return answered(answer)
}

// shape is the computed form of an object.
func (j *job) shape(now *state, id string) any {
	g := now.result.Geometry
	for _, r := range g.Rooms {
		if r.ID == id {
			return r
		}
	}
	for _, w := range g.Walls {
		if w.ID == id {
			return w
		}
	}
	for _, o := range g.Openings {
		if o.ID == id {
			return o
		}
	}
	for _, e := range g.Elements {
		if e.ID == id {
			return e
		}
	}
	for _, p := range g.Points {
		if p.ID == id {
			return p
		}
	}
	for _, s := range g.Systems {
		for _, n := range s.Nodes {
			if n.ID == id {
				return n
			}
		}
	}
	return nil
}

// Reference -----------------------------------------------------------------------------------------------------------------

// Reference answers what does not depend on a building; false when the part does.
func Reference(args ReadArgs) (answer any, known bool, err error) {
	switch args.Part {
	case "schema":
		return format(args.ID)
	case "types":
		return types(args.ID)
	case "guide":
		return guide(args.ID)
	case "properties":
		known, err := registry.New()
		if err != nil {
			return nil, true, err
		}
		return map[string]any{"properties": known.Properties(), "remark": "any other key needs a prefix of its own, e.g. my.paint"}, true, nil
	default:
		if !slices.Contains(partsOfBuilding, args.Part) {
			return nil, true, noPart(args.Part)
		}
	}
	return nil, false, nil
}

// PartVersions is the part of a building that only the database knows, so read does not answer it.
const PartVersions = "versions"

// partsOfBuilding are the parts that read answers, and PartVersions.
var partsOfBuilding = []string{"overview", "storey", "object", "observations", "shutters", "roof", "roof_layers", "floor_layers", "objects", PartVersions}

func noPart(name string) error {
	return fault.New(fault.Usage, "part", "there is no part %q; the parts are %s", name, strings.Join(slices.Concat(partsOfBuilding, []string{"properties", "schema", "types", "guide"}), ", "))
}

// format returns the schema of one kind of object with everything it refers to.
func format(kind string) (any, bool, error) {
	var whole struct {
		Defs map[string]any `json:"$defs"`
	}
	if kind == "observation" {
		var s map[string]any
		err := json.Unmarshal(schema.Source(schema.Observation), &s)
		if fields, ok := s["properties"].(map[string]any); ok { // understood by observe, never stored
			fields["replaces"] = map[string]any{"const": replacesCurrent,
				"description": "instead of supersedes: the row takes the place of all rows that count today for the same thing"}
		}
		return s, true, err
	}
	k, ok := kinds[kind]
	if !ok || k.part == "" {
		return nil, true, fault.New(fault.Usage, "id", "there is a schema for observation, %s", strings.Join(withSchema(), ", "))
	}
	if err := json.Unmarshal(schema.Source(schema.Model), &whole); err != nil {
		return nil, true, err
	}
	used := map[string]any{}
	var collect func(any)
	collect = func(value any) {
		switch v := value.(type) {
		case map[string]any:
			if ref, ok := v["$ref"].(string); ok {
				if name := strings.TrimPrefix(ref, "#/$defs/"); used[name] == nil {
					used[name] = whole.Defs[name]
					collect(whole.Defs[name])
				}
			}
			for _, child := range v {
				collect(child)
			}
		case []any:
			for _, child := range v {
				collect(child)
			}
		}
	}
	collect(whole.Defs[k.part])
	return map[string]any{"schema": whole.Defs[k.part], "$defs": used}, true, nil
}

func withSchema() []string {
	return slices.DeleteFunc(Kinds(), func(k string) bool { return kinds[k].part == "" })
}

func types(category string) (any, bool, error) {
	known, err := registry.New()
	if err != nil {
		return nil, true, err
	}
	result := []registry.Type{}
	for _, t := range known.Types() {
		if category == "" || t.Category == category {
			result = append(result, t)
		}
	}
	return map[string]any{"types": result, "remark": "any other namespace:name is allowed too and is drawn as a plain box"}, true, nil
}

// commandTools say what an AI client uses instead of a command of the guide.
var commandTools = map[string]string{
	"nosquare init":              "create_building",
	"nosquare draft":             "enter_plan. Its preview lists rooms and openings with their sizes: show that to the person once instead of reading back every chain. With replace: true it is --replace. check_plan does the same without a building and stores nothing",
	"nosquare derive":            "not needed",
	"nosquare check":             "check",
	"nosquare status":            "building_status, next_measurements",
	"nosquare plan":              "sheet_link",
	"nosquare obs add":           "add_observations",
	"nosquare obs import":        "import_sheet",
	"nosquare confirm":           "not available here: write_entry puts the finding on the to-do list together with what the person says",
	"nosquare draw":              "drawing_link",
	"nosquare view":              "view_link",
	"nosquare quantities":        "quantities",
	"nosquare todo":              "todo_list to read, write_entry to write",
	"nosquare object":            "read_model part=objects lists the templates; edit_model places them (place) and saves templates of one's own (save_template)",
	"nosquare plot":              "edit_model: set with kind plot for name and boundary, rough_plot when only area, width and distance to the street are known, bank for a slope whose pitch is known, course for a planned driveway from its middle line and width, a point with in: plot, or an element of a type site: with outline, line, foot or grade, add_observations for distances, heights (level_transfer to s-ground) and depths. A height measured after a new surface was built does not supersede the one from before: that one says where the lines lie",
	"nosquare prop set":          "edit_model with set_properties",
	"writing files below model/": "edit_model",
}

func guide(chapter string) (any, bool, error) {
	data, err := fs.ReadFile(skill.Files, "nosquare/"+cmp.Or(chapter, "SKILL")+".md")
	if err != nil {
		return nil, true, fault.New(fault.Usage, "id", "the chapters are SKILL, topology, values, findings, heights, obstacles, objects, arranging, plot, drawings, shutters, roof, floors, estimates")
	}
	return map[string]any{"text": string(data), "tools": commandTools, "remark": "It is written for the command line; tools says what does the same here. " +
		"There is no directory and no derive: every change is computed at once and becomes a version by itself."}, true, nil
}
