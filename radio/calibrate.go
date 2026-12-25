package radio

import (
	"context"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/fault"
)

// How measured values correct the estimate. All of it is on purpose simple enough to be followed by hand.
const (
	fewest      = 3      // measured values, before any of them changes a number
	mostOffset  = 10.0   // dB by which clear sight may make a device stronger; there is no limit for weaker
	mostChange  = 10.0   // dB by which an entered loss may get smaller; there is no limit of this kind for larger
	mostLoss    = 60.0   // dB of a wall
	oneSpot     = 1000.0 // mm: values read closer together than this count as one
	clearlyLess = 3.0    // dB: when typically this much less arrives than the map shows, that is said
	clearlyMore = 10.0   // dB: from here on a wall is named
	fitsWell    = 5.0    // dB: a value this close to the estimate speaks for all walls on its way
	mostLeftOut = 150    // measured values up to which each place is foretold from all others
	parts       = 30     // of the places, for more values: each part is foretold from the others
)

// Measured is a signal somebody has read off at a place.
type Measured struct {
	ID, Device string
	X, Y       float64
	Height     float64 // mm above the floor
	Signal     float64 // dBm
}

// Fit is what the measured values say about a group of walls.
type Fit struct {
	Group    string
	Entered  *float64
	Loss     float64 // dB, the median
	Values   int     // places at which it was measured
	Barriers int
	AtLimit  bool // the measured values ask for more than a correction may do
}

// Odd is a way on which clearly more is lost than expected.
type Odd struct {
	Barriers []string // one of them takes it; none: the way is free, so the device or its data is the cause
	Extra    float64  // dB, the median
	Values   int      // places
}

// Compared is one measured value beside the estimate.
type Compared struct {
	ID       string
	Expected *float64 // dBm from what was entered; nil when something on the way is unknown
	Adjusted *float64 // dBm after the correction
	Problem  string   // why it takes no part: device or silent
}

// Calibration is the correction from measured values. It changes nothing that somebody has entered.
type Calibration struct {
	// Offsets are dB by device, for each one from which something was measured; 0 with too little in clear sight.
	Offsets map[string]float64
	Rest    float64 // for all other devices; never above zero
	Fits    []Fit
	Odd     []Odd
	Values  []Compared
	// Differences between measured and estimated in dB, the typical and the largest: from what was entered, and with
	// the correction where each value was foretold from those at all other places.
	Before, After         *float64
	MostBefore, MostAfter *float64
	// Dropped: a correction was found, but at places it does not know it is further off than the estimate without it. It is
	// not applied; After and MostAfter say how far off it would be.
	Dropped bool
	// Less is how much less than the map shows typically arrives, when that is clearly so.
	Less float64
}

// Changed says whether the measured values change the map.
func (c *Calibration) Changed() bool {
	for _, v := range c.Offsets {
		if v != 0 {
			return true
		}
	}
	return len(c.Fits) > 0 || c.Rest != 0
}

// Correct puts the correction into a question. What was entered for a single wall stays. Losses that got smaller hold
// for the devices that were measured, so that no other device and none that is only planned looks better for it.
func (c *Calibration) Correct(q Question) Question {
	losses, careful := maps.Clone(q.Losses), maps.Clone(q.Losses)
	if losses == nil {
		losses, careful = map[string]float64{}, map[string]float64{}
	}
	for _, f := range c.Fits {
		losses[f.Group], careful[f.Group] = f.Loss, f.Loss
		if f.Entered != nil {
			careful[f.Group] = max(f.Loss, *f.Entered)
		}
	}
	q.Losses, q.Careful, q.Offsets, q.Rest = losses, careful, c.Offsets, c.Rest
	return q
}

type sample struct {
	index  int
	device string
	spot   int // the same for values read at one place
	signal float64
	free   float64
	ids    []int
	groups map[string]int
	own    float64 // of barriers with a loss of their own
	place  Place
}

func median(values []float64) float64 {
	s := slices.Clone(values)
	slices.Sort(s)
	n := len(s)
	if n%2 == 1 {
		return tenth(s[n/2])
	}
	return tenth((s[n/2-1] + s[n/2]) / 2)
}

// apart counts places: many values read at one place are still one.
func apart(samples []*sample) int {
	seen := map[int]bool{}
	for _, s := range samples {
		seen[s.spot] = true
	}
	return len(seen)
}

// typical is the median over places, each with the median of what was read there, so that reading one place often does
// not make it count more.
func typical(samples []*sample, values []float64) float64 {
	at := map[int][]float64{}
	for i, s := range samples {
		at[s.spot] = append(at[s.spot], values[i])
	}
	each := make([]float64, 0, len(at))
	for _, v := range at {
		each = append(each, median(v))
	}
	return median(each)
}

func largest(values []float64) *float64 {
	v := 0.0
	for _, x := range values {
		v = max(v, tenth(math.Abs(x)))
	}
	return &v
}

// Calibrate compares measured values with the estimate from the entered losses and corrects it.
func (l *Level) Calibrate(ctx context.Context, q Question, measured []Measured) (*Calibration, error) {
	if err := l.check(&q); err != nil {
		return nil, err
	}
	if len(measured) > MaxMeasured {
		return nil, fault.New(fault.Limit, l.ID, "more than %d measured values", MaxMeasured)
	}
	l.prepare()
	c := &Calibration{Values: make([]Compared, len(measured))}
	q.Offsets, q.Rest, q.Careful = nil, 0, nil
	members := map[string]int{}
	for i := range l.Barriers {
		if _, own := q.Losses[l.Barriers[i].ID]; !own {
			members[l.Barriers[i].Group]++
		}
	}
	var samples []*sample
	var spots []Place
	for i, m := range measured {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		c.Values[i].ID = m.ID
		d := slices.IndexFunc(l.Devices, func(d Device) bool { return d.ID == m.Device })
		if d < 0 {
			c.Values[i].Problem = "device"
			continue
		}
		if _, ok := l.Devices[d].Radiated[q.Band.ID]; !ok {
			c.Values[i].Problem = "silent"
			continue
		}
		w := l.way(&q, d, on(m.X, m.Y, l.Floor+m.Height), l.all())
		s := &sample{index: i, device: m.Device, signal: m.Signal, free: w.Free, ids: w.Barriers, groups: map[string]int{}, place: Place{m.X, m.Y, m.Height}}
		s.spot = slices.IndexFunc(spots, func(p Place) bool { return distance(p, s.place) < oneSpot })
		if s.spot < 0 {
			s.spot, spots = len(spots), append(spots, s.place)
		}
		for _, b := range w.Barriers {
			if v, ok := q.Losses[l.Barriers[b].ID]; ok {
				s.own += v
			} else {
				s.groups[l.Barriers[b].Group]++
			}
		}
		samples = append(samples, s)
		if len(w.Unknown) == 0 {
			v := w.Signal
			c.Values[i].Expected = &v
		}
	}
	var compared []*sample
	var before []float64
	for _, s := range samples {
		if v := c.Values[s.index].Expected; v != nil {
			compared, before = append(compared, s), append(before, math.Abs(tenth(*v-s.signal)))
		}
	}
	if len(before) > 0 {
		v := typical(compared, before)
		c.Before, c.MostBefore = &v, largest(before)
	}
	c.Offsets, c.Rest, c.Fits = l.fit(samples, q.Losses, members)
	if c.Changed() {
		if err := l.prove(ctx, c, q, samples, members); err != nil {
			return nil, err
		}
	}
	corrected := c.Correct(q)
	extra := map[*sample]float64{}
	var known []*sample
	var less []float64
	for _, s := range samples {
		if v, ok := s.foretold(corrected); ok {
			c.Values[s.index].Adjusted = &v
			extra[s] = tenth(v - s.signal)
			known, less = append(known, s), append(less, extra[s])
		}
	}
	if len(known) > 0 {
		if v := typical(known, less); v >= clearlyLess {
			c.Less = v
		}
	}
	c.Odd = l.odd(samples, extra)
	return c, nil
}

// prove foretells the values of each place from those at the others. When that is further off than without a correction,
// the correction is taken back. Compared are only values for which both can be said.
func (l *Level) prove(ctx context.Context, c *Calibration, q Question, samples []*sample, members map[string]int) error {
	folds := 0
	for _, s := range samples {
		folds = max(folds, s.spot+1)
	}
	if len(samples) > mostLeftOut {
		folds = min(folds, parts)
	}
	var foretold, both []*sample
	var after, with, without []float64
	for fold := range folds {
		if err := ctx.Err(); err != nil {
			return err
		}
		others := slices.DeleteFunc(slices.Clone(samples), func(o *sample) bool { return o.spot%folds == fold })
		left := &Calibration{}
		left.Offsets, left.Rest, left.Fits = l.fit(others, q.Losses, members)
		corrected := left.Correct(q)
		for _, s := range samples {
			if s.spot%folds != fold {
				continue
			}
			v, ok := s.foretold(corrected)
			if !ok {
				continue
			}
			off := math.Abs(tenth(v - s.signal))
			foretold, after = append(foretold, s), append(after, off)
			if plain := c.Values[s.index].Expected; plain != nil {
				both, with, without = append(both, s), append(with, off), append(without, math.Abs(tenth(*plain-s.signal)))
			}
		}
	}
	if len(after) > 0 {
		v := typical(foretold, after)
		c.After, c.MostAfter = &v, largest(after)
	}
	differs := c.Rest != 0 || slices.ContainsFunc(c.Fits, func(f Fit) bool { return f.Entered == nil || f.Loss != *f.Entered })
	for _, v := range c.Offsets {
		differs = differs || v != 0
	}
	if differs && len(both) > 0 && typical(both, with) > typical(both, without) {
		c.Dropped, c.Offsets, c.Rest, c.Fits = true, nil, 0, nil
	}
	return nil
}

func (s *sample) foretold(q Question) (float64, bool) {
	losses := q.Losses
	if _, measured := q.Offsets[s.device]; !measured {
		losses = q.Careful
	}
	sum := s.free + q.offset(s.device) - s.own
	for _, g := range sorted(s.groups) {
		v, ok := losses[g]
		if !ok {
			return 0, false
		}
		sum -= v * float64(s.groups[g])
	}
	return tenth(sum), true
}

func sorted(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// fit goes from what is certain to what follows from it: first clear sight, then groups that are alone on a way, then
// groups on ways where everything else is settled already. So no value is used up twice for two walls.
func (l *Level) fit(samples []*sample, entered map[string]float64, members map[string]int) (offsets map[string]float64, rest float64, fits []Fit) {
	offsets = map[string]float64{}
	clear, differences := map[string][]*sample{}, map[string][]float64{}
	const all = "" // together
	for _, s := range samples {
		offsets[s.device] = 0
		if len(s.ids) == 0 {
			for _, key := range []string{s.device, all} {
				clear[key], differences[key] = append(clear[key], s), append(differences[key], s.signal-s.free)
			}
		}
	}
	if apart(clear[all]) >= fewest {
		rest = min(0, typical(clear[all], differences[all]))
	}
	seen := map[string]float64{} // without the limit, so that walls are not blamed for what the device does
	for device := range offsets {
		if seen[device] = rest; apart(clear[device]) >= fewest {
			seen[device] = typical(clear[device], differences[device])
		}
		offsets[device] = min(mostOffset, seen[device])
	}
	settled := map[string]float64{}
	// try is one round; also says whether an entered loss of the others is good enough, which is so only for a group
	// for which nobody has entered anything
	try := func(others bool) bool {
		found := map[string]Fit{}
		for g := range members {
			_, done := settled[g]
			old, has := entered[g]
			if done || others && has {
				continue
			}
			var use []*sample
			var values []float64
			walls := map[int]bool{}
			for _, s := range samples {
				if s.groups[g] == 0 {
					continue
				}
				rest, ok := s.free+seen[s.device]-s.own-s.signal, true
				for _, o := range sorted(s.groups) {
					if o == g {
						continue
					}
					v, known := settled[o]
					if !known && others {
						v, known = entered[o]
					}
					ok = ok && known
					rest -= v * float64(s.groups[o])
				}
				if !ok {
					continue
				}
				use, values = append(use, s), append(values, round6(rest/float64(s.groups[g])))
				for _, i := range s.ids {
					if l.Barriers[i].Group == g {
						walls[i] = true
					}
				}
			}
			// One wall may be unlike the others of its kind, so it alone does not change what somebody has entered. Where
			// nobody knows anything, it is the best there is.
			if apart(use) < fewest || has && len(walls) < min(2, members[g]) {
				continue
			}
			f := Fit{Group: g, Values: apart(use), Barriers: len(walls)}
			raw := typical(use, values)
			if has {
				v := old
				f.Entered = &v
				f.Loss = max(0, old-mostChange, min(mostLoss, raw))
			} else {
				f.Loss = max(0, min(mostLoss, raw))
			}
			f.Loss = tenth(f.Loss)
			f.AtLimit = f.Loss != raw
			found[g] = f
		}
		names := make([]string, 0, len(found))
		for g := range found {
			names = append(names, g)
		}
		slices.Sort(names)
		if others && len(names) > 1 {
			names = names[:1] // the next round knows this one
		}
		for _, g := range names {
			settled[g] = found[g].Loss
			fits = append(fits, found[g])
		}
		return len(names) > 0
	}
	for try(false) || try(true) {
	}
	slices.SortFunc(fits, func(a, b Fit) int { return strings.Compare(a.Group, b.Group) })
	return offsets, rest, fits
}

// odd names the walls behind which clearly less arrives. A wall on another way that fits is not suspected.
func (l *Level) odd(samples []*sample, extra map[*sample]float64) []Odd {
	fine := map[int]bool{}
	for _, s := range samples {
		if v, ok := extra[s]; ok && v < fitsWell {
			for _, i := range s.ids {
				fine[i] = true
			}
		}
	}
	found := map[string]*Odd{}
	all, where := map[string][]float64{}, map[string][]*sample{}
	for _, s := range samples {
		v, ok := extra[s]
		if !ok || v < clearlyMore {
			continue
		}
		o := &Odd{}
		for _, i := range s.ids {
			if !fine[i] {
				o.Barriers = append(o.Barriers, l.Barriers[i].ID)
			}
		}
		if len(o.Barriers) == 0 && len(s.ids) > 0 {
			continue // every wall on this way is fine elsewhere: something else, such as furniture
		}
		slices.Sort(o.Barriers)
		key := strings.Join(o.Barriers, " ")
		if found[key] == nil {
			found[key] = o
		}
		all[key], where[key] = append(all[key], v), append(where[key], s)
	}
	var result []Odd
	for key, o := range found {
		o.Extra, o.Values = typical(where[key], all[key]), apart(where[key])
		result = append(result, *o)
	}
	slices.SortFunc(result, func(a, b Odd) int {
		if n := compare(b.Extra, a.Extra); n != 0 {
			return n
		}
		return strings.Compare(strings.Join(a.Barriers, " "), strings.Join(b.Barriers, " "))
	})
	return result
}
