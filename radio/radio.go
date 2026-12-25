// Package radio estimates how far WLAN and other home networks reach in a building: the loss over the distance in free
// space, and a loss for every wall, opening and floor on the straight way (the form of the COST 231 multi-wall model).
// It is an estimate from simple assumptions. How it works and what it leaves out is in docs/radio.md.
package radio

import (
	"cmp"
	"context"
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/fault"
)

// Band is a network at a frequency, with the signals from which it counts as good and as weak.
type Band struct {
	ID    string  `json:"id"`
	Range string  `json:"range"` // what the losses of walls belong to: 2.4, 5 or 6 GHz
	MHz   float64 `json:"mhz"`   // one frequency stands for the whole range
	Good  float64 `json:"good"`  // dBm
	Weak  float64 `json:"weak"`  // dBm; below it a device is probably not reached
}

// Bands are the networks that can be computed. docs/radio.md says where the signals come from.
func Bands() []Band {
	return []Band{
		{ID: "wlan_24", Range: "2.4", MHz: 2442, Good: -65, Weak: -82},
		{ID: "wlan_5", Range: "5", MHz: 5500, Good: -65, Weak: -82},
		{ID: "wlan_6", Range: "6", MHz: 6200, Good: -65, Weak: -82},
		{ID: "thread", Range: "2.4", MHz: 2442, Good: -75, Weak: -85},
	}
}

// BandOf finds a band by its id.
func BandOf(id string) (Band, bool) {
	for _, b := range Bands() {
		if b.ID == id {
			return b, true
		}
	}
	return Band{}, false
}

// Limits of one computation.
const (
	MaxDevices  = 200
	MaxMeasured = 500
	maxCells    = 12000
	firstStep   = 250.0  // mm between two computed places; larger storeys get a wider grid
	nearest     = 1000.0 // mm: closer than this the formula says nothing, so nothing gets stronger
	lightSpeed  = 299792458.0
)

// Place is a point in mm, z upwards.
type Place [3]float64

// Part is an upright prism.
type Part struct {
	Ring      [][2]float64
	Low, High float64
	from, to  [2]float64 // the box around it
}

// Barrier is a wall, a door, a window or the floor between two storeys.
type Barrier struct {
	ID, Group string
	Host      string  // of an opening: its wall
	Thickness float64 // mm
	Parts     []Part
	Holes     []Part // where it does not count, because an opening is there
	Never     bool   // nobody knows what is there, so no loss holds for it
	low, high Place  // the box around it
}

// Device sends. Without data for a band it takes no part in the computation for it.
type Device struct {
	ID, Name, Storey string
	At               Place
	Planned          bool
	Sure             bool // whether its place is known
	// Repeats is a device that gets its own connection by radio, not by cable: it passes on no more than it receives.
	Repeats bool
	// Cautious: nobody has said whether the power contains the antenna gain, so the gain is left out.
	Cautious bool
	// Radiated is the power with the gain of the antenna (EIRP) in dBm by band.
	Radiated map[string]float64
}

// Room is the floor of a room on the storey that is looked at.
type Room struct {
	ID, Name string
	Ring     [][2]float64
}

// Level is one storey with everything a straight way to it may pass.
type Level struct {
	ID       string
	Floor    float64
	Rooms    []Room
	Barriers []Barrier
	Devices  []Device
	Left     []string // devices on storeys whose height above or below this one nobody knows
	Endless  []string // walls that count although nobody knows how high they go
	Touching []Open   // rooms without a wall between them, which count as one open space
	prepared bool
}

// Question is what to compute.
type Question struct {
	Band Band
	// Losses are dB by the id of a barrier or, if it has none of its own, of its group. What is missing is unknown.
	Losses map[string]float64
	// Careful are the losses for a device from which nobody has measured anything, when they differ: a correction from
	// another device never makes it stronger.
	Careful map[string]float64
	// Offsets are dB added to the signals of the devices somebody has measured in clear sight, Rest to those of all
	// others; Rest is never above zero.
	Offsets map[string]float64
	Rest    float64
	Height  float64 // mm above the floor at which somebody holds a device
	Coarse  int     // for an overview: a large storey may have that many times fewer places
}

// Class says what a signal is good for.
type Class byte

const (
	Outside Class = iota // no room
	Good
	Weak
	None    // probably not reached
	Unknown // a wall on the way of which nobody knows what it takes
)

// Cell is one computed place.
type Cell struct {
	Class  Class
	Signal float64 // dBm, of the device below; with Unknown the signal if the unknown walls took nothing
	Device int     // index into Level.Devices, -1 without one
	Walls  int     // crossed on the way
	Room   int     // index into Level.Rooms
}

// Shares are parts of the area of the rooms, 0 to 1.
type Shares struct {
	Good    float64 `json:"good"`
	Weak    float64 `json:"weak"`
	None    float64 `json:"none"`
	Unknown float64 `json:"unknown"`
}

// Missing is a group of walls without a loss, and the part of the area for which that leaves the result open.
type Missing struct {
	Group string
	Share float64
}

// Coverage is the answer for one storey: cells in rows from low to high y.
type Coverage struct {
	Step       float64
	From       [2]float64 // corner of the first cell
	Cols, Rows int
	Cells      []Cell
	Shares     Shares
	Rooms      []Shares // as Level.Rooms
	Missing    []Missing
	Sending    int // devices that took part
}

// round6 takes away the last bits, in which processors differ, before anything is compared.
func round6(v float64) float64 { return math.Round(v*1e6) / 1e6 }

func tenth(v float64) float64 { return math.Round(round6(v)*10) / 10 }

// FreeSpace is the loss in dB between two antennas in free space, 20·log10(4πdf/c), as in ITU-R P.525.
func FreeSpace(mm, mhz float64) float64 {
	return round6(20 * math.Log10(4*math.Pi*math.Max(mm, nearest)/1000*mhz*1e6/lightSpeed))
}

func distance(a, b Place) float64 {
	return round6(math.Hypot(math.Hypot(b[0]-a[0], b[1]-a[1]), b[2]-a[2]))
}

func (b *Barrier) prepare() {
	b.low, b.high = Place{math.Inf(1), math.Inf(1), math.Inf(1)}, Place{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	for i, p := range b.Holes {
		ring := make([][2]float64, len(p.Ring))
		for k, at := range p.Ring {
			ring[k] = [2]float64{tenth(at[0]), tenth(at[1])}
		}
		b.Holes[i] = Part{Ring: ring, Low: tenth(p.Low), High: tenth(p.High)}
	}
	for i, p := range b.Parts {
		ring := make([][2]float64, len(p.Ring))
		from, to := [2]float64{math.Inf(1), math.Inf(1)}, [2]float64{math.Inf(-1), math.Inf(-1)}
		for k, at := range p.Ring {
			ring[k] = [2]float64{tenth(at[0]), tenth(at[1])}
			for n := range 2 {
				from[n], to[n] = min(from[n], ring[k][n]), max(to[n], ring[k][n])
				b.low[n], b.high[n] = min(b.low[n], ring[k][n]), max(b.high[n], ring[k][n])
			}
		}
		b.Parts[i] = Part{ring, tenth(p.Low), tenth(p.High), from, to}
		b.low[2], b.high[2] = min(b.low[2], b.Parts[i].Low), max(b.high[2], b.Parts[i].High)
	}
}

// inside is the length in mm of the straight way from a to b within a part.
func (p Part) inside(a, b Place, long float64) float64 {
	from, to := 0.0, 1.0
	if a[2] == b[2] {
		if a[2] < p.Low || a[2] > p.High {
			return 0
		}
	} else {
		s, e := (p.Low-a[2])/(b[2]-a[2]), (p.High-a[2])/(b[2]-a[2])
		from, to = max(from, min(s, e)), min(to, max(s, e))
	}
	if to <= from {
		return 0
	}
	// Coordinates are tenths of a millimetre, so the side of a corner is exact in whole tenths and equal everywhere.
	dx, dy := math.Round((b[0]-a[0])*10), math.Round((b[1]-a[1])*10)
	size := dx*dx + dy*dy
	if size == 0 {
		if contains(p.Ring, a[0], a[1]) {
			return round6((to - from) * long)
		}
		return 0
	}
	var room [8]float64
	cuts := room[:0]
	last := p.Ring[len(p.Ring)-1]
	lx, ly := math.Round((last[0]-a[0])*10), math.Round((last[1]-a[1])*10)
	ls := dx*ly - dy*lx
	for _, at := range p.Ring {
		x, y := math.Round((at[0]-a[0])*10), math.Round((at[1]-a[1])*10)
		s := dx*y - dy*x
		if (s >= 0) != (ls >= 0) {
			f := ls / (ls - s)
			cuts = append(cuts, ((lx+(x-lx)*f)*dx+(ly+(y-ly)*f)*dy)/size)
		}
		lx, ly, ls = x, y, s
	}
	slices.Sort(cuts)
	sum := 0.0
	for i := 0; i+1 < len(cuts); i += 2 {
		if s, e := max(from, cuts[i]), min(to, cuts[i+1]); e > s {
			sum += e - s
		}
	}
	return round6(sum * long)
}

func contains(ring [][2]float64, x, y float64) bool {
	in := false
	last := ring[len(ring)-1]
	for _, at := range ring {
		if (at[1] > y) != (last[1] > y) && round6((last[0]-at[0])*(y-at[1])/(last[1]-at[1])+at[0]) > x {
			in = !in
		}
		last = at
	}
	return in
}

// along is the length in mm of the way from p to q within the barrier.
func (b *Barrier) along(p, q Place, long float64) float64 {
	for n := range 3 {
		if max(p[n], q[n]) < b.low[n] || min(p[n], q[n]) > b.high[n] {
			return 0
		}
	}
	sum := 0.0
	for _, part := range b.Parts {
		if len(part.Ring) > 2 && max(p[0], q[0]) >= part.from[0] && min(p[0], q[0]) <= part.to[0] &&
			max(p[1], q[1]) >= part.from[1] && min(p[1], q[1]) <= part.to[1] {
			sum += part.inside(p, q, long)
		}
	}
	free := 0.0
	for _, part := range b.Holes {
		free += part.inside(p, q, long)
	}
	if 2*free > sum {
		return 0
	}
	return sum
}

// Uplink is what a repeater receives from the strongest device that has a cable, on the same band.
type Uplink struct {
	Device  int     // the repeater
	From    int     // -1: nobody sends to it
	Signal  float64 // dBm; the most it can be when something is unknown
	Unknown []int
}

// Uplinks are those of all repeaters that send in this band. Repeaters behind repeaters are not followed.
func (l *Level) Uplinks(q Question) []Uplink {
	l.prepare()
	var result []Uplink
	for i, d := range l.Devices {
		if _, ok := d.Radiated[q.Band.ID]; !ok || !d.Repeats {
			continue
		}
		known, most := Uplink{Device: i, From: -1, Signal: nothing}, Uplink{Device: i, From: -1, Signal: nothing}
		for k, from := range l.Devices {
			if _, ok := from.Radiated[q.Band.ID]; !ok || from.Repeats {
				continue
			}
			w := l.way(&q, k, d.At, l.all())
			if len(w.Unknown) == 0 && w.Signal > known.Signal {
				known.From, known.Signal = k, w.Signal
			}
			if len(w.Unknown) > 0 && w.Signal > most.Signal {
				most.From, most.Signal, most.Unknown = k, w.Signal, w.Unknown
			}
		}
		if known.Signal < q.Band.Weak && most.Signal >= q.Band.Weak {
			known = most
		}
		result = append(result, known)
	}
	return result
}

// nothing is a signal in dBm that no receiver hears.
const nothing = -200.0

// Way is the straight way from a device to a place.
type Way struct {
	Device   int
	Distance float64 // mm
	Free     float64 // dBm without any wall
	Barriers []int   // crossed, index into Level.Barriers
	Unknown  []int   // those of them without a loss
	Signal   float64 // dBm; the most it can be when something is unknown
}

func (l *Level) prepare() {
	if l.prepared {
		return
	}
	l.prepared = true
	for i := range l.Barriers {
		l.Barriers[i].prepare()
	}
	for i, d := range l.Devices {
		l.Devices[i].At = on(d.At[0], d.At[1], d.At[2])
	}
}

func (q *Question) loss(device string, b *Barrier) (float64, bool) {
	if b.Never {
		return 0, false
	}
	losses := q.Losses
	if _, measured := q.Offsets[device]; !measured && q.Careful != nil {
		losses = q.Careful
	}
	if v, ok := losses[b.ID]; ok {
		return v, true
	}
	v, ok := losses[b.Group]
	return v, ok
}

func (q *Question) offset(device string) float64 {
	if v, ok := q.Offsets[device]; ok {
		return v
	}
	return q.Rest
}

// part is a barrier a way only touches.
type part struct {
	barrier int
	host    string
	long    float64
}

func (l *Level) way(q *Question, device int, to Place, near []int) Way {
	from, id := l.Devices[device].At, l.Devices[device].ID
	w := Way{Device: device, Distance: distance(from, to)}
	w.Free = round6(l.Devices[device].Radiated[q.Band.ID] + q.offset(id) - FreeSpace(w.Distance, q.Band.MHz))
	lost := 0.0
	var room [8]part // most ways touch fewer
	parts := room[:0]
	for _, i := range near {
		b := &l.Barriers[i]
		if long := b.along(from, to, w.Distance); long > 1 {
			parts = append(parts, part{i, cmp.Or(b.Host, b.ID), long})
		}
	}
	for i, p := range parts {
		// Beside a frame a way is a little in the wall and a little in the door. Together that is once through, and it
		// counts as the one it is in for longer.
		b, sum, longest := &l.Barriers[p.barrier], 0.0, true
		for k, o := range parts {
			if o.host == p.host {
				sum += o.long
				longest = longest && (o.long < p.long || o.long == p.long && k >= i)
			}
		}
		if !longest || round6(2*sum) < tenth(b.Thickness) {
			continue // whoever cuts a corner over less than half the thickness does not go through
		}
		w.Barriers = append(w.Barriers, p.barrier)
		if v, ok := q.loss(id, b); ok {
			lost += v
		} else {
			w.Unknown = append(w.Unknown, p.barrier)
		}
	}
	w.Signal = tenth(w.Free - lost)
	return w
}

// limited is a way with what its repeater passes on: the weaker of the two ways counts.
func (w Way) limited(up map[int]Uplink) Way {
	if u, ok := up[w.Device]; ok {
		w.Signal = min(w.Signal, u.Signal)
		w.Unknown = append(slices.Clip(w.Unknown), u.Unknown...)
	}
	return w
}

func (l *Level) limits(q Question) map[int]Uplink {
	up := map[int]Uplink{}
	for _, u := range l.Uplinks(q) {
		up[u.Device] = u
	}
	return up
}

func (l *Level) all() []int {
	result := make([]int, len(l.Barriers))
	for i := range result {
		result[i] = i
	}
	return result
}

// on rounds a place to the grid on which everything is computed.
func on(x, y, z float64) Place { return Place{tenth(x), tenth(y), tenth(z)} }

func (l *Level) check(q *Question) error {
	if len(l.Devices) > MaxDevices {
		return fault.New(fault.Limit, l.ID, "more than %d devices", MaxDevices)
	}
	if !(q.Height >= 0 && q.Height <= 5000) || !(q.Band.Good >= q.Band.Weak) || !(q.Rest <= 0) {
		return fault.New(fault.Usage, "", "a height or a signal is out of range")
	}
	return nil
}

// WaysTo follows the straight ways from all devices that send in this band to a place, the strongest first.
func (l *Level) WaysTo(q Question, x, y float64) ([]Way, error) {
	if err := l.check(&q); err != nil {
		return nil, err
	}
	l.prepare()
	up := l.limits(q)
	var result []Way
	for i, d := range l.Devices {
		if _, ok := d.Radiated[q.Band.ID]; ok {
			result = append(result, l.way(&q, i, on(x, y, l.Floor+q.Height), l.all()).limited(up))
		}
	}
	slices.SortStableFunc(result, func(a, b Way) int { return compare(b.Signal, a.Signal) })
	return result, nil
}

func compare(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// Estimate computes a storey.
func (l *Level) Estimate(ctx context.Context, q Question) (*Coverage, error) {
	if err := l.check(&q); err != nil {
		return nil, err
	}
	l.prepare()
	low, high := [2]float64{math.Inf(1), math.Inf(1)}, [2]float64{math.Inf(-1), math.Inf(-1)}
	for _, r := range l.Rooms {
		for _, p := range r.Ring {
			for n := range 2 {
				low[n], high[n] = min(low[n], p[n]), max(high[n], p[n])
			}
		}
	}
	c := &Coverage{Step: firstStep, Rooms: make([]Shares, len(l.Rooms))}
	if !(high[0] > low[0] && high[1] > low[1]) {
		return c, nil
	}
	for {
		for n := range 2 {
			c.From[n] = math.Floor(tenth(low[n])/c.Step) * c.Step
		}
		cols, rows := math.Ceil((tenth(high[0])-c.From[0])/c.Step), math.Ceil((tenth(high[1])-c.From[1])/c.Step)
		if cols*rows*float64(max(1, q.Coarse)) <= maxCells {
			c.Cols, c.Rows = int(cols), int(rows)
			break
		}
		c.Step *= 2
	}
	z := tenth(l.Floor + q.Height)
	// per device the barriers at a height between it and the place
	var sending []int
	near := map[int][]int{}
	for i, d := range l.Devices {
		if _, ok := d.Radiated[q.Band.ID]; !ok {
			continue
		}
		sending = append(sending, i)
		for k, b := range l.Barriers {
			if b.high[2] >= min(z, d.At[2]) && b.low[2] <= max(z, d.At[2]) {
				near[i] = append(near[i], k)
			}
		}
	}
	c.Sending = len(sending)
	up := l.limits(q)
	c.Cells = make([]Cell, c.Cols*c.Rows)
	open := map[string]int{}
	count, perRoom := [5]int{}, make([][5]int, len(l.Rooms))
	type candidate struct {
		device int
		free   float64
	}
	reach := make([]candidate, len(sending))
	before := -1
	for row := range c.Rows {
		for col := range c.Cols {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			cell := &c.Cells[row*c.Cols+col]
			cell.Device = -1
			at := on(c.From[0]+(float64(col)+0.5)*c.Step, c.From[1]+(float64(row)+0.5)*c.Step, z)
			cell.Room = slices.IndexFunc(l.Rooms, func(r Room) bool { return len(r.Ring) > 2 && contains(r.Ring, at[0], at[1]) })
			if cell.Room < 0 {
				continue
			}
			for i, d := range sending {
				reach[i] = candidate{d, round6(l.Devices[d].Radiated[q.Band.ID] + q.offset(l.Devices[d].ID) - FreeSpace(distance(l.Devices[d].At, at), q.Band.MHz))}
				if u, ok := up[d]; ok {
					reach[i].free = min(reach[i].free, u.Signal)
				}
			}
			slices.SortStableFunc(reach, func(a, b candidate) int { return compare(b.free, a.free) })
			// whoever was strongest beside this place probably is here too; then most others need no look at their walls
			if i := slices.IndexFunc(reach, func(r candidate) bool { return r.device == before }); i > 0 {
				r := reach[i]
				copy(reach[1:i+1], reach[:i])
				reach[0] = r
			}
			known, most := -1, -1
			var sure, best Way
			for _, r := range reach {
				if known >= 0 && r.free <= sure.Signal {
					break // walls only take away, so nobody further on is stronger
				}
				switch w := l.way(&q, r.device, at, near[r.device]).limited(up); {
				case len(w.Unknown) == 0 && (known < 0 || w.Signal > sure.Signal):
					known, sure = r.device, w
				case len(w.Unknown) > 0 && (most < 0 || w.Signal > best.Signal):
					most, best = r.device, w
				}
			}
			shown := sure
			switch {
			case known >= 0 && sure.Signal >= q.Band.Good:
				cell.Class = Good
			case known >= 0 && sure.Signal >= q.Band.Weak:
				cell.Class = Weak
			case most >= 0 && best.Signal >= q.Band.Weak:
				cell.Class, shown = Unknown, best
				seen := map[string]bool{}
				for _, i := range best.Unknown {
					if g := l.Barriers[i].Group; !seen[g] {
						seen[g] = true
						open[g]++
					}
				}
			default:
				cell.Class = None
				if known < 0 {
					shown = best
				}
			}
			if known >= 0 || most >= 0 {
				cell.Signal, cell.Device, cell.Walls = shown.Signal, shown.Device, len(shown.Barriers)
			}
			before = cell.Device
			count[cell.Class]++
			perRoom[cell.Room][cell.Class]++
		}
	}
	c.Shares = shares(count)
	for i, n := range perRoom {
		c.Rooms[i] = shares(n)
	}
	total := count[Good] + count[Weak] + count[None] + count[Unknown]
	for g, n := range open {
		c.Missing = append(c.Missing, Missing{g, math.Round(float64(n)/float64(total)*1000) / 1000})
	}
	slices.SortFunc(c.Missing, func(a, b Missing) int {
		if n := compare(b.Share, a.Share); n != 0 {
			return n
		}
		if a.Group < b.Group {
			return -1
		}
		return 1
	})
	return c, nil
}

func shares(n [5]int) Shares {
	total := float64(n[Good] + n[Weak] + n[None] + n[Unknown])
	if total == 0 {
		return Shares{}
	}
	part := func(c Class) float64 { return math.Round(float64(n[c])/total*1000) / 1000 }
	return Shares{part(Good), part(Weak), part(None), part(Unknown)}
}
