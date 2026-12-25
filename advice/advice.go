// Package advice says which measurements would improve a survey most.
package advice

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/solve"
	"github.com/layer87-labs/nosquare/survey"
)

// worthIt is in mm on average over the building: once all is good enough for a drawing, less is not worth a walk.
const worthIt = 0.05

// Measure is a value worth measuring.
type Measure struct {
	Key   string   `json:"key"` // of the item in the catalogue and on the sheet
	What  string   `json:"what"`
	Label string   `json:"label"`
	Gain  *float64 `json:"gain_mm"` // drop in mean position uncertainty; nil for heights and unplaced rooms
}

// Next returns the measurements that help most, best first, described in the language of the building. Blocked and finished ones are left out.
func Next(ctx context.Context, b *building.Building, r *geometry.Result, count int) ([]Measure, error) {
	catalogue, err := survey.NewCatalogue(ctx, b, survey.FactsFrom(b, r))
	if err != nil {
		return nil, err
	}
	a := &advisor{b: b, r: r, c: catalogue, texts: survey.TextsFor(b.Config.Locale)}
	var items []choice
	if unplaced := a.unplaced(); len(unplaced) > 0 { // nothing to calculate with yet
		items = unplaced
	} else {
		items = a.ranked(count)
		if len(items) == 0 {
			items = a.left()
		}
	}
	result := []Measure{}
	for _, i := range items[:min(count, len(items))] {
		result = append(result, Measure{i.Key, a.describe(i.Item), i.Label, i.gain})
	}
	return result, nil
}

type advisor struct {
	b *building.Building
	r *geometry.Result
	c *survey.Catalogue

	texts  survey.Texts
	placed map[string][2]float64
}

type choice struct {
	*survey.Item
	gain *float64
}

func (a *advisor) unplaced() []choice {
	var result []choice
	for _, room := range a.c.Rooms() {
		if a.r.Report.Quality.Rooms[room.ID].Sigma != nil {
			continue
		}
		for _, i := range room.Items {
			if i.Group == "side" && open(i) {
				result = append(result, choice{Item: i})
			}
		}
	}
	return result
}

func (a *advisor) ranked(count int) []choice {
	rough, finished := false, true
	for _, s := range a.r.Report.Quality.Storeys {
		rough, finished = rough || s.Grade == solve.Sketch, finished && s.Grade == solve.Drawing
	}
	heights := a.heights()
	var result []choice
	if !rough {
		result = heights
	}
	edges := geometry.OpeningOf(a.b)
	for _, extra := range []bool{false, true} { // lengths outside the house only when nothing inside is left
		var templates []*observation.Observation
		for _, i := range a.c.Order {
			if open(i) && !a.said(i) && (i.Priority > 2) == extra {
				t := i.Template
				t.ID = i.Key
				templates = append(templates, &t)
			}
		}
		if len(result) >= count {
			break
		}
		for _, n := range a.r.Plan.RankNext(geometry.Planned(a.b, templates), count-len(result), edges) {
			if n.Gain >= worthIt || !finished {
				gain := plane.R1(n.Gain)
				result = append(result, choice{a.c.Items[n.ID], &gain})
			}
		}
	}
	if rough {
		result = append(result, heights...)
	}
	return result
}

// left is what is still open where nothing was found that helps by the numbers, while a storey is not yet good enough
// for a drawing: ceiling heights first, then whatever the sheet has not been told.
func (a *advisor) left() []choice {
	finished := true
	for _, s := range a.r.Report.Quality.Storeys {
		finished = finished && s.Grade == solve.Drawing
	}
	if finished {
		return nil
	}
	result := a.heights()
	for _, i := range a.c.Order {
		if item := a.c.Items[i.Key]; open(item) && !a.said(item) && !item.ForShutter() { // a shutter makes no room more certain
			result = append(result, choice{Item: item})
		}
	}
	return result
}

func open(i *survey.Item) bool { return !i.IsMeasured() && len(i.Blocked) == 0 }

// said reports whether somebody measured the distance for another reason.
func (a *advisor) said(i *survey.Item) bool {
	t := i.Template
	return t.Kind == observation.Distance && slices.ContainsFunc(a.b.Observations, func(o *observation.Observation) bool {
		return o.Kind == observation.Distance && o.Provenance() == observation.Survey &&
			(o.From == t.From && o.To == t.To || o.From == t.To && o.To == t.From)
	})
}

// heights are one per room whose ceiling nobody has given.
func (a *advisor) heights() []choice {
	known := map[string]bool{}
	for _, r := range a.r.Geometry.Rooms {
		known[r.ID] = r.ClearHeight.Determined
	}
	var result []choice
	for _, room := range a.c.Rooms() {
		at := slices.IndexFunc(room.Items, func(i *survey.Item) bool { return i.Group == "height" && len(i.Blocked) == 0 })
		if !known[room.ID] && at >= 0 && !room.Items[at].IsMeasured() {
			result = append(result, choice{Item: room.Items[at]})
		}
	}
	return result
}

func (a *advisor) describe(i *survey.Item) string {
	t, value := i.Template, a.texts.Get("value_"+string(i.Template.Kind))
	if t.From != "" {
		return a.texts.Get("value_between", "value", value, "from", t.From, "to", t.To, "place", a.where(i))
	}
	return a.texts.Get("value_at", "value", value, "at", t.At, "place", a.where(i))
}

func (a *advisor) where(i *survey.Item) string {
	names := map[string]string{}
	for _, r := range a.c.Rooms() {
		names[r.ID] = r.Name
	}
	if i.Room != "" {
		return names[i.Room]
	}
	for _, s := range a.c.Storeys {
		for _, o := range s.Openings {
			if o.ID != i.Opening {
				continue
			}
			var rooms []string
			for _, r := range o.Rooms {
				rooms = append(rooms, names[r])
			}
			kind := "type_door"
			if strings.Contains(o.Type, "window") {
				kind = "type_window"
			}
			return a.texts.Get("opening_place",
				"type", a.texts.Get(kind), "number", strconv.Itoa(o.Number), "rooms", strings.Join(rooms, " / "))
		}
	}
	return i.Label
}
