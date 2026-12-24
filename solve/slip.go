package solve

import (
	"math"
	"strconv"
)

// Suspects explain a conflict equally well, so the measurements cannot say which one is wrong. What people usually get
// wrong and how rooms usually look can still say which one is worth repeating first. This is a guess: it changes no
// value, and the suspects stay a group.

// Slip is a usual mistake in reading, saying or typing a number that would explain a wrong value.
type Slip struct {
	Kind  string
	Value float64 // what the reading would have been, in the unit of the reading
}

// Kinds of slips.
const (
	Digits  = "digits"  // two neighbouring digits swapped: 630 for 603
	Metre   = "metre"   // a metre too many or too few, or the first digit missing or added: 4.20 for 14.20
	Decimal = "decimal" // ten centimetres too many or too few
	Unit    = "unit"    // metres for centimetres, centimetres for millimetres
)

// How often a wrong value is one of these; the rest is off by any amount. Rough, and only their order matters much.
var usual = map[string]float64{Digits: 0.25, Metre: 0.2, Decimal: 0.1, Unit: 0.1}

const (
	otherwise = 0.35
	// rightAngle is how far corners usually are off a multiple of 90°, in degrees; walls that are meant to run askew are
	// common enough that a large angle counts little more than a small one.
	rightAngle = 0.5
	confirmed  = 1e-12 // measured again with the same result: asked for only when all of them were
	telling    = 8.0   // a slip is named when it is this much more likely than a value off by any amount
)

// slips lists what a reading in mm may have been meant to be.
func slips(reading float64) []Slip {
	mm := math.Round(math.Abs(reading))
	if mm < 1 || mm > 1e6 {
		return nil
	}
	var result []Slip
	add := func(kind string, value float64) {
		if value >= 10 && value <= 50_000 && math.Abs(value-mm) > 5 {
			result = append(result, Slip{kind, math.Copysign(value, reading)})
		}
	}
	digits, last := []byte(strconv.FormatFloat(mm, 'f', 0, 64)), 0
	if math.Mod(mm, 10) == 0 { // read in centimetres: nobody saw the last digit
		last = 1
	}
	for i := 0; i+1 < len(digits)-last; i++ {
		digits[i], digits[i+1] = digits[i+1], digits[i]
		if value, err := strconv.ParseFloat(string(digits), 64); err == nil && digits[0] != '0' {
			add(Digits, value)
		}
		digits[i], digits[i+1] = digits[i+1], digits[i]
	}
	add(Metre, mm+1000)
	add(Metre, mm-1000)
	if mm >= 10_000 {
		add(Metre, math.Mod(mm, 10_000))
	}
	if mm < 1000 {
		for k := 2.0; k < 10; k++ {
			add(Metre, mm+k*1000)
		}
	}
	add(Decimal, mm+100)
	add(Decimal, mm-100)
	for _, factor := range []float64{10, 100, 0.1, 0.01} {
		add(Unit, math.Abs(reading)*factor)
	}
	return result
}

// judge says of every suspect how likely it is the wrong one, and which slip would explain it. The trials are the fits
// without each of them, f the one with all.
func (c *component) judge(f *fit, active []int, trials []trial, suspects []Suspect) {
	weights, sum := make([]float64, len(suspects)), 0.0
	best := math.Inf(-1)
	for i := range suspects {
		t := trials[i]
		e, k := c.equations[active[t.k]].Equation, f.first[t.k]
		likely, slip := explained(e, suspects[i].Residual, f.sigma[k]/math.Sqrt(max(f.redundancy[k], minRedundancy)))
		if e.Repeated {
			likely, slip = likely*confirmed, nil
		}
		suspects[i].Slip = slip
		weights[i] = math.Log(likely) - t.chi2/2 + c.squareness(t.fit.x)
		best = max(best, weights[i])
	}
	for i := range weights {
		weights[i] = math.Exp(weights[i] - best)
		sum += weights[i]
	}
	for i := range suspects {
		suspects[i].Chance = weights[i] / sum
	}
}

// explained is how likely a wrong value lands where this one is, off from what the others predict within sigma, and the
// slip that tells it best.
func explained(e *Equation, off, sigma float64) (density float64, slip *Slip) {
	size := math.Abs(off)
	density = 0.5*math.Exp(-size/200)/400 + 0.5/8000 // by any amount, rather a little than a lot
	if e.Kind != Distance && e.Kind != Along && e.Kind != Offset {
		return density, nil
	}
	density *= otherwise
	reading := e.Reading
	if reading == 0 {
		reading = e.Value[0]
	}
	sign := 1.0
	if (reading < 0) != (e.Value[0] < 0) {
		sign = -1
	}
	all, amount := slips(reading), density
	count := map[string]float64{}
	for _, s := range all {
		count[s.Kind]++
	}
	most := 0.0
	for _, s := range all {
		miss := (off + sign*(s.Value-reading)) / sigma
		share := usual[s.Kind] / count[s.Kind] * math.Exp(-miss*miss/2) / sigma / math.Sqrt(2*math.Pi)
		density += share
		if share > most && share > telling*amount && math.Abs(miss) < 2.5 {
			most, slip = share, &Slip{s.Kind, s.Value}
		}
	}
	return density, slip
}

// squareness is high when the corners of the rooms are square, as most are, on a logarithmic scale. Without the wrong
// value a room looks as it was built; without a right one it bends to suit the wrong one.
func (c *component) squareness(x []float64) float64 {
	at := make(map[int]vector, len(c.points))
	for i, p := range c.points {
		at[p] = vector{x[2*i], x[2*i+1]}
	}
	result := 0.0
	for _, ring := range c.rings {
		for i, q := range ring {
			before, ok := at[ring[(i+len(ring)-1)%len(ring)]]
			after, too := at[ring[(i+1)%len(ring)]]
			corner, here := at[q]
			if !ok || !too || !here {
				continue
			}
			a, b := minus(before, corner), minus(after, corner)
			angle := math.Atan2(a[0]*b[1]-a[1]*b[0], dot(a, b)) * degree
			result -= math.Log1p(math.Pow(wrap(angle, 90)/rightAngle, 2))
		}
	}
	return result
}
