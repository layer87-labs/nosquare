package building

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
)

// Found is a cable or pipe that somebody came across, typically with a wall open, and of which only a part is known.
// A line whose whole run is known belongs into a system as segments; this is for what is not yet known.
type Found struct {
	ID   string `json:"id"`   // found-<number>
	Kind string `json:"kind"` // cable, pipe, duct
	// Spots are the places where it was seen, in the order in which it runs.
	Spots []Spot `json:"spots"`
	From  string `json:"from,omitempty"` // node at one end; empty: not known
	To    string `json:"to,omitempty"`
	Look  string `json:"look,omitempty"` // e.g. NYM, copper pipe
	Color string `json:"color,omitempty"`
	Size  string `json:"size,omitempty"` // as read off or estimated, e.g. 3x1.5 or 22 mm
	// Live is what somebody says, never a proof: live, dead or unknown.
	Live    string `json:"live"`
	Guess   string `json:"guess,omitempty"` // what it might be
	By      string `json:"by,omitempty"`    // who says so
	Date    string `json:"date,omitempty"`
	Circuit string `json:"circuit,omitempty"` // once it is known
	Note    string `json:"note,omitempty"`
}

// Spot is a place on a wall of a room, or a point of the model such as a point of the plot. Lengths are in mm.
type Spot struct {
	Room   string   `json:"room,omitempty"`
	Edge   []string `json:"edge,omitempty"`   // the two corners of the wall
	Anchor string   `json:"anchor,omitempty"` // the corner the distance is measured from
	Along  *float64 `json:"along,omitempty"`
	Height *float64 `json:"height,omitempty"` // above the floor
	Point  string   `json:"point,omitempty"`
}

// Values of a found line.
var (
	FoundKinds = []string{"cable", "pipe", "duct"}
	FoundLive  = []string{"live", "dead", "unknown"}
)

// Limits of found lines.
const (
	MaxFound = 5000
	MaxSpots = 50
)

const foundPath = "model/found.yaml"

// Number is what people call a found line.
func (f Found) Number() int {
	n, _ := strconv.Atoi(strings.TrimPrefix(f.ID, "found-"))
	return n
}

// OpenEnds counts the ends of which nobody knows where they lead. A line that is said to be dead stays open: dead
// today can be a circuit that is switched off.
func (f Found) OpenEnds() int {
	n := 0
	for _, end := range []string{f.From, f.To} {
		if end == "" {
			n++
		}
	}
	return n
}

// Line returns a found line, or nil.
func (b *Building) Line(id string) *Found {
	for _, f := range b.Found {
		if f.ID == id {
			return f
		}
	}
	return nil
}

func (r *references) allFound() {
	seen := map[string]bool{}
	for _, f := range r.b.Found {
		place := foundPath + " (" + f.ID + ")"
		if seen[f.ID] {
			r.fail(place, "%s is used twice", f.ID)
		}
		seen[f.ID] = true
		for _, end := range []string{f.From, f.To} {
			if end != "" {
				r.need(end, place, categoryNode)
			}
		}
		if f.Circuit != "" {
			r.need(f.Circuit, place, categorySystem)
		}
		for _, s := range f.Spots {
			if s.Point != "" {
				r.need(s.Point, place, categoryPoint)
				continue
			}
			if !r.need(s.Room, place, categoryRoom) {
				continue
			}
			boundary := r.b.Room(s.Room).Boundary
			if len(s.Edge) != 2 || !containsAll(boundary, s.Edge) || !slices.Contains(s.Edge, s.Anchor) {
				r.fail(place, "a spot needs two corners of %s and one of them as anchor", s.Room)
			}
		}
	}
}

func (b *Building) checkFound(f *Found) error {
	switch {
	case !slices.Contains(FoundKinds, f.Kind):
		return fault.New(fault.Usage, "kind", "has to be cable, pipe or duct")
	case !slices.Contains(FoundLive, f.Live):
		return fault.New(fault.Usage, "live", "has to be live, dead or unknown")
	case len(f.Spots) == 0 || len(f.Spots) > MaxSpots:
		return fault.New(fault.Usage, "spots", "a found line needs a place where it was seen")
	}
	for _, text := range []string{f.Look, f.Color, f.Size, f.Guess, f.By} {
		if utf8.RuneCountInString(text) > MaxDeviceText {
			return fault.New(fault.Limit, f.ID, "a text is too long")
		}
	}
	if utf8.RuneCountInString(f.Note) > MaxBoardNote {
		return fault.New(fault.Limit, f.ID, "a text is too long")
	}
	if _, err := time.Parse("2006-01-02", f.Date); f.Date != "" && err != nil {
		return fault.New(fault.Usage, f.Date, "has to be a date as YYYY-MM-DD")
	}
	for _, s := range f.Spots {
		for _, v := range []*float64{s.Along, s.Height} {
			if v != nil && !(*v >= -100_000 && *v <= 1_000_000) {
				return fault.New(fault.Usage, f.ID, "a length is out of range")
			}
		}
	}
	return nil
}

// Straight says how long the wall between two corners of a room is, and whether the boundary runs straight from the
// one to the other (the edges of doors in between are fine). known is false while a position is missing.
func Straight(boundary []string, at func(id string) (x, y float64, ok bool), from, to string) (length float64, straight, known bool) {
	ax, ay, a := at(from)
	bx, by, b := at(to)
	i, j := slices.Index(boundary, from), slices.Index(boundary, to)
	if !a || !b || i < 0 || j < 0 || i == j {
		return 0, false, false
	}
	length = math.Hypot(bx-ax, by-ay)
	if length == 0 {
		return 0, false, false
	}
	// either way round the room may be the wall
	walk := func(i, j int) bool {
		for k := (i + 1) % len(boundary); k != j; k = (k + 1) % len(boundary) {
			x, y, ok := at(boundary[k])
			if !ok {
				continue
			}
			along := ((x-ax)*(bx-ax) + (y-ay)*(by-ay)) / length
			across := ((x-ax)*(by-ay) - (y-ay)*(bx-ax)) / length
			if math.Abs(across) > wallTolerance || along < -wallTolerance || along > length+wallTolerance {
				return false
			}
		}
		return true
	}
	return length, walk(i, j) || walk(j, i), true
}

const wallTolerance = 50.0 // mm

// RemoveFound takes a line out of the record, e.g. one written down by mistake.
func (b *Building) RemoveFound(ctx context.Context, store Store, id string) error {
	all := slices.DeleteFunc(slices.Clone(b.Found), func(f *Found) bool { return f.ID == id })
	if len(all) == len(b.Found) {
		return fault.New(fault.Ref, id, "no such found line")
	}
	return writeFound(ctx, store, all)
}

// SetFound records a found line: a new one gets the next number, one with an id replaces that. b is not changed.
func (b *Building) SetFound(ctx context.Context, store Store, f Found) (*Found, error) {
	if f.Live == "" {
		f.Live = "unknown"
	}
	f.Spots = slices.Clone(f.Spots)
	if err := b.checkFound(&f); err != nil {
		return nil, err
	}
	all := slices.Clone(b.Found)
	i := slices.IndexFunc(all, func(o *Found) bool { return o.ID == f.ID })
	switch {
	case f.ID == "":
		// a number is never handed out twice: an entry of the to-do list outlives a removed line
		last := 0
		for _, o := range all {
			last = max(last, o.Number())
		}
		for _, e := range b.Entries {
			if rest, ok := strings.CutPrefix(e.Finding, OpenEndRule("found-")); ok {
				n, _ := strconv.Atoi(rest)
				last = max(last, n)
			}
		}
		f.ID = fmt.Sprintf("found-%d", last+1)
		all = append(all, &f)
	case i < 0:
		return nil, fault.New(fault.Ref, f.ID, "no such found line")
	default:
		all[i] = &f
	}
	if len(all) > MaxFound {
		return nil, fault.New(fault.Limit, foundPath, "more than %d entries", MaxFound)
	}
	return &f, writeFound(ctx, store, all)
}

func writeFound(ctx context.Context, store Store, all []*Found) error {
	before, err := ReadFile(ctx, store, foundPath, DefaultLimits.FileBytes)
	existed := err == nil
	if !existed && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	root := &canon.Node{Kind: canon.Map}
	if existed {
		if root, err = canon.ParseYAML(before, foundPath); err != nil {
			return err
		}
	}
	list := &canon.Node{Kind: canon.List}
	for _, f := range all {
		node, err := canon.FromValue(f)
		if err != nil {
			return fault.Wrap(fault.Usage, f.ID, err)
		}
		list.Items = append(list.Items, node)
	}
	root.Set("found", list)
	return replace(ctx, store, foundPath, root.YAML(), before, existed, "found: []\n")
}

// replace writes a file that has to load again, else it is taken back. empty is what stands for no file.
func replace(ctx context.Context, store Store, path string, content, before []byte, existed bool, empty string) error {
	if int64(len(content)) > DefaultLimits.FileBytes {
		return fault.New(fault.Limit, path, "file is larger than %d bytes", DefaultLimits.FileBytes)
	}
	if err := store.Write(ctx, path, content); err != nil {
		return fault.Wrap(fault.IO, path, err)
	}
	if _, err := Load(ctx, store, Limits{}); err != nil {
		if !existed {
			before = []byte(empty)
		}
		return errors.Join(err, store.Write(ctx, path, before))
	}
	return nil
}

// OpenEndRule is the finding of check that asks where a found line leads.
func OpenEndRule(id string) string { return "f-found-open-end-" + id }

// RecordFound records a found line and, while an end of it is not known, puts the question on the to-do list, once.
// The entry is closed by the check when both ends are known or the line is recorded as dead.
func (b *Building) RecordFound(ctx context.Context, store Store, f Found, question, date, via string) (*Found, error) {
	written, err := b.SetFound(ctx, store, f)
	if err != nil || written.OpenEnds() == 0 {
		return written, err
	}
	after, err := Load(ctx, store, Limits{})
	if err != nil {
		return written, err
	}
	finding := OpenEndRule(written.ID)
	if slices.ContainsFunc(after.Entries, func(e Entry) bool { return e.Finding == finding }) {
		return written, nil
	}
	place := written.Spots[0].Room
	if place == "" {
		place = written.Spots[0].Point
	}
	_, err = after.SetEntry(ctx, store, Entry{Kind: "question", Text: question, Place: place, Finding: finding,
		Date: date, By: written.By, Changed: date, ChangedBy: written.By, ChangedVia: via})
	return written, err
}
