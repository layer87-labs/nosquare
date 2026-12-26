package observation

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
)

// Active leaves out superseded rows, and drawing values for which a later drawing gives another one.
func Active(rows []*Observation) []*Observation {
	rows = NotSuperseded(rows)
	outdated := map[string]bool{}
	for _, c := range SameValue(rows) {
		if c.Decided {
			outdated[c.Older.ID] = true
		}
	}
	return without(rows, outdated)
}

// NotSuperseded leaves out rows that a later row replaces.
func NotSuperseded(rows []*Observation) []*Observation {
	replaced := map[string]bool{}
	for _, o := range rows {
		if o.Supersedes != "" {
			replaced[o.Supersedes] = true
		}
	}
	return without(rows, replaced)
}

// Repeated are the ids of rows that replace a survey value and give the same again, within what a tape can tell. A row
// that brings a new note to the very same value corrects the entry; nobody has measured again.
func Repeated(rows []*Observation) map[string]bool {
	byID := map[string]*Observation{}
	for _, o := range rows {
		byID[o.ID] = o
	}
	result := map[string]bool{}
	for _, o := range rows {
		old := byID[o.Supersedes]
		if old != nil && !(o.Note != "" && o.Note != old.Note && slices.Equal(o.Value, old.Value)) && old.Provenance() == Survey && o.Provenance() == Survey && len(o.Value) == 1 && len(old.Value) == 1 &&
			(o.subject() == old.subject() || o.Kind == Distance && o.reversed().subject() == old.subject()) && math.Abs(o.Value[0]-old.Value[0]) <= max(5, 2*math.Hypot(o.Sigma, old.Sigma)) {
			result[o.ID] = true
		}
	}
	return result
}

func without(rows []*Observation, ids map[string]bool) []*Observation {
	result := make([]*Observation, 0, len(rows))
	for _, o := range rows {
		if !ids[o.ID] {
			result = append(result, o)
		}
	}
	return result
}

// CompareIssue orders by the date of the drawing, then by its revision.
func CompareIssue(a, b *Observation) int {
	return cmp.Or(cmp.Compare(a.Issued, b.Issued), cmp.Compare(a.Revision, b.Revision))
}

// OlderRevisions returns the rows of drawings that were issued again later.
func OlderRevisions(rows []*Observation) []*Observation {
	latest := map[string]*Observation{}
	for _, o := range rows {
		if o.Drawing != "" && (latest[o.Drawing] == nil || CompareIssue(o, latest[o.Drawing]) > 0) {
			latest[o.Drawing] = o
		}
	}
	var result []*Observation
	for _, o := range rows {
		if o.Drawing != "" && CompareIssue(o, latest[o.Drawing]) < 0 {
			result = append(result, o)
		}
	}
	return result
}

// Competing are two drawing rows about the same thing.
type Competing struct {
	Older, Newer *Observation
	Decided      bool // false when both drawings were issued on the same day
}

// Compete says whether one of two rows counts: the one of the later drawing, or on the same sheet of the later revision.
func Compete(older, newer *Observation) Competing {
	decided := older.Issued < newer.Issued
	if older.Drawing == newer.Drawing {
		decided = CompareIssue(older, newer) < 0
	}
	return Competing{older, newer, decided}
}

// SameValue finds drawing rows that compete, each with the newest one. A thickness is said at a corner, but it is about
// the wall: a newer revision of the same drawing replaces it also when the corners got other names there.
func SameValue(rows []*Observation) []Competing {
	groups := map[string][]*Observation{}
	var order []string
	for _, o := range rows {
		if o.Drawing == "" || o.Kind == Note || o.Kind == Photo || o.Kind == Skip {
			continue
		}
		key := o.subject()
		if groups[key] == nil {
			order = append(order, key)
		}
		groups[key] = append(groups[key], o)
	}
	type sheetWall struct{ drawing, wall string }
	thickness := map[sheetWall]*Observation{} // of the newest revision
	for _, o := range rows {
		if at := (sheetWall{o.Drawing, o.Wall}); o.Kind == Thickness && o.Drawing != "" && (thickness[at] == nil || CompareIssue(o, thickness[at]) > 0) {
			thickness[at] = o
		}
	}
	var result []Competing
	for _, key := range order {
		newest := groups[key][0]
		for _, o := range groups[key] {
			if CompareIssue(o, newest) > 0 {
				newest = o
			}
		}
		for _, o := range groups[key] {
			if o == newest {
				continue
			}
			result = append(result, Compete(o, newest))
		}
		if last := thickness[sheetWall{newest.Drawing, newest.Wall}]; newest.Kind == Thickness && CompareIssue(newest, last) < 0 {
			result = append(result, Compete(newest, last))
		}
	}
	return result
}

// subject is what a row says something about.
func (o *Observation) subject() string {
	label := ""
	if o.Kind == Chain {
		label = o.Label
	}
	return fmt.Sprintf("%q", []string{
		string(o.Kind), o.From, o.To, o.At, o.Wall, o.Target.ID, o.Target.Room, o.Target.Wall, o.Target.Surface,
		o.Param, o.Relation, o.Axis, label, strings.Join(o.Points, " "), strings.Join(o.Chord, " "),
	})
}

// SameThing says whether two rows give a value for the same thing, a distance or a height also from the other end. The
// thickness of the raw wall is something else than that of the finished one.
func (o *Observation) SameThing(x *Observation) bool {
	return o.Kind == x.Kind && (o.subject() == x.subject() || (o.Kind == Distance || o.Kind == LevelTransfer) && o.reversed().subject() == x.subject()) &&
		(o.Kind != Thickness || o.Reference == x.Reference)
}

// reversed is the same distance or height, measured from the other end; the value of a height keeps its sign.
func (o *Observation) reversed() *Observation {
	r := *o
	r.From, r.To = o.To, o.From
	return &r
}

// Mentioned returns the ids of the objects a row speaks of.
func (o *Observation) Mentioned() []string {
	target, _, _ := strings.Cut(o.Target.ID, "/")
	var result []string
	for _, list := range [][]string{{o.From, o.To, o.At, o.Wall, target, o.Target.Room, o.Target.Wall}, o.Points, o.Chord} {
		for _, id := range list {
			if id != "" {
				result = append(result, id)
			}
		}
	}
	return result
}

// Counts is the one of several values that stands for all where a mean would be a number nobody has measured: a measured
// one before one from a plan, that before a guess, and of equals the last.
func Counts(rows []*Observation) *Observation {
	var best *Observation
	for _, o := range rows {
		if best == nil || slices.Index(provenances[:], o.Provenance()) <= slices.Index(provenances[:], best.Provenance()) {
			best = o
		}
	}
	return best
}
