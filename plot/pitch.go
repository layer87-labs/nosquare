package plot

import (
	"cmp"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/furniture"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

const (
	pitchSigma = 2.0 // degrees: how well somebody tells the pitch of a bank, an assumption
	steepest   = 80.0
	leastPitch = 0.5
)

var pitches = regexp.MustCompile(`^([+-]?[0-9]{1,3}(?:[.,][0-9]{1,3})?)\s*(%|°|percent|prozent|degrees?|deg|grad)$`)

// ParsePitch reads 35 % or 20° and returns degrees. Without its unit 40 could be either.
func ParsePitch(text string) (float64, error) {
	m := pitches.FindStringSubmatch(strings.ToLower(strings.TrimSpace(text)))
	if m == nil {
		return 0, fault.New(fault.Usage, text, "a pitch needs its unit, e.g. 35 percent or 20°")
	}
	if m[1][0] == '-' {
		return 0, errPitch()
	}
	v, err := strconv.ParseFloat(strings.Replace(m[1], ",", ".", 1), 64)
	if err != nil {
		return 0, fault.New(fault.Usage, text, "a pitch needs its unit, e.g. 35 percent or 20°")
	}
	if m[2] == "%" || m[2][0] == 'p' {
		v = math.Atan(v/100) * 180 / math.Pi
	}
	return v, nil
}

func errPitch() error {
	return fault.New(fault.Usage, "", "the pitch of a bank is between 0.5° and 80°, that is 0.9 and 567 percent")
}

// Sloped is how a bank came about of which somebody knows the pitch.
type Sloped struct {
	Percent float64 `json:"percent"`
	Degrees float64 `json:"degrees"`
	// Away and Down go from the upper edge to the foot, level and upright, at both ends of the edge.
	Away     [2]float64  `json:"away"`
	Down     [2]float64  `json:"down"`
	Computed string      `json:"computed"` // away or down
	Sigma    float64     `json:"sigma"`    // of what was computed
	Names    [2]string   `json:"names"`    // of the points of the other edge
	Edge     [2]plane.P2 `json:"edge"`
	Other    [2]plane.P2 `json:"other"`
	Raised   bool        `json:"raised"` // the other edge is the upper one
}

// Bank adds a bank from its pitch and one of three things: the level distance to its other edge, its height, or the
// points of the other edge. The rest is computed and marked so.
func (c *Change) Bank(s Step) (string, *Sloped, error) {
	switch {
	case s.Kind != "bank":
		return "", nil, fault.New(fault.Usage, s.Kind, "only a bank has a pitch")
	case !(s.Pitch >= leastPitch && s.Pitch <= steepest):
		return "", nil, errPitch()
	}
	given := 0
	for _, is := range []bool{s.Away.Value != 0, s.Down[0].Value != 0, len(s.Other) > 0} {
		if is {
			given++
		}
	}
	if given != 1 {
		return "", nil, fault.New(fault.Usage, "", "beside the pitch give either the level distance or the height, the other one is computed")
	}
	ends, err := c.find([]string{s.From, s.To})
	if err != nil {
		return "", nil, err
	}
	var at [2]plane.P2
	for i, id := range ends {
		if at[i], err = c.placed(id); err != nil {
			return "", nil, err
		}
	}
	if plane.Dist(at[0], at[1]) < leastRun {
		return "", nil, fault.New(fault.Usage, s.From, "a wall or bank goes from one point to another")
	}
	angle := s.Pitch * math.Pi / 180
	h := &Sloped{Percent: 100 * math.Tan(angle), Degrees: s.Pitch, Raised: s.Up, Edge: at}
	spread := pitchSigma * math.Pi / 180
	how := "computed from a pitch of " + cmp.Or(s.Told, strconv.FormatFloat(s.Pitch, 'f', 1, 64)+"°") + " and a "
	if s.Down[0].Value != 0 {
		down := s.Down[0]
		s.Down[1] = down
		s.Away = furniture.Measure{Value: math.Round(down.Value / math.Tan(angle))}
		h.Computed, how = "away", how+"height of "+string(inMetres(down.Value))
		h.Sigma = math.Hypot(down.Value/math.Pow(math.Sin(angle), 2)*spread, uncertainty(down, levelSigma)/math.Tan(angle))
	} else {
		runs, sigma := [2]float64{s.Away.Value, s.Away.Value}, uncertainty(s.Away, TapeSigma(s.Away.Value))
		if len(s.Other) > 0 {
			if runs, err = c.otherEdge(&s, at); err != nil {
				return "", nil, err
			}
			sigma = TapeSigma(max(runs[0], runs[1]))
		}
		for i, run := range runs {
			s.Down[i] = furniture.Measure{Value: math.Round(run * math.Tan(angle))}
		}
		longest := max(runs[0], runs[1])
		h.Computed, how = "down", how+"level distance"
		if runs[0] == runs[1] {
			how += " of " + string(inMetres(longest))
		}
		h.Sigma = math.Hypot(longest/math.Pow(math.Cos(angle), 2)*spread, sigma*math.Tan(angle))
		h.Away = runs
	}
	h.Sigma = max(math.Round(h.Sigma/10)*10, levelSigma)
	if h.Computed == "away" {
		h.Away = [2]float64{s.Away.Value, s.Away.Value}
	}
	h.Down = [2]float64{s.Down[0].Value, s.Down[1].Value}
	house, _ := House(c.g)
	across := plane.P2{}.Add(sign(s.Left != s.Up), plane.Left(plane.Unit(at[0], at[1])))
	for i := range at {
		h.Other[i] = at[i].Add(h.Away[i], across).Round()
		if len(s.Other) > 0 {
			if h.Other[i], err = c.placed(s.Other[i]); err != nil {
				return "", nil, err
			}
		}
	}
	strip := plane.Ring{at[0], at[1], h.Other[1], h.Other[0]}
	within := func(r plane.Ring) func(plane.P2) bool {
		return func(p plane.P2) bool {
			_, away := r.Nearest(p)
			return r.Contains(p) && away > roughSlack
		}
	}
	if slices.ContainsFunc(house, func(r plane.Ring) bool {
		return slices.ContainsFunc(strip, within(r)) || slices.ContainsFunc(r, within(strip))
	}) {
		return "", nil, fault.New(fault.Usage, s.From, "the bank would run through the house: check the distance, the pitch and which side is lower")
	}
	id, others, err := c.step(s, h, how)
	if err != nil {
		return "", nil, err
	}
	for i, p := range others {
		h.Names[i] = c.Places.Label(p)
	}
	return id, h, nil
}

// otherEdge takes the points that are there for the other edge and tells how far they lie from the known one.
func (c *Change) otherEdge(s *Step, at [2]plane.P2) (runs [2]float64, err error) {
	ids, err := c.find(s.Other)
	if err != nil {
		return runs, err
	}
	if len(ids) != 2 || ids[0] == ids[1] {
		return runs, fault.New(fault.Usage, strings.Join(s.Other, ", "), "the other edge has two points, one for each end")
	}
	var other [2]plane.P2
	for i, id := range ids {
		if other[i], err = c.placed(id); err != nil {
			return runs, err
		}
		if !c.Outside(id) || slices.ContainsFunc(c.b.Rows(), func(o *observation.Observation) bool {
			return o.Kind == observation.LevelTransfer && (o.From == id || o.To == id)
		}) {
			return runs, fault.New(fault.Usage, s.Other[i], "the ground here has a height already: a computed one does not take its place")
		}
	}
	if plane.Dist(at[0], other[0])+plane.Dist(at[1], other[1]) > plane.Dist(at[0], other[1])+plane.Dist(at[1], other[0]) {
		other[0], other[1], ids[0], ids[1] = other[1], other[0], ids[1], ids[0]
	}
	along := plane.Unit(at[0], at[1])
	var side [2]float64
	for i := range other {
		side[i] = along.Cross(other[i].Sub(at[0]))
		runs[i] = math.Round(math.Abs(side[i]))
	}
	if side[0]*side[1] <= 0 {
		return runs, fault.New(fault.Usage, strings.Join(s.Other, ", "), "the other edge lies on one side of the known one")
	}
	s.Left, s.Other = side[0] > 0 != s.Up, ids
	return runs, nil
}

func (c *Change) placed(id string) (plane.P2, error) {
	for _, p := range c.g.Points {
		if p.ID == id && p.X != nil && p.Y != nil {
			return plane.P2{*p.X, *p.Y}, nil
		}
	}
	return plane.P2{}, fault.New(fault.Usage, c.Places.Label(id), "this point has no place yet: measure it first")
}

// computed marks the last row as worked out from other values: it was not measured.
func (c *Change) computed(sigma float64, how string) {
	row := c.rows[len(c.rows)-1]
	row.Set("sigma", canon.NewNumber(sigma))
	row.Set("source", canon.NewString("assumption"))
	row.Set("note", canon.NewString(how))
}

func uncertainty(m furniture.Measure, sigma float64) float64 {
	if m.Estimated {
		return max(estimated, sigma*3)
	}
	return sigma
}

func sign(left bool) float64 {
	if left {
		return 1
	}
	return -1
}
