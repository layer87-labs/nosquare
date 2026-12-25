package survey

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/observation"
)

// The layers of a floor or ceiling typed in by hand. They only describe what is there: no height changes with them.

const (
	ToolFloorLayersPage = "floor_layers_page"
	ToolFloorLayersForm = "floor_layers_write"
)

// FloorLayerKinds are the kinds of layers in the order in which they usually lie, from the top down.
var FloorLayerKinds = []string{"finish", "screed", "boards", "insulation", "membrane", "air", "structure", "joists", "infill", "plaster", "cladding", "suspended"}

// FloorLayersArgs are the layers of a floor or ceiling as they are.
type FloorLayersArgs struct {
	Room   string      `json:"room" jsonschema:"id of the room"`
	Part   string      `json:"part" jsonschema:"floor or ceiling of that room"`
	Layers []RoofLayer `json:"layers" jsonschema:"all layers that are there, beginning at the surface one sees in the room and going into the structure, also those that stay as they are: one that is missing is removed, and a value that is missing is withdrawn. Kinds: finish, screed, boards, insulation, membrane, air, structure (a slab), joists (beams, with between), infill, plaster, cladding, suspended (a ceiling that hangs below). What lies on the other side of the same floor belongs to the room there; the layer that carries is given only once, on one of the two sides"`
	Also   []string    `json:"also,omitempty" jsonschema:"other rooms of the same storey whose floor or ceiling is the same, only when the person says so; what is recorded there is replaced"`
}

// FloorLayersPage is what ToolFloorLayersPage answers.
type FloorLayersPage struct {
	Storeys []FloorLayersStorey `json:"storeys"`
	Room    string              `json:"room,omitempty"`
	Name    string              `json:"name,omitempty"`
	Part    string              `json:"part,omitempty"`
	Layers  []RoofLayer         `json:"layers,omitempty"`
	// Later: layers that are planned or gone are recorded too. They are not shown and stay as they are.
	Later bool `json:"later,omitempty"`
	// Roof: this ceiling is the underside of the roof, so its layers are those of the roof.
	Roof bool `json:"follows_roof,omitempty"`
	// Slab is how thick the raw slab below this floor is, recorded for the whole storey. It counts where the layer has no
	// thickness, and a layer that says otherwise contradicts it.
	Slab      *RoofValue `json:"slab_thickness,omitempty"`
	Kinds     []Object   `json:"kinds,omitempty"`
	Materials []string   `json:"materials,omitempty"`
}

// FloorLayersStorey is a storey with its rooms.
type FloorLayersStorey struct {
	ID    string            `json:"id"`
	Name  string            `json:"name"`
	Rooms []FloorLayersRoom `json:"rooms"`
}

// FloorLayersRoom says how many layers are recorded there.
type FloorLayersRoom struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Floor   int    `json:"floor"`
	Ceiling int    `json:"ceiling"`
	Roof    bool   `json:"ceiling_is_roof,omitempty"`
}

// surfaceOf is the floor or ceiling of a room that is there, or nil.
func (s *state) surfaceOf(room, part string) (*building.Storey, *building.Room, *building.Surface) {
	for _, storey := range s.b.Storeys {
		for _, r := range storey.Rooms {
			if r.ID == room && r.State != building.Removed {
				switch part {
				case "floor":
					return storey, r, &r.Floor
				case "ceiling":
					return storey, r, &r.Ceiling
				}
			}
		}
	}
	return nil, nil, nil
}

func (s *state) floorLayers(room, part string, surface *building.Surface) (layers []RoofLayer) {
	for _, l := range surface.Layers {
		if l.State.Or() != building.Existing {
			continue
		}
		value := func(param string) *RoofValue {
			if o := countingRow(s.dimensions(room+"/"+part+"/"+l.ID, param)); o != nil {
				return layerValue(o)
			}
			return nil
		}
		x := RoofLayer{ID: l.ID, Function: l.Function, Material: l.Material, Thickness: value("thickness")}
		if x.ribs() {
			if x.Width, x.Spacing = value("width"), value("spacing"); l.Between != nil {
				x.Between = *l.Between
			}
		}
		layers = append(layers, x)
	}
	return layers
}

func (j *job) floorLayersRead(ctx context.Context, now *state, room, part string) (*FloorLayersPage, error) {
	lang := i18n.Language(j.Input.Tool.Language)
	storeys, err := j.storeys(ctx, now)
	if err != nil {
		return nil, err
	}
	page := &FloorLayersPage{Storeys: []FloorLayersStorey{}}
	for _, s := range storeys {
		x := FloorLayersStorey{ID: s.ID, Name: s.Name}
		for _, r := range s.Rooms {
			if _, one, floor := now.surfaceOf(r.ID, "floor"); floor != nil && !now.b.Registry.Outdoor(one.Type) {
				x.Rooms = append(x.Rooms, FloorLayersRoom{r.ID, r.Name, len(now.floorLayers(r.ID, "floor", floor)), len(now.floorLayers(r.ID, "ceiling", &one.Ceiling)), one.Ceiling.Surface == "roof"})
			}
		}
		if len(x.Rooms) > 0 {
			page.Storeys = append(page.Storeys, x)
		}
	}
	if room == "" {
		return page, nil
	}
	storey, r, surface := now.surfaceOf(room, part)
	if surface == nil {
		return nil, fault.New(fault.Ref, "room", "there is no floor or ceiling %q", room+"/"+part)
	}
	page.Room, page.Part, page.Name = room, part, cmp.Or(r.Names[lang], colorOf(r.Name), r.ID)
	page.Roof = surface.Surface == "roof"
	if part == "floor" && len(now.dimensions(room, "slab_thickness")) == 0 {
		if o := countingRow(now.dimensions(storey.ID, "slab_thickness")); o != nil && o.Provenance() != observation.Assumed {
			page.Slab = layerValue(o)
		}
	}
	kinds := slices.Clone(FloorLayerKinds)
	for _, l := range now.floorLayers(room, part, surface) {
		if !slices.Contains(kinds, l.Function) {
			kinds = append(kinds, l.Function)
		}
		now.name(&l, lang)
		page.Layers = append(page.Layers, l)
	}
	page.Later = len(page.Layers) < len(surface.Layers)
	for _, k := range kinds {
		page.Kinds = append(page.Kinds, Object{k, floorLayerKind(k, lang)})
	}
	for _, m := range now.b.Registry.Materials() {
		if slices.Contains([]string{"wood", "insulation", "board", "membrane", "plaster", "concrete", "masonry", "ceramic", "stone", "textile", "air"}, m.Category) {
			page.Materials = append(page.Materials, cmp.Or(m.Names[lang], m.Material))
		}
	}
	slices.Sort(page.Materials)
	return page, nil
}

// floorLayerKind names a kind of layer in the words for floors and ceilings.
func floorLayerKind(kind, lang string) string {
	switch kind {
	case "structure":
		return i18n.T(lang, "Slab")
	case "joists":
		return i18n.T(lang, "Beams")
	case "finish":
		return i18n.T(lang, "Floor covering")
	case "suspended":
		return i18n.T(lang, "Hung ceiling")
	case "boards":
		return i18n.T(lang, "Boards, panels")
	}
	return (&geometry.WallLayer{Function: kind}).Kind(lang)
}

func (j *job) floorLayersPage(ctx context.Context, now *state) (*Result, error) {
	var args FloorLayersArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	page, err := j.floorLayersRead(ctx, now, args.Room, args.Part)
	if err != nil {
		return nil, err
	}
	return answeredWithin(page, visibleJSON, planBytes)
}

const floorLayersRemark = "What is missing is not known; say so and never fill it in. Nosquare looks at neither damp nor sound nor load: before work on a floor or ceiling a professional has to."

// floorLayersPart is the page as an AI client reads it. id is <room>/floor or <room>/ceiling, or empty for a list.
func (j *job) floorLayersPart(ctx context.Context, now *state, id string) (*Result, error) {
	room, part, _ := strings.Cut(id, "/")
	page, err := j.floorLayersRead(ctx, now, room, part)
	if err != nil {
		return nil, err
	}
	if room != "" {
		page.Storeys = nil
	}
	return answeredWith(struct {
		*FloorLayersPage
		Storeys []FloorLayersStorey `json:"storeys,omitempty"` // hides that of the page
		Order   string              `json:"order"`
		Remark  string              `json:"remark"`
	}{page, page.Storeys, "from the surface in the room into the structure", floorLayersRemark}, visibleJSON)
}

func (j *job) floorLayersWrite(ctx context.Context, now *state) (*Result, error) {
	var args FloorLayersArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	return j.editFloorLayers(ctx, now, &args)
}

func (j *job) editFloorLayers(ctx context.Context, now *state, args *FloorLayersArgs) (*Result, error) {
	if args == nil || args.Layers == nil {
		return nil, fault.New(fault.Usage, "layers", "say which floor or ceiling, and give all its layers")
	}
	if err := (&LayersArgs{Layers: args.Layers}).check(); err != nil {
		return nil, err
	}
	storey, _, _ := now.surfaceOf(args.Room, args.Part)
	if storey == nil {
		return nil, fault.New(fault.Ref, "room", "there is no floor or ceiling %q", args.Room+"/"+args.Part)
	}
	b := &roomBuilder{editor: newEditor(now.files), now: now, taken: map[string]bool{}}
	gone := map[string]bool{}
	var lost []string
	for i, room := range append([]string{args.Room}, args.Also...) {
		at, _, surface := now.surfaceOf(room, args.Part)
		switch {
		case surface == nil || at != storey:
			return nil, fault.New(fault.Ref, "also", "there is no room %q on this storey", room)
		case i > 0 && slices.Contains(append([]string{args.Room}, args.Also[:i-1]...), room):
			return nil, fault.New(fault.Usage, "also", "a room is there twice")
		case surface.Surface == "roof":
			return nil, fault.New(fault.Usage, room, "this ceiling is the underside of the roof; its layers are those of the roof")
		case surface.Surface == "none":
			return nil, fault.New(fault.Usage, room, "this room has no such floor or ceiling")
		}
		missing, err := b.floorLayers(room, args.Part, surface, args.Layers, i > 0)
		if err != nil {
			return nil, err
		}
		for _, id := range missing {
			gone[room+"/"+args.Part+"/"+id] = true
			lost = append(lost, fmt.Sprintf("the layer %s of %s is removed", id, room+"/"+args.Part))
		}
	}
	rows := map[string]bool{}
	for _, s := range now.b.Sessions {
		for _, o := range s.Rows {
			if gone[o.Target.ID] {
				rows[o.ID] = true
			}
		}
	}
	rest := newEditor(b.write())
	if _, err := rest.drop(now.b, func(o *observation.Observation) bool { return gone[o.Target.ID] || rows[o.Supersedes] }); err != nil {
		return nil, err
	}
	files, added, err := j.recorded(ctx, now, rest.files, b.rows)
	if err != nil {
		return nil, err
	}
	if err := j.Limits.weigh(files); err != nil {
		return nil, err
	}
	after, err := j.open(ctx, files)
	if err != nil {
		return nil, err
	}
	return j.changedTo(ctx, now, after, Change{NeedsConfirm: !j.Input.Tool.Confirmed, Added: added, Remarks: append(lost, floorLayersRemark)})
}

// floorLayers writes the layers of one floor or ceiling and their measures, and returns the ids of those that are gone.
// Layers that are planned or removed stay where they are among the others. copied: the layers are those of another room, so
// their ids only count here where the same kind of layer has them.
func (b *roomBuilder) floorLayers(room, part string, surface *building.Surface, wanted []RoofLayer, copied bool) (gone []string, err error) {
	path, list, i, err := b.find("room", room)
	if err != nil {
		return nil, err
	}
	holder := list.Items[i].Get(part)
	if holder == nil {
		return nil, fault.New(fault.Ref, "room", "there is no floor or ceiling %q", room+"/"+part)
	}
	var stored []*canon.Node
	if layers := holder.Get("layers"); layers != nil {
		stored = layers.Items
	}
	target := room + "/" + part + "/"
	taken := map[string]bool{}
	for _, l := range surface.Layers {
		taken[l.ID] = true
	}
	for _, s := range b.now.b.Sessions { // nothing that was once said of another layer comes back
		for _, o := range s.Rows {
			if id, ok := strings.CutPrefix(o.Target.ID, target); ok {
				taken[id] = true
			}
		}
	}
	old := b.now.floorLayers(room, part, surface)
	kept := map[string]bool{}
	items := nodes()
	for _, l := range wanted {
		was := slices.IndexFunc(old, func(x RoofLayer) bool {
			return x.ID == l.ID && l.ID != "" && (!copied || x.Function == l.Function)
		})
		if l.ID != "" && was < 0 && !copied {
			return nil, fault.New(fault.Ref, "layers", "the layers have changed in the meantime")
		}
		if !slices.Contains(FloorLayerKinds, l.Function) && (was < 0 || old[was].Function != l.Function) {
			return nil, fault.New(fault.Usage, "layers", "say of every layer what it is")
		}
		var before RoofLayer
		if was >= 0 {
			before = old[was]
		} else {
			l.ID = l.Function
			for n := 2; taken[l.ID]; n++ {
				l.ID = l.Function + "_" + strconv.Itoa(n)
			}
			taken[l.ID] = true
		}
		kept[l.ID] = true
		l.Material, l.Between = cmp.Or(b.now.materialAgain(l.Material, before.Material), unknownLayers), b.now.materialAgain(l.Between, before.Between)
		for _, name := range [][2]string{{l.Material, before.Material}, {l.Between, before.Between}} { // one from the files may stay
			if name[0] != name[1] && utf8.RuneCountInString(name[0]) > longestName {
				return nil, fault.New(fault.Usage, "layers", "the name of a material has at most %d characters", longestName)
			}
		}
		item := fields("id", l.ID, "function", l.Function, "material", l.Material)
		if l.ribs() && l.Between != "" {
			item.Set("between", canon.NewString(l.Between))
		}
		if k := slices.IndexFunc(stored, func(n *canon.Node) bool { return text(n, "id") == l.ID && n.Get("state") != nil }); k >= 0 {
			item.Set("state", stored[k].Get("state"))
		}
		items.Items = append(items.Items, item)
		for _, param := range []string{"thickness", "width", "spacing"} {
			v := l.values()[param]
			if there := before.values()[param]; copied && v != nil && v.Source == "survey" { // nobody has measured it in this room
				if v = (&RoofValue{v.Value, "statement"}); there != nil && there.Value == v.Value {
					v = there
				}
			}
			sigma := 0.0
			if v != nil {
				sigma = layerDoubt(v.Source)
			}
			b.measure(target+l.ID, param, v, sigma, b.now.dimensions(target+l.ID, param), "")
		}
	}
	after := "" // the layer in front of the one that stays
	for _, n := range stored {
		id, state := text(n, "id"), building.State(text(n, "state"))
		if state.Or() == building.Existing {
			if kept[id] {
				after = id
			} else {
				gone = append(gone, id)
			}
			continue
		}
		at := slices.IndexFunc(items.Items, func(x *canon.Node) bool { return text(x, "id") == after }) + 1
		items.Items = slices.Insert(items.Items, at, n)
		after = id
	}
	if len(items.Items) == 0 {
		holder.Delete("layers")
	} else {
		holder.Set("layers", items)
	}
	b.dirty[path] = true
	return gone, nil
}
