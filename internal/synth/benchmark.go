package synth

import (
	"context"
	"fmt"
	"math"
	"runtime"
	"slices"
	"sync"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/solve"

	"github.com/layer87-labs/nosquare/building"
)

// Condition of the house and of the reading.
type Condition struct {
	Plan      bool    // an architect's drawing gives approximate corners
	Furniture bool    //
	Bulge     float64 // mm, 1 sigma: opening edges off the straight wall
	Scatter   float64 // real scatter of the readings as a multiple of the assumed one
}

// Conditions by name.
var Conditions = map[string]Condition{
	"empty":             {Bulge: usualBulge, Scatter: 1},
	"lived-in":          {Plan: true, Furniture: true, Bulge: 5, Scatter: 1},
	"lived-in-bulge-10": {Plan: true, Furniture: true, Bulge: 10, Scatter: 1},
	"bulge-5":           {Bulge: 5, Scatter: 1},
	"bulge-10":          {Bulge: 10, Scatter: 1},
	"scatter-1.5":       {Bulge: usualBulge, Scatter: 1.5},
}

func solved(ctx context.Context, b *building.Building) (*solve.Solution, error) {
	problem, skipped := geometry.PlanProblem(b)
	if len(skipped) > 0 {
		return nil, fmt.Errorf("measurements were skipped: %v", skipped)
	}
	return solve.Robust{}.Solve(ctx, problem)
}

// Quality of a room or storey against the truth.
type Quality struct {
	Errors []float64 // of every corner after the best shift and rotation
	Sigma  float64   // predicted for the least certain distance between two corners
	Worst  float64   // distance between two corners, in reality
	Grade  string
}

func quality(s *solve.Solution, h *House, corners []string, drawing float64) Quality {
	ids := make([]string, len(corners))
	found, truth := make([]point, len(corners)), make([]point, len(corners))
	for i, p := range corners {
		ids[i] = "p-" + p
		found[i], truth[i] = s.XY[ids[i]], h.truth[p]
	}
	q := Quality{Errors: afterFit(found, truth)}
	placed := false
	q.Sigma, placed = s.Spread(ids)
	q.Grade = solve.Grade(q.Sigma, placed, drawing)
	for i := range found {
		for j := range i {
			q.Worst = max(q.Worst, math.Abs(plane.Dist(found[i], found[j])-plane.Dist(truth[i], truth[j])))
		}
	}
	return q
}

func afterFit(found, truth []point) []float64 {
	var a, b point
	share := 1 / float64(len(found))
	for i := range found {
		a, b = a.Add(share, found[i]), b.Add(share, truth[i])
	}
	sin, cos := 0.0, 0.0
	for i := range found {
		p, q := found[i].Sub(a), truth[i].Sub(b)
		sin, cos = sin+p.Cross(q), cos+p.Dot(q)
	}
	sin, cos = math.Sincos(math.Atan2(sin, cos))
	result := make([]float64, len(found))
	for i := range found {
		p := found[i].Sub(a)
		result[i] = plane.Dist(point{cos*p[0] - sin*p[1], sin*p[0] + cos*p[1]}, truth[i].Sub(b))
	}
	return result
}

// Mistake is one wrong value and what became of it.
type Mistake struct {
	Kind, Group string
	Noticed     bool // there is a contradiction
	Named       bool // it is among the suspects of a conflict
	Among       int  // with how many suspects
	First       bool // it is the one to measure again first
	Top3        bool
	Guess       Guess
}

// Result of one house.
type Result struct {
	Measurements int
	Rooms        []Quality
	Storey       Quality
	Alarms       []string // strength of every conflict in a survey without wrong values
	Mistakes     []Mistake
}

// Run surveys and solves one house, then once more for each of a number of wrong values, one at a time.
func Run(ctx context.Context, profile, condition string, seed uint64, mistakes int) (*Result, error) {
	p, known := Profiles[profile]
	c, knownCondition := Conditions[condition]
	if !known || !knownCondition {
		return nil, fmt.Errorf("no profile %q or condition %q", profile, condition)
	}
	h := NewHouse(seed, c.Bulge, false)
	var plan *House
	if c.Plan {
		plan = NewHouse(seed, 0, true)
	}
	b, err := h.Building(ctx, plan)
	if err != nil {
		return nil, err
	}
	random := newSource(seed, 2)
	values := h.take(p)
	if c.Furniture {
		values = furnished(values, random)
	}
	values = noisy(values, random, c.Scatter)
	s, err := solved(ctx, observed(b, values))
	if err != nil {
		return nil, err
	}
	result := &Result{Storey: quality(s, h, h.corners(), solve.DrawingStorey)}
	for _, r := range h.rooms {
		result.Rooms = append(result.Rooms, quality(s, h, r.ring, solve.DrawingRoom))
	}
	for _, k := range s.Conflicts {
		result.Alarms = append(result.Alarms, k.Strength)
	}
	var measured []int
	for i, v := range values {
		if v.Kind != observation.Note {
			result.Measurements++
		}
		if v.Kind == observation.Distance || v.Kind == observation.Thickness {
			measured = append(measured, i)
		}
	}
	for k := range mistakes {
		kind := Mistakes[k%len(Mistakes)]
		for range 100 {
			i := measured[random.IntN(len(measured))]
			number, ok := h.mistaken(values[i], kind, random)
			if !ok {
				continue
			}
			broken := slices.Clone(values)
			broken[i] = values[i].with(number)
			s, err := solved(ctx, observed(b, broken))
			if err != nil {
				return nil, fmt.Errorf("%s in %s: %w", kind, values[i].ID, err)
			}
			m := became(s, values[i].ID)
			m.Kind, m.Group = kind, values[i].group
			result.Mistakes = append(result.Mistakes, m)
			break
		}
	}
	return result, nil
}

func became(s *solve.Solution, guilty string) Mistake {
	m := Mistake{Guess: guessed(s, guilty)}
	isGuilty := func(x solve.Suspect) bool { return x.ID == guilty }
	for _, c := range s.Conflicts {
		m.Noticed = m.Noticed || c.Strength == solve.Contradiction
		if !m.Named && slices.ContainsFunc(c.Suspects, isGuilty) {
			m.Named, m.Among, m.First = true, len(c.Suspects), isGuilty(c.Suspects[c.First()])
		}
		ranked := slices.Concat(c.Suspects, c.Others)
		m.Top3 = m.Top3 || slices.ContainsFunc(ranked[:min(3, len(ranked))], isGuilty)
	}
	return m
}

// Each runs a job per seed, as many at a time as there are processors, and keeps the order.
func Each[T any](ctx context.Context, first, count int, job func(context.Context, uint64) (T, error)) ([]T, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	results, seeds := make([]T, count), make(chan int)
	var group sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		group.Go(func() {
			for i := range seeds {
				r, err := job(ctx, uint64(first+i))
				if err != nil {
					cancel(fmt.Errorf("seed %d: %w", first+i, err))
					continue
				}
				results[i] = r
			}
		})
	}
	for i := range count {
		seeds <- i
	}
	close(seeds)
	group.Wait()
	return results, context.Cause(ctx)
}

// Accuracy of rooms or of storeys: corner errors in mm, shares in percent.
type Accuracy struct {
	RMS     float64 `json:"rms"`
	P95     float64 `json:"p95"`
	Drawing float64 `json:"drawing"`
	View    float64 `json:"view"`
	Sketch  float64 `json:"sketch"`
}

// Summary of many houses. Shares are in percent; nil when there is nothing to count.
type Summary struct {
	Houses       int      `json:"houses"`
	Measurements int      `json:"measurements"`
	Room         Accuracy `json:"room"`
	Storey       Accuracy `json:"storey"`
	// was the promise kept: worst distance between two corners at most two times the limit of the grade
	DrawingWasTrue *float64        `json:"drawing_was_true"`
	ViewWasTrue    *float64        `json:"view_was_true"`
	Within2Sigma   *float64        `json:"worst_distance_within_2_sigma"`
	FalseAlarms    float64         `json:"false_contradictions_per_100"`
	FalseRechecks  float64         `json:"false_rechecks_per_100"`
	Mistakes       *MistakeSummary `json:"mistakes,omitempty"`
}

// MistakeSummary says what became of the wrong values.
type MistakeSummary struct {
	Count   int      `json:"count"`
	Noticed *float64 `json:"noticed"`
	Named   *float64 `json:"named"`
	First   *float64 `json:"named_first"`
	Top3    *float64 `json:"top3"`
	Among   float64  `json:"suspects_named_together"`
}

func tenth(x float64) float64 { return plane.Round(x, 1) }

type share struct{ yes, all int }

func (s *share) count(yes bool) {
	s.all++
	if yes {
		s.yes++
	}
}

func (s *share) percent() *float64 {
	if s.all == 0 {
		return nil
	}
	p := tenth(100 * float64(s.yes) / float64(s.all))
	return &p
}

func accuracy(parts []Quality) Accuracy {
	var errors []float64
	grades := map[string]float64{}
	for _, q := range parts {
		errors = append(errors, q.Errors...)
		grades[q.Grade] += 100 / float64(len(parts))
	}
	slices.Sort(errors)
	at := 0.95 * float64(len(errors)-1)
	low := int(at)
	p95 := errors[low] + (at-float64(low))*(errors[min(low+1, len(errors)-1)]-errors[low])
	return Accuracy{
		tenth(RMS(errors)), tenth(p95), tenth(grades[solve.Drawing]), tenth(grades[solve.View]), tenth(grades[solve.Sketch]),
	}
}

// RMS is the root of the mean square.
func RMS(errors []float64) float64 {
	sum := 0.0
	for _, e := range errors {
		sum += e * e
	}
	return math.Sqrt(sum / float64(len(errors)))
}

// Summarise counts over at least one house.
func Summarise(houses []*Result) Summary {
	var rooms, storeys []Quality
	var drawing, view, within, noticed, named, top3, first share
	measured, among := 0, 0
	alarms := map[string]int{}
	judge := func(q Quality, limit float64) {
		within.count(q.Worst <= 2*q.Sigma)
		switch q.Grade {
		case solve.Drawing:
			drawing.count(q.Worst <= 2*limit)
		case solve.View:
			view.count(q.Worst <= 2*solve.ViewLimit)
		}
	}
	for _, h := range houses {
		rooms, storeys, measured = append(rooms, h.Rooms...), append(storeys, h.Storey), measured+h.Measurements
		for _, q := range h.Rooms {
			judge(q, solve.DrawingRoom)
		}
		judge(h.Storey, solve.DrawingStorey)
		for _, a := range h.Alarms {
			alarms[a]++
		}
		for _, m := range h.Mistakes {
			noticed.count(m.Noticed)
			named.count(m.Named)
			first.count(m.First)
			top3.count(m.Top3)
			among += m.Among
		}
	}
	per100 := func(n int) float64 { return plane.Round(100*float64(n)/float64(measured), 2) }
	result := Summary{
		Houses: len(houses), Measurements: int(math.Round(float64(measured) / float64(len(houses)))),
		Room: accuracy(rooms), Storey: accuracy(storeys),
		DrawingWasTrue: drawing.percent(), ViewWasTrue: view.percent(), Within2Sigma: within.percent(),
		FalseAlarms: per100(alarms[solve.Contradiction]), FalseRechecks: per100(alarms[solve.Recheck]),
	}
	if named.all > 0 {
		result.Mistakes = &MistakeSummary{
			Count: named.all, Noticed: noticed.percent(), Named: named.percent(), First: first.percent(), Top3: top3.percent(),
			Among: tenth(float64(among) / float64(max(named.yes, 1))),
		}
	}
	return result
}

// batch: a layperson takes a few values, then asks again.
const batch = 10

// Follow starts from the sides of the rooms, adds values in the order the tool names them or in random order, and
// returns the storey error (RMS) at the start and after every ten values.
func Follow(ctx context.Context, seed uint64, advised bool, most int) ([]float64, error) {
	h := NewHouse(seed, 5, false)
	b, err := h.Building(ctx, NewHouse(seed, 0, true))
	if err != nil {
		return nil, err
	}
	random := newSource(seed, 5)
	var done, left []value
	for _, v := range noisy(h.take(Profiles["full"]), random, 1) {
		if v.group == "side" {
			done = append(done, v)
		} else {
			left = append(left, v)
		}
	}
	edges := geometry.OpeningOf(b)
	var errors []float64
	for count := 0; ; count += batch {
		now := observed(b, done)
		s, err := solved(ctx, now)
		if err != nil {
			return nil, err
		}
		errors = append(errors, RMS(quality(s, h, h.corners(), solve.DrawingStorey).Errors))
		if count >= most {
			return errors, nil
		}
		next := map[string]bool{}
		if advised {
			templates := make([]*observation.Observation, len(left))
			for i := range left {
				templates[i] = &left[i].Observation
			}
			for _, a := range s.RankNext(geometry.Planned(now, templates), batch, edges) {
				next[a.ID] = true
			}
		} else {
			for _, i := range random.Perm(len(left))[:min(batch, len(left))] {
				next[left[i].ID] = true
			}
		}
		var rest []value
		for _, v := range left {
			if next[v.ID] {
				done = append(done, v)
			} else {
				rest = append(rest, v)
			}
		}
		left = rest
	}
}
