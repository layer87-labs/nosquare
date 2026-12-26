package survey

// A door between two rooms ties them to each other: the wall thickness at both jambs and the two crosswise distances.
// Those need the edges of the door on both faces. A model that names only one face loses nothing by gaining the other
// two points: they are topology, the same edges seen from the other room, and carry no measure.

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// Linked is what became of the doors that lacked their far edges.
type Linked struct {
	Added   []string // openings that now have edges on both faces
	Skipped map[string]i18n.Text
}

type farSide struct {
	room   *building.Room
	ends   [2]string
	at     int    // where the new points go into the boundary
	order  [2]int // which of the inner jambs comes first there
	storey string
}

// LinkDoors gives every door between two rooms its edges on the far face, where the order of the points on that side
// is certain. It changes model files; call NewCatalogue again when something was added.
func (c *Catalogue) LinkDoors(ctx context.Context, store building.Store) (Linked, error) {
	out := Linked{Skipped: map[string]i18n.Text{}}
	changed := changes{}
	for _, s := range c.Storeys {
		for _, o := range s.Openings {
			b := c.Building
			spec := b.Opening(o.ID)
			if spec == nil || strings.Contains(o.Type, "window") || len(o.Rooms) != 2 || len(spec.Jambs.Outside) != 0 ||
				len(spec.Jambs.Inside) != 2 {
				continue
			}
			far, why := c.farSide(spec)
			if far == nil {
				out.Skipped[o.ID] = why
				continue
			}
			if err := changed.link(b, spec, far); err != nil {
				return out, err
			}
			out.Added = append(out.Added, o.ID)
		}
	}
	if len(out.Added) == 0 {
		return out, nil
	}
	loaded, err := changed.write(ctx, store, c.Building)
	if err != nil {
		return Linked{Skipped: out.Skipped}, err
	}
	c.Building = loaded
	return out, nil
}

func (c *Catalogue) farSide(spec *building.Opening) (*farSide, i18n.Text) {
	b := c.Building
	wall := b.Wall(spec.Host)
	if wall == nil {
		return nil, i18n.M("its wall is unknown")
	}
	inside := spec.Jambs.Inside
	var near *building.Room
	var face *building.Face
	for i := range wall.Faces {
		room := b.Room(wall.Faces[i].Room)
		switch {
		case room == nil:
		case slices.Contains(room.Boundary, inside[0]) && slices.Contains(room.Boundary, inside[1]):
			near = room
		default:
			face = &wall.Faces[i]
		}
	}
	if near == nil || face == nil || len(face.Edge) != 2 {
		return nil, i18n.M("the wall does not name one face in each of two rooms")
	}
	room := b.Room(face.Room)
	// the boundary from one end of the face to the other, the short way round
	n := len(room.Boundary)
	from, to := slices.Index(room.Boundary, face.Edge[0]), slices.Index(room.Boundary, face.Edge[1])
	if from < 0 || to < 0 {
		return nil, i18n.M("the far face is not part of the boundary of its room")
	}
	if 2*((to-from+n)%n) > n {
		from, to = to, from
	}
	// outside[i] lies opposite inside[i]; seen from the other room the two come in the opposite order
	steps := (slices.Index(near.Boundary, inside[1]) - slices.Index(near.Boundary, inside[0]) + len(near.Boundary)) % len(near.Boundary)
	order := [2]int{1, 0}
	if 2*steps > len(near.Boundary) {
		order = [2]int{0, 1}
	}
	far := &farSide{room: room, ends: [2]string{room.Boundary[from], room.Boundary[to]}, order: order,
		storey: b.Owner(room.ID), at: from + 1}
	between := (to - from + n) % n
	if between == 1 {
		return far, i18n.Text{}
	}
	// other openings on the same side: the drawn positions say which comes first
	position := func(p string) (plane.P2, bool) {
		f, ok := c.Facts.Points[p]
		if !ok || f.X == nil || f.Y == nil {
			return plane.P2{}, false
		}
		return plane.P2{*f.X, *f.Y}, true
	}
	a, okA := position(far.ends[0])
	z, okZ := position(far.ends[1])
	first, okFirst := position(inside[order[0]])
	second, okSecond := position(inside[order[1]])
	unsure := i18n.M("other openings share that side and positions are missing")
	if !okA || !okZ || !okFirst || !okSecond {
		return nil, unsure
	}
	u := plane.Unit(a, z)
	low, high := first.Sub(a).Dot(u), second.Sub(a).Dot(u)
	for k := 1; k < between; k++ {
		p, ok := position(room.Boundary[(from+k)%n])
		if !ok {
			return nil, unsure
		}
		switch along := p.Sub(a).Dot(u); {
		case along < min(low, high):
			far.at = from + k + 1
		case along <= max(low, high):
			return nil, i18n.M("another point lies opposite the door")
		}
	}
	return far, i18n.Text{}
}

// changes are the model files to write, by path, so that each is written and the building loaded only once.
type changes map[string]*canon.Node

// link adds the two points to the file of the storey, and to the loaded building as far as the next door on it needs.
func (changed changes) link(b *building.Building, spec *building.Opening, far *farSide) error {
	var path string
	var root *canon.Node
	ofStorey := func(_ string, root *canon.Node) bool {
		s := root.Get("storey")
		return s != nil && s.Get("id") != nil && s.Get("id").Text == far.storey
	}
	for p, r := range changed {
		if ofStorey(p, r) {
			path, root = p, r
		}
	}
	if root == nil {
		var err error
		if path, root, err = file(b, ofStorey); err != nil || root == nil {
			return fault.New(fault.Ref, far.storey, "no file of this storey with points: %v", err)
		}
	}
	stem := "p-" + strings.TrimPrefix(spec.ID, "op-") + "-far"
	outside := [2]string{freeID(b, stem)}
	for n := 1; ; n++ {
		if candidate := freeID(b, stem+"-b"); candidate != outside[0] {
			outside[1] = candidate
			break
		}
	}
	points := root.Get("points")
	rooms := root.Get("rooms")
	openings := root.Get("openings")
	if points == nil || rooms == nil || openings == nil {
		return fault.New(fault.Ref, far.storey, "no file of this storey with points: %v", path)
	}
	for _, id := range outside {
		point := &canon.Node{Kind: canon.Map}
		point.Set("id", canon.NewString(id))
		point.Set("kind", canon.NewString("opening_edge"))
		point.Set("on", strs(far.ends[0], far.ends[1]))
		points.Items = append(points.Items, point)
	}
	added := []string{outside[far.order[0]], outside[far.order[1]]}
	for _, r := range rooms.Items {
		if id := r.Get("id"); id != nil && id.Text == far.room.ID {
			boundary := r.Get("boundary")
			at := min(far.at, len(boundary.Items))
			boundary.Items = slices.Insert(boundary.Items, at, canon.NewString(added[0]), canon.NewString(added[1]))
		}
	}
	for _, o := range openings.Items {
		if id := o.Get("id"); id != nil && id.Text == spec.ID {
			o.Get("jambs").Set("outside", strs(outside[0], outside[1]))
		}
	}
	far.room.Boundary = slices.Insert(slices.Clone(far.room.Boundary), min(far.at, len(far.room.Boundary)), added...)
	spec.Jambs.Outside = outside[:]
	changed[path] = root
	return nil
}

// write stores the files and loads the building from them; when it no longer loads, they are put back.
func (changed changes) write(ctx context.Context, store building.Store, b *building.Building) (loaded *building.Building, err error) {
	before := map[string][]byte{}
	defer func() {
		if err == nil {
			return
		}
		for path, content := range before {
			if restore := store.Write(ctx, path, content); restore != nil {
				err = fault.Wrap(fault.IO, path, restore)
			}
		}
	}()
	for _, path := range slices.Sorted(maps.Keys(changed)) {
		content, err := building.ReadFile(ctx, store, path, building.DefaultLimits.FileBytes)
		if err != nil {
			return nil, err
		}
		if err := store.Write(ctx, path, changed[path].YAML()); err != nil {
			return nil, fault.Wrap(fault.IO, path, err)
		}
		before[path] = content
	}
	return building.Reload(ctx, store, b)
}
