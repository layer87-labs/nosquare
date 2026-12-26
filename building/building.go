// Package building loads a building directory, checks that everything in it fits together, and appends
// observations. It holds what was entered, never a coordinate; package geometry derives those.
package building

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/object"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/registry"
	"github.com/layer87-labs/nosquare/schema"
)

// File is a model file as it was written, in the order in which files are loaded.
type File struct {
	Path string
	Root *canon.Node
}

// Session is one observation file.
type Session struct {
	Path  string
	Raw   []byte
	Rows  []*observation.Observation
	Lines []int // line of every row
}

// Building is a loaded building. It is not changed after Load and safe for concurrent use.
type Building struct {
	Config   Config
	Info     Info
	Storeys  []*Storey // from bottom to top
	BuildUps []*BuildUp
	Grid     []*Axis
	Points   []*Point
	Elements []*Element
	Systems  []*System
	Bindings []Binding
	Fittings []Fitting
	Plot     *Plot // nil: nothing is known around the house
	Findings []Finding
	Entries  []Entry
	Boards   []*Board
	Found    []*Found
	Heat     *Heat // nil: nobody has said anything about heat
	// RadioLosses are what walls take from a radio signal, as somebody has entered it.
	RadioLosses []RadioLoss
	Registry    *registry.Registry
	// PropertySources says where values in props come from, by object and key. Values written in the model have none.
	PropertySources map[string]map[string]string

	Files    []File
	Sessions []Session
	// Observations are the active ones of all sessions: those that nothing supersedes. What gives a point of the plot
	// its place or height is in Plot.Observations instead.
	Observations []*observation.Observation

	index            map[string]entry
	storeyIndex      map[string]int
	withdrawn        map[string]bool
	repeated         map[string]bool // rows that replace one with the same result
	devices          map[string]deviceAt
	wallObservations map[string][]*observation.Observation
	templates        map[string]*object.Template
	inputHash        string
}

type entry struct {
	category string
	object   any
	file     string
	owner    string // storey of a room, wall, opening or point; system of a node or segment
}

func lookup[T any](b *Building, id string) *T {
	object, _ := b.index[id].object.(*T)
	return object
}

// Room and the other lookups return nil when there is no such object.
func (b *Building) Room(id string) *Room       { return lookup[Room](b, id) }
func (b *Building) Point(id string) *Point     { return lookup[Point](b, id) }
func (b *Building) Wall(id string) *Wall       { return lookup[Wall](b, id) }
func (b *Building) Opening(id string) *Opening { return lookup[Opening](b, id) }
func (b *Building) Element(id string) *Element { return lookup[Element](b, id) }
func (b *Building) Node(id string) *Node       { return lookup[Node](b, id) }
func (b *Building) Segment(id string) *Segment { return lookup[Segment](b, id) }
func (b *Building) Storey(id string) *Storey   { return lookup[Storey](b, id) }
func (b *Building) System(id string) *System   { return lookup[System](b, id) }

// BuildUp returns the layers of a wall, or nil.
func (b *Building) BuildUp(w *Wall) *BuildUp {
	if w.BuildUp == nil {
		return nil
	}
	return lookup[BuildUp](b, *w.BuildUp)
}

// RoofBuildUp returns the layers of a plane of a roof, or nil. They are its own when they differ from those that the roof
// has: what was measured on the roof then says nothing about this plane.
func (b *Building) RoofBuildUp(e *Element, p *RoofPlane) (buildUp *BuildUp, own bool) {
	if p.BuildUp == nil {
		if e.BuildUp == nil {
			return nil, false
		}
		return lookup[BuildUp](b, *e.BuildUp), false
	}
	return lookup[BuildUp](b, *p.BuildUp), e.BuildUp != nil && *e.BuildUp != *p.BuildUp
}

// Owner returns the storey of a room, wall, opening or point, or the system of a node or segment.
func (b *Building) Owner(id string) string { return b.index[id].owner }

// StoreyIndex returns the place of a storey from the bottom, -1 when there is none.
func (b *Building) StoreyIndex(id string) int {
	if i, ok := b.storeyIndex[id]; ok {
		return i
	}
	return -1
}

// Withdrawn reports whether a row belongs to an older revision of a drawing and speaks of something that the newer
// revision no longer has.
func (b *Building) Withdrawn(o *observation.Observation) bool { return b.withdrawn[o.ID] }

// Repeated reports whether a value was measured again with the same result.
func (b *Building) Repeated(o *observation.Observation) bool { return b.repeated[o.ID] }

func (b *Building) withdrawnRows(sessions []Session) map[string]bool {
	var rows []*observation.Observation
	for _, s := range sessions {
		rows = append(rows, s.Rows...)
	}
	result := map[string]bool{}
	for _, o := range observation.OlderRevisions(rows) {
		if slices.ContainsFunc(o.Mentioned(), func(id string) bool { return b.index[id].category == "" }) {
			result[o.ID] = true
		}
	}
	return result
}

// FaceRing returns the ring that carries a face; it is empty when none has both ends.
func (b *Building) FaceRing(f Face) []string {
	if f.Room != "" {
		if room := b.Room(f.Room); room != nil {
			return room.Boundary
		}
		return nil
	}
	if storey := b.Storey(f.Outline); storey != nil {
		for _, ring := range storey.Rings() {
			if containsAll(ring, f.Edge) {
				return ring
			}
		}
	}
	return nil
}

func containsAll(ring, ids []string) bool {
	for _, id := range ids {
		if !slices.Contains(ring, id) {
			return false
		}
	}
	return true
}

// WallObservations returns what was observed on a wall or one of its faces.
func (b *Building) WallObservations(wall string) []*observation.Observation {
	return b.wallObservations[wall]
}

// InputHash identifies everything that geometry is derived from. Bindings, findings and comments do not move it.
func (b *Building) InputHash() string { return b.inputHash }

type loader struct {
	source   Reader
	limits   Limits
	bytes    int64
	files    int
	rooms    int
	problems fault.List
	b        *Building

	configFile string // the name it has in this building
}

// Load reads a building and reports every problem it finds in one pass.
func Load(ctx context.Context, source Reader, limits Limits) (*Building, error) {
	l := &loader{source: source, limits: limits.withDefaults(), b: &Building{
		index: map[string]entry{}, templates: map[string]*object.Template{}, storeyIndex: map[string]int{}, wallObservations: map[string][]*observation.Observation{},
	}}
	for _, step := range []func(context.Context) error{
		l.version, l.model, l.sessions, l.findings, l.entries, l.boards, l.found, l.radio, l.heat, l.registry, l.objects, l.references,
	} {
		if err := step(ctx); err != nil {
			return nil, err
		}
	}
	l.finish()
	return l.b, nil
}

// Reload loads a building again that has been written to since it was opened. What is refused only since it was taken in stays
// as it is (see Limits.Stored); more of it is refused. Before is nil when it is opened for the first time.
func Reload(ctx context.Context, source Reader, before *Building) (*Building, error) {
	b, err := Load(ctx, source, Limits{Stored: true})
	if err == nil && before != nil {
		err = b.NewlyMisplaced(before)
	}
	if err != nil {
		return nil, err
	}
	return b, nil
}

func (l *loader) read(ctx context.Context, name string) ([]byte, error) {
	data, err := ReadFile(ctx, l.source, name, l.limits.FileBytes)
	if err != nil {
		return nil, err
	}
	l.bytes += int64(len(data))
	l.files++
	if l.bytes > l.limits.TotalBytes || l.files > l.limits.Files {
		return nil, fault.New(fault.Limit, name, "building is larger than %d files or %d bytes", l.limits.Files, l.limits.TotalBytes)
	}
	return data, nil
}

func (l *loader) yaml(ctx context.Context, name string) (*canon.Node, error) {
	data, err := l.read(ctx, name)
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(name, object.Dir) && len(data) > object.MaxBytes {
		return nil, fault.New(fault.Limit, name, "file is larger than %d bytes", object.MaxBytes)
	}
	node, err := canon.ParseYAML(data, name)
	if err != nil {
		return nil, err
	}
	return node, l.shape(node, name)
}

func (l *loader) version(ctx context.Context) error {
	config, err := l.config(ctx)
	if err != nil {
		return err
	}
	found := "none"
	if v := config.Get("schema"); v != nil {
		found = v.Text
	}
	if found != fmt.Sprint(nosquare.SchemaVersion) {
		return fault.New(fault.Version, l.configFile, "building has schema %s, tool needs %d", found, nosquare.SchemaVersion)
	}
	return nil
}

// config reads the file that marks a building, under its current or a former name.
func (l *loader) config(ctx context.Context) (*canon.Node, error) {
	for _, l.configFile = range nosquare.ConfigFiles() {
		node, err := l.yaml(ctx, l.configFile)
		if !errors.Is(err, fs.ErrNotExist) {
			return node, err
		}
	}
	return nil, fault.New(fault.NoBuilding, "", "no %s found", nosquare.ConfigFile)
}

// currentKey gives a former name of ConfigKey the current one.
func currentKey(config *canon.Node) {
	if config == nil || config.Get(nosquare.ConfigKey) != nil {
		return
	}
	for i, key := range config.Keys {
		if slices.Contains(nosquare.ConfigKeys(), key) {
			config.Keys[i] = nosquare.ConfigKey
			return
		}
	}
}

func (l *loader) model(ctx context.Context) error {
	for _, m := range fileKinds {
		if m.part == "" {
			continue
		}
		names := []string{m.pattern}
		if m.pattern == nosquare.ConfigFile {
			names[0] = l.configFile
		}
		if dir, pattern := path.Split(m.pattern); strings.Contains(pattern, "*") {
			all, err := l.source.List(ctx, path.Clean(dir))
			if err != nil {
				return fault.Wrap(fault.IO, dir, err)
			}
			names = slices.DeleteFunc(all, func(name string) bool { return !match(m.pattern, name) })
		}
		for _, name := range names {
			node, err := l.yaml(ctx, name)
			if name == l.configFile {
				currentKey(node)
			}
			if errors.Is(err, fs.ErrNotExist) && (name == fittingsPath || name == plotPath) {
				continue // optional
			}
			if errors.Is(err, fs.ErrNotExist) {
				return fault.New(fault.NoBuilding, "", "%s is missing", name)
			} else if err != nil {
				return err
			}
			l.b.Files = append(l.b.Files, File{name, node})
			if err := l.countRooms(node, name); err != nil {
				return err
			}
			problems := schema.Check(schema.Model, m.part, node, name)
			if err := l.report(problems); err != nil {
				return err
			}
			if len(problems) == 0 {
				if err := l.numbers(node, name); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (l *loader) sessions(ctx context.Context) error {
	names, err := l.source.List(ctx, "observations")
	if err != nil {
		return fault.Wrap(fault.IO, "observations", err)
	}
	count := 0
	for _, name := range names {
		if !IsFile(name) {
			continue
		}
		raw, err := l.read(ctx, name)
		if err != nil {
			return err
		}
		nodes, lines, err := canon.ParseJSONL(raw, name)
		if err != nil {
			return err
		}
		if count += len(nodes); count > l.limits.Observations {
			return fault.New(fault.Limit, name, "more than %d observations", l.limits.Observations)
		}
		session := Session{Path: name, Raw: raw, Lines: lines}
		for i, node := range nodes {
			place := fmt.Sprintf("%s:%d", name, lines[i])
			if err := l.shape(node, place); err != nil {
				return err
			}
			row, problems := decodeObservation(node, place)
			if err := l.report(problems); err != nil {
				return err
			}
			if len(problems) == 0 {
				if err := l.numbers(node, place); err != nil {
					return err
				}
			}
			session.Rows = append(session.Rows, row)
			nodes[i] = nil // read; together the trees of a long session take more than its rows
		}
		l.b.Sessions = append(l.b.Sessions, session)
	}
	return nil
}

func decodeObservation(node *canon.Node, place string) (*observation.Observation, fault.List) {
	if problems := schema.Check(schema.Observation, "", node, place); len(problems) > 0 {
		return nil, problems
	}
	row := &observation.Observation{}
	if err := node.Decode(row); err != nil {
		return nil, fault.List{fault.Wrap(fault.Schema, place, err)}
	}
	row.AlongKnown = node.Get("along") != nil
	if row.Kind == observation.Property {
		if err := node.Get("value").Decode(&row.Content); err != nil {
			return nil, fault.List{fault.Wrap(fault.Schema, place, err)}
		}
	}
	return row, nil
}

func (l *loader) findings(ctx context.Context) error {
	node, err := l.yaml(ctx, findingsPath)
	if errors.Is(err, fs.ErrNotExist) {
		return l.problems.Err()
	} else if err != nil {
		return err
	}
	l.problems = append(l.problems, schema.Check(schema.Findings, "", node, findingsPath)...)
	if len(l.problems) > 0 {
		return l.problems
	}
	return l.decode(File{findingsPath, node}, &struct {
		Findings *[]Finding `json:"findings"`
	}{&l.b.Findings})
}

// entries reads the to-do list. Like findings it is not an input of the geometry.
func (l *loader) entries(ctx context.Context) error {
	node, err := l.yaml(ctx, entriesPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	l.problems = append(l.problems, schema.Check(schema.Model, "entries_file", node, entriesPath)...)
	if len(l.problems) > 0 {
		return l.problems
	}
	if err := l.decode(File{entriesPath, node}, &struct {
		Entries *[]Entry `json:"entries"`
	}{&l.b.Entries}); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, e := range l.b.Entries {
		if seen[e.ID] {
			l.problems = append(l.problems, fault.New(fault.DuplicateID, entriesPath, "%s is already used in %s", e.ID, entriesPath))
		}
		seen[e.ID] = true
	}
	return l.problems.Err()
}

// boards reads what is inside the distribution boards. Like the to-do list it is not an input of the geometry.
func (l *loader) boards(ctx context.Context) error {
	node, err := l.yaml(ctx, boardsPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	l.problems = append(l.problems, schema.Check(schema.Model, "boards_file", node, boardsPath)...)
	if len(l.problems) > 0 {
		return l.problems
	}
	err = l.decode(File{boardsPath, node}, &struct {
		Boards *[]*Board `json:"boards"`
	}{&l.b.Boards})
	l.b.indexDevices()
	return err
}

// found reads the lines that somebody came across. They are not an input of the geometry either.
func (l *loader) found(ctx context.Context) error {
	node, err := l.yaml(ctx, foundPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	l.problems = append(l.problems, schema.Check(schema.Model, "found_file", node, foundPath)...)
	if len(l.problems) > 0 {
		return l.problems
	}
	return l.decode(File{foundPath, node}, &struct {
		Found *[]*Found `json:"found"`
	}{&l.b.Found})
}

// heat reads what people have said about heat. It is no input of the geometry.
func (l *loader) heat(ctx context.Context) error {
	node, err := l.yaml(ctx, heatPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	l.problems = append(l.problems, schema.Check(schema.Model, "heat_file", node, heatPath)...)
	if len(l.problems) > 0 {
		return l.problems
	}
	return l.decode(File{heatPath, node}, &l.b.Heat)
}

// radio reads what walls take from a radio signal. It is no input of the geometry.
func (l *loader) radio(ctx context.Context) error {
	node, err := l.yaml(ctx, radioPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	l.problems = append(l.problems, schema.Check(schema.Model, "radio_file", node, radioPath)...)
	if len(l.problems) > 0 {
		return l.problems
	}
	return l.decode(File{radioPath, node}, &struct {
		Losses *[]RadioLoss `json:"losses"`
	}{&l.b.RadioLosses})
}

func (l *loader) registry(ctx context.Context) error {
	names, err := l.source.List(ctx, "types")
	if err != nil {
		return fault.Wrap(fault.IO, "types", err)
	}
	var extra []registry.File
	for _, name := range names {
		if !IsFile(name) {
			continue
		}
		data, err := l.read(ctx, name)
		if err != nil {
			return err
		}
		extra = append(extra, registry.File{Path: name, Data: data})
	}
	l.b.Registry, err = registry.New(extra...)
	return err
}

// decode fills typed structs from a file that has passed its schema.
func (l *loader) decode(f File, target any) error {
	if err := f.Root.Decode(target); err != nil {
		return fault.Wrap(fault.Schema, f.Path, err)
	}
	return nil
}

func (l *loader) finish() {
	b := l.b
	for _, session := range b.Sessions {
		for _, o := range session.Rows {
			if !b.withdrawn[o.ID] {
				b.Observations = append(b.Observations, o)
			}
		}
	}
	b.repeated = observation.Repeated(b.Observations)
	b.Observations = observation.Active(b.Observations)
	b.takeOutside()
	for _, o := range b.Observations {
		if wall := cmpOr(o.Wall, o.Target.Wall); wall != "" {
			b.wallObservations[wall] = append(b.wallObservations[wall], o)
		}
	}
	b.recordProperties()
	digest := sha256.New()
	for _, f := range b.Files {
		if !strings.HasPrefix(f.Path, "model/bindings/") {
			digest.Write([]byte(f.Path + "\n"))
			digest.Write(f.Root.YAMLWithoutComments())
		}
	}
	for _, s := range b.Sessions {
		digest.Write([]byte(s.Path + "\n"))
		digest.Write(s.Raw)
	}
	b.inputHash = hex.EncodeToString(digest.Sum(nil))
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
