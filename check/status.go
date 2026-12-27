package check

import (
	"cmp"
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/advice"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/survey"
)

// Missing is a measurement that would help.
type Missing struct {
	Kind     observation.Kind `json:"kind"`
	From     string           `json:"from"`
	To       string           `json:"to"`
	Expected *float64         `json:"expected,omitempty"`
}

// RoomStatus says how well a room is known.
type RoomStatus struct {
	ID           string                 `json:"id"`
	Name         *string                `json:"name"`
	Determined   bool                   `json:"determined"`
	Provenance   observation.Provenance `json:"provenance"`
	Area         *float64               `json:"area"`
	AreaSigma    *float64               `json:"area_sigma"`
	AssumedLevel bool                   `json:"assumed_level"`
	Missing      []Missing              `json:"missing"`
}

// Progress says how far a survey is and what helps most next.
type Progress struct {
	Rooms                 []RoomStatus     `json:"rooms"` // the least certain first
	Assumptions           int              `json:"assumptions"`
	OverriddenAssumptions []string         `json:"overridden_assumptions"`
	OpenFindings          []string         `json:"open_findings"`
	Questions             []string         `json:"questions"`
	Measurements          int              `json:"measurements"`
	Quality               geometry.Quality `json:"quality"`
	NextMeasures          []advice.Measure `json:"next_measures"`
	Next                  string           `json:"-"` // one sensible next step
}

// Survey computes the progress from a fresh result; whether the stored geometry is up to date does not matter.
//
// measures are those that advice.Next recommends.
func Survey(b *building.Building, r *geometry.Result, found []Finding, measures []advice.Measure) Progress {
	found = slices.DeleteFunc(slices.Clone(found), func(f Finding) bool { return f.Rule == StaleGeometry })
	p := Progress{
		OverriddenAssumptions: r.Report.OverriddenAssumptions, Quality: r.Report.Quality, NextMeasures: measures,
	}
	drawn := map[string]*geometry.Room{}
	for _, room := range r.Geometry.Rooms {
		drawn[room.ID] = room
	}
	measured := measuredSides(b)
	for _, s := range b.Storeys {
		for _, room := range s.Rooms {
			p.Rooms = append(p.Rooms, roomStatus(b, room, drawn[room.ID], measured))
		}
	}
	slices.SortStableFunc(p.Rooms, compareNeed)
	for _, o := range b.Rows() {
		if o.Provenance() == observation.Assumed {
			p.Assumptions++
		} else {
			p.Measurements++
		}
	}
	for _, f := range found {
		if f.open() {
			p.OpenFindings = append(p.OpenFindings, f.ID)
		}
		if f.Class == Question {
			p.Questions = append(p.Questions, f.Message)
		}
	}
	texts := survey.TextsFor(b.Config.Locale)
	p.Next = NextStep(found, texts)
	if Contradicts(found) {
		return p
	}
	if len(measures) > 0 {
		p.Next = texts.Get("next_measure", "what", measures[0].What)
		return p
	}
	if i := slices.IndexFunc(p.Rooms, func(r RoomStatus) bool { return len(r.Missing) > 0 && !r.Determined }); i >= 0 {
		room := p.Rooms[i]
		name := room.ID
		if room.Name != nil {
			name = *room.Name
		}
		m := room.Missing[0]
		p.Next = texts.Get("next_measure", "what", texts.Get("value_between",
			"value", texts.Get("value_"+string(m.Kind)), "from", m.From, "to", m.To, "place", name))
	}
	return p
}

// compareNeed puts the room first that needs measurements most.
func compareNeed(x, y RoomStatus) int {
	rank := func(r RoomStatus) (rank int, sigma float64) {
		if r.Determined {
			rank += 2
		}
		if r.Provenance == observation.Survey {
			rank++
		}
		if r.AreaSigma != nil {
			sigma = *r.AreaSigma
		}
		return rank, sigma
	}
	rankX, sigmaX := rank(x)
	rankY, sigmaY := rank(y)
	return cmp.Or(cmp.Compare(rankX, rankY), cmp.Compare(sigmaY, sigmaX), cmp.Compare(x.ID, y.ID))
}

func (f Finding) open() bool { return f.Status == Open && f.Severity != Notice }

// Contradicts reports whether there is a contradiction, for which a program should fail.
func Contradicts(found []Finding) bool {
	return slices.ContainsFunc(found, func(f Finding) bool { return f.Severity == Error })
}

// NextStep names what to do about the most serious open finding.
func NextStep(found []Finding, texts survey.Texts) string {
	i := slices.IndexFunc(found, Finding.open)
	if i < 0 {
		return texts.Get("next_nothing")
	}
	switch f := found[i]; {
	case f.Rule == StaleGeometry:
		return "nosquare derive"
	case f.Class == Contradiction:
		return texts.Get("next_resolve", "id", f.ID)
	case f.Rule == "roof_through_storey":
		return texts.Get("next_roof", "id", f.ID)
	case f.Class == Recheck:
		return texts.Get("next_recheck", "id", f.ID)
	case f.Class == Undetermined:
		return texts.Get("next_undetermined", "id", f.ID)
	default:
		return texts.Get("next_confirm", "id", f.ID)
	}
}

type side [2]string

func between(p, q string) side { return side{min(p, q), max(p, q)} }

func measuredSides(b *building.Building) map[side]bool {
	result := map[side]bool{}
	for _, o := range b.Observations {
		if o.Kind == observation.Distance && o.Provenance() == observation.Survey {
			result[between(o.From, o.To)] = true
		}
	}
	return result
}

// roomStatus describes a room; drawn is nil when it could not be derived.
func roomStatus(b *building.Building, r *building.Room, drawn *geometry.Room, measured map[side]bool) RoomStatus {
	result := RoomStatus{ID: r.ID, Name: r.Name, Provenance: observation.Assumed}
	at := map[string]geometry.Point2{}
	if drawn != nil {
		result.Determined, result.Provenance = drawn.Determined, drawn.Provenance
		result.Area, result.AreaSigma = drawn.Area.Value, drawn.Area.Sigma
		result.AssumedLevel = len(drawn.Floor.Assumptions) > 0
		for i, p := range drawn.Points {
			at[p] = drawn.Polygon[i]
		}
	}
	want := func(p, q string) {
		if measured[between(p, q)] {
			return
		}
		m := Missing{Kind: observation.Distance, From: p, To: q}
		if drawn != nil {
			expected := math.RoundToEven(plane.Dist(at[p], at[q]))
			m.Expected = &expected
		}
		result.Missing = append(result.Missing, m)
	}
	ring := slices.DeleteFunc(slices.Clone(r.Boundary), func(p string) bool { return len(b.Point(p).On) > 0 })
	for i, p := range ring {
		want(p, ring[(i+1)%len(ring)])
	}
	for i := 2; i < len(ring)-1; i++ {
		want(ring[0], ring[i])
	}
	if len(ring) == 4 {
		want(ring[1], ring[3])
	}
	return result
}
