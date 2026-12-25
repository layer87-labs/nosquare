package survey

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/planning"
	"github.com/layer87-labs/nosquare/radio"
)

// How far WLAN and other home networks reach: see package radio. It is an estimate and says so.
const (
	ToolRadio     = "radio"
	ToolRadioPage = "radio_page" // the same, with the map and the plan a page draws
)

// RadioArgs is what to compute.
type RadioArgs struct {
	Storey string     `json:"storey,omitempty" jsonschema:"storey id; default: the lowest storey with a device"`
	Band   string     `json:"band,omitempty" jsonschema:"wlan_24, wlan_5, wlan_6 or thread; default: the first one for which a device has figures"`
	Try    []TryRadio `json:"try,omitempty" jsonschema:"devices to compute without storing them, for comparing places"`
	Leave  []string   `json:"leave,omitempty" jsonschema:"ids of devices to compute without"`
	Now    bool       `json:"now,omitempty" jsonschema:"true: without what is only planned"`
	Raw    bool       `json:"raw,omitempty" jsonschema:"true: without the correction from measured signals"`
	At     []float64  `json:"at,omitempty" jsonschema:"x and y in mm on the storey: which devices arrive there and through which walls"`
	Height *float64   `json:"height,omitempty" jsonschema:"mm above the floor at which somebody holds a device; default 1000"`
	Good   *float64   `json:"good,omitempty" jsonschema:"dBm from which a signal counts as good; default by the band"`
	Weak   *float64   `json:"weak,omitempty" jsonschema:"dBm below which a device is probably not reached; default by the band"`
}

// TryRadio is a device that is only computed.
type TryRadio struct {
	Name   string  `json:"name,omitempty"`
	Storey string  `json:"storey"`
	X      float64 `json:"x" jsonschema:"mm, in the plan coordinates of the building"`
	Y      float64 `json:"y" jsonschema:"mm"`
	Height float64 `json:"height" jsonschema:"mm above the floor"`
	planning.RadioData
}

// RadioAnswer is what ToolRadio answers.
type RadioAnswer struct {
	Storey    string          `json:"storey"`
	Band      string          `json:"band"`
	Bands     []Choice        `json:"bands"`
	Good      float64         `json:"good"`
	Weak      float64         `json:"weak"`
	Height    float64         `json:"height"`
	Storeys   []RadioStorey   `json:"storeys"`
	Shares    *radio.Shares   `json:"shares,omitempty"` // of this storey; nothing without a device that sends
	Uncorr    *radio.Shares   `json:"shares_without_measured,omitempty"`
	Rooms     []RadioRoom     `json:"rooms,omitempty"`      // those that are not good everywhere, the worst first
	GoodRooms int             `json:"rooms_good,omitempty"` // how many are
	Devices   []RadioDevice   `json:"devices"`
	Kinds     []RadioKind     `json:"kinds"`
	Measured  *RadioCompared  `json:"measured,omitempty"`
	At        []RadioWay      `json:"at,omitempty"`
	Notes     []string        `json:"notes"` // what limits this very result
	Note      string          `json:"note"`
	Map       *RadioMap       `json:"map,omitempty"`
	Floor     *Floor          `json:"floor,omitempty"`
	Points    []RadioMeasured `json:"points,omitempty"`         // for a page: measured on this storey
	Unused    []RadioMeasured `json:"unused_signals,omitempty"` // measured signals of the whole building that count nowhere, with the reason
	AllUnused int             `json:"unused_signals_count,omitempty"`
}

// RadioStorey is how far the devices of the whole building reach on one storey.
type RadioStorey struct {
	ID      string        `json:"id"`
	Name    string        `json:"name"`
	Now     *radio.Shares `json:"now,omitempty"`     // with what is there
	Planned *radio.Shares `json:"planned,omitempty"` // and with what is planned or tried
}

type RadioRoom struct {
	ID     string       `json:"id"`
	Name   string       `json:"name"`
	Shares radio.Shares `json:"shares"`
	Worst  []float64    `json:"worst,omitempty"` // x and y of the weakest place, in a room that is not good everywhere
}

type RadioDevice struct {
	ID       string               `json:"id"`
	Type     string               `json:"type"`
	Name     string               `json:"name"`
	Storey   string               `json:"storey"`
	X        float64              `json:"x"`
	Y        float64              `json:"y"`
	Planned  bool                 `json:"planned,omitempty"`
	Radiated *float64             `json:"radiated,omitempty"` // dBm in this band
	Problem  string               `json:"problem,omitempty"`  // why it takes no part
	Figures  []planning.RadioBand `json:"figures,omitempty"`
	Meant    string               `json:"power_is,omitempty"`
	Uplink   string               `json:"uplink,omitempty"`
	Source   string               `json:"radio_source,omitempty"`
	Receives string               `json:"receives,omitempty"` // of a repeater, in words
}

// RadioKind is a kind of wall, or one wall with a loss of its own.
type RadioKind struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Count    int      `json:"count"`
	Range    string   `json:"range"`
	Loss     *float64 `json:"loss,omitempty"` // dB as entered; nothing: nobody has said
	Source   string   `json:"source,omitempty"`
	Measured *float64 `json:"loss_measured,omitempty"` // dB as the measured signals have it
	Values   int      `json:"values,omitempty"`        // how many of them
	AtLimit  bool     `json:"at_limit,omitempty"`
	Open     float64  `json:"open,omitempty"`             // part of the storey for which the result is open because of it
	Never    bool     `json:"model_incomplete,omitempty"` // something is missing in the model here, so no loss can be entered
	Gone     bool     `json:"gone,omitempty"`             // a loss is stored for it, but the building has no such wall any more
}

// RadioCompared sets the measured signals beside the estimate.
type RadioCompared struct {
	Values     int           `json:"values"`
	Before     *float64      `json:"difference,omitempty"` // dB, typical, from what was entered
	MostBefore *float64      `json:"largest_difference,omitempty"`
	After      *float64      `json:"difference_corrected,omitempty"` // each value foretold from those at other places
	MostAfter  *float64      `json:"largest_difference_corrected,omitempty"`
	Offsets    []RadioOffset `json:"offsets,omitempty"`            // by which devices are corrected from clear sight
	Dropped    bool          `json:"correction_dropped,omitempty"` // the correction would fit worse, so it is not applied
	Rest       float64       `json:"offset_others,omitempty"`      // dB for all other devices, never above zero
	Less       float64       `json:"less_than_shown,omitempty"`    // dB by which typically less arrives than the map shows
	Odd        []string      `json:"more_than_expected,omitempty"` // sentences
	Walls      []OddOne      `json:"walls,omitempty"`              // of them those that name one wall for sure
}

// RadioOffset is the correction of one device.
type RadioOffset struct {
	Device string  `json:"device"`
	Name   string  `json:"name"`
	DB     float64 `json:"db"`
}

// OddOne is a single wall behind which clearly less arrives.
type OddOne struct {
	ID   string  `json:"id"`
	Name string  `json:"name"`
	Loss float64 `json:"loss"` // dB that fit the measured signals
}

type RadioMeasured struct {
	ID       string   `json:"id"`
	Device   string   `json:"device"`
	X        float64  `json:"x"`
	Y        float64  `json:"y"`
	Signal   float64  `json:"signal"`
	Date     string   `json:"date,omitempty"`
	Expected *float64 `json:"expected,omitempty"`
	Repeats  bool     `json:"repeater,omitempty"` // expected is the signal of the repeater itself, not what it passes on
	Why      string   `json:"why,omitempty"`      // it does not count
}

// RadioWay is what arrives at a place from one device.
type RadioWay struct {
	Device   string   `json:"device"`
	Signal   float64  `json:"signal"`
	AtMost   bool     `json:"at_most,omitempty"` // something on the way is unknown
	Distance float64  `json:"distance"`          // m
	Through  []string `json:"through"`
}

// RadioMap is the grid of a storey. The runs of a room go a little over its edge, to be cut to it.
type RadioMap struct {
	Step  float64       `json:"step"`
	From  [2]float64    `json:"from"`
	Cols  int           `json:"cols"`
	Rows  int           `json:"rows"`
	Runs  [][5]int      `json:"runs"`  // row, first column, number of columns, class, room
	Rooms [][][]float64 `json:"rooms"` // their outlines
	Names []string      `json:"names"` // of the devices the cells count
	Cell  string        `json:"cells"` // signal/device/walls/class/room of each cell, empty outside, separated by commas
}

const (
	radioHeight   = 1000.0
	mostTried     = 50
	mostStoreys   = 12 // that are looked at beside the one in question
	mostWays      = 8
	mostRooms     = 100 // in an answer for an AI client
	mostUnused    = 50
	mostNamed     = 3 // pairs of rooms in one sentence
	overviewSteps = 4 // on large storeys, cells of the overview are this many times larger in area
)

// RadioNote stands beside every result.
func RadioNote(lang string) string {
	return i18n.T(lang, "Rough estimate, the way Nosquare computes it at present, without furniture, people, neighbours and reflections. Nobody can rely on it. Have it measured on site and checked by a professional before you act on it.")
}

func (j *job) radio(ctx context.Context, now *state) (*Result, error) {
	var args RadioArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	page := j.Input.Tool.Name == ToolRadioPage
	r := &radioWork{ctx: ctx, b: now.b, g: now.result.Geometry, lang: j.Input.Tool.Language, args: args}
	a, err := r.answer(page)
	if err != nil {
		return nil, err
	}
	if page {
		return answeredWithin(a, visibleJSON, planBytes)
	}
	return answered(a)
}

type radioWork struct {
	ctx     context.Context
	b       *building.Building
	g       *geometry.Geometry
	lang    string
	args    RadioArgs
	band    radio.Band
	height  float64
	leave   map[string]bool
	entered map[string]float64
	level   map[string]*float64 // height of each storey
}

func (r *radioWork) say(format string, args ...any) string { return i18n.T(r.lang, format, args...) }

func (r *radioWork) names(names map[string]string, fallback *string, or string) string {
	if n := names[i18n.Language(r.lang)]; n != "" {
		return harmlessText(n)
	}
	if fallback != nil && *fallback != "" {
		return harmlessText(*fallback)
	}
	return harmlessText(or)
}

func (r *radioWork) typeName(kind string) string {
	names := r.b.Registry.Describe(kind, "node").Names
	return cmp.Or(names[i18n.Language(r.lang)], names["en"])
}

// devices of the building in the order of the model.
func (r *radioWork) devices() []*geometry.Node {
	var result []*geometry.Node
	for _, s := range r.g.Systems {
		for _, n := range s.Nodes {
			if radio.Sends(n.Type) && n.State != building.Removed {
				result = append(result, n)
			}
		}
	}
	return result
}

// begin finds out which storey and band are meant.
func (r *radioWork) begin() error {
	nodes := r.devices()
	r.level, r.leave, r.entered = map[string]*float64{}, map[string]bool{}, map[string]float64{}
	for _, s := range r.g.Storeys {
		r.level[s.ID] = s.Elevation.Value
	}
	for _, id := range r.args.Leave {
		r.leave[id] = true
	}
	sends := map[string]bool{}
	for _, n := range nodes {
		radiated, _, _ := radio.Radiated(n.Props)
		for id := range radiated {
			sends[id] = true
		}
	}
	for _, t := range r.args.Try {
		for id := range triedPower(t) {
			sends[id] = true
		}
	}
	if r.args.Band == "" {
		r.args.Band = radio.Bands()[0].ID
		for _, b := range radio.Bands() {
			if sends[b.ID] {
				r.args.Band = b.ID
				break
			}
		}
	}
	var ok bool
	if r.band, ok = radio.BandOf(r.args.Band); !ok {
		return fault.New(fault.Usage, "band", "give each band once: wlan_24, wlan_5, wlan_6 or thread")
	}
	if len(r.g.Storeys) == 0 {
		return fault.New(fault.Usage, "", "the building has no storey")
	}
	if r.args.Storey == "" {
		r.args.Storey = r.g.Storeys[0].ID
		for _, s := range r.g.Storeys {
			if slices.ContainsFunc(nodes, func(n *geometry.Node) bool { return n.Storey == s.ID }) {
				r.args.Storey = s.ID
				break
			}
		}
	}
	if _, ok := r.level[r.args.Storey]; !ok {
		return fault.New(fault.Ref, r.args.Storey, "there is no such storey")
	}
	r.height = radioHeight
	for _, v := range []struct {
		to   *float64
		from *float64
		low  float64
		high float64
	}{{&r.height, r.args.Height, 0, 3000}, {&r.band.Good, r.args.Good, -110, 0}, {&r.band.Weak, r.args.Weak, -110, 0}} {
		if v.from != nil {
			if !(*v.from >= v.low && *v.from <= v.high) {
				return fault.New(fault.Usage, "", "a height or a signal is out of range")
			}
			*v.to = math.Round(*v.from*10) / 10
		}
	}
	if r.band.Weak > r.band.Good {
		return fault.New(fault.Usage, "", "a height or a signal is out of range")
	}
	for _, l := range r.b.RadioLosses {
		if l.Range == r.band.Range {
			r.entered[l.Barrier] = l.DB
		}
	}
	if len(r.args.Try) > mostTried {
		return fault.New(fault.Limit, "try", "at most %d devices at once", mostTried)
	}
	return nil
}

// triedPower are the figures of a device that is only computed, read like those of one that is stored.
func triedPower(t TryRadio) map[string]float64 {
	props := map[string]any{radio.MeantKey: t.Meant}
	for _, b := range t.Bands {
		if b.Power != nil {
			props[radio.PowerKey(b.Band)] = *b.Power
		}
		if b.Gain != nil {
			props[radio.GainKey(b.Band)] = *b.Gain
		}
	}
	radiated, _, _ := radio.Radiated(props)
	return radiated
}

// at reads a storey with the devices that are wanted.
func (r *radioWork) at(storey string, planned bool) (*radio.Level, []radio.Group, error) {
	l, groups, err := radio.Of(r.g, storey, r.lang)
	if err != nil {
		return nil, nil, err
	}
	l.Devices = slices.DeleteFunc(l.Devices, func(d radio.Device) bool { return r.leave[d.ID] || d.Planned && !planned })
	if !planned {
		return l, groups, nil
	}
	for i, t := range r.args.Try {
		floor, ok := r.level[t.Storey]
		if !ok {
			return nil, nil, fault.New(fault.Ref, t.Storey, "there is no such storey")
		}
		if !(math.Abs(t.X) < 1e7 && math.Abs(t.Y) < 1e7 && t.Height >= 0 && t.Height <= 20000) {
			return nil, nil, fault.New(fault.Usage, "try", "a number is out of range")
		}
		if !slices.ContainsFunc(r.g.Rooms, func(x *geometry.Room) bool {
			return x.Storey == t.Storey && x.State != building.Removed && x.Polygon.Contains(geometry.Point2{t.X, t.Y})
		}) {
			return nil, nil, fault.New(fault.Usage, t.Storey, "this place is in no room")
		}
		z := l.Floor + t.Height
		if t.Storey != storey {
			if floor == nil || r.level[storey] == nil {
				continue
			}
			z = *floor + t.Height
		}
		l.Devices = append(l.Devices, radio.Device{ID: "try-" + strconv.Itoa(i+1), Name: cmp.Or(harmlessText(t.Name), r.say("Tried device %s", strconv.Itoa(i+1))),
			Storey: t.Storey, At: radio.Place{t.X, t.Y, z}, Planned: true, Sure: true, Repeats: t.Uplink == "radio", Radiated: triedPower(t)})
	}
	return l, groups, nil
}

// signals are the measured values of this band as heights above the floor of a storey. Those that say nothing about a
// device as it is now are left out, and unused says why.
func (r *radioWork) signals(storey string, floor float64) (list []radio.Measured, rows, unused []*observation.Observation, why []string) {
	nodes := map[string]*geometry.Node{}
	for _, n := range r.devices() {
		nodes[n.ID] = n
	}
	rooms := map[string][]*geometry.Room{}
	for _, x := range r.g.Rooms {
		if x.State != building.Removed {
			rooms[x.Storey] = append(rooms[x.Storey], x)
		}
	}
	counts := func(o *observation.Observation) string {
		n := nodes[o.Target.ID]
		if n == nil || n.State == building.Planned {
			return r.say("The device is no longer there.")
		}
		if !n.Determined || n.Storey == "" {
			return r.say("Where the device hangs is not known.")
		}
		switch radio.Changed(r.g, n, r.band.ID, o.Sender) {
		case "moved":
			return r.say("The device hangs somewhere else now. Measure again.")
		case "unsaid":
			return r.say("Nobody stored where the device hung and what it sent with at that time. Measure again.")
		case "figures":
			return r.say("The device has other figures now. Measure again.")
		}
		if radiated, _, _ := radio.Radiated(n.Props); !hasBand(radiated, r.band.ID) {
			return r.say("The power of the device is missing.")
		}
		if !slices.ContainsFunc(rooms[o.Place.Storey], func(x *geometry.Room) bool {
			return x.Polygon.Contains(geometry.Point2{o.Place.X, o.Place.Y})
		}) {
			return r.say("The place is in no room any more.")
		}
		return ""
	}
	for _, o := range r.b.Observations {
		if o.Kind != observation.Signal || o.Param != r.band.ID || o.Place == nil {
			continue
		}
		if reason := counts(o); reason != "" {
			unused, why = append(unused, o), append(why, reason)
			continue
		}
		m := radio.Measured{ID: o.ID, Device: o.Target.ID, X: o.Place.X, Y: o.Place.Y, Height: o.Height, Signal: o.Value.Number()}
		if o.Place.Storey != storey {
			other := r.level[o.Place.Storey]
			if other == nil || r.level[storey] == nil {
				continue
			}
			m.Height += *other - floor
		}
		list, rows = append(list, m), append(rows, o)
	}
	if n := len(list) - radio.MaxMeasured; n > 0 { // a building that was uploaded can have more; the last ones count
		for _, o := range rows[:n] {
			unused, why = append(unused, o), append(why, r.say("There are more than %d measured signals; the last ones count.", radio.MaxMeasured))
		}
		list, rows = list[n:], rows[n:]
	}
	return list, rows, unused, why
}

func hasBand(radiated map[string]float64, band string) bool { _, ok := radiated[band]; return ok }

func (r *radioWork) answer(page bool) (*RadioAnswer, error) {
	if err := r.begin(); err != nil {
		return nil, err
	}
	a := &RadioAnswer{Storey: r.args.Storey, Band: r.band.ID, Good: r.band.Good, Weak: r.band.Weak, Height: r.height,
		Devices: []RadioDevice{}, Kinds: []RadioKind{}, Notes: []string{}, Note: RadioNote(r.lang)}
	for _, b := range radio.Bands() {
		a.Bands = append(a.Bands, Choice{Type: b.ID, Name: r.bandName(b.ID)})
	}
	l, groups, err := r.at(a.Storey, !r.args.Now)
	if err != nil {
		return nil, err
	}
	q := radio.Question{Band: r.band, Losses: r.entered, Height: r.height}

	// The measured values are compared with devices that are there, whatever is shown.
	there, _, err := radio.Of(r.g, a.Storey, r.lang)
	if err != nil {
		return nil, err
	}
	measured, rows, unused, why := r.signals(a.Storey, there.Floor)
	for i, o := range unused[:min(len(unused), mostUnused)] {
		a.Unused = append(a.Unused, RadioMeasured{ID: o.ID, Device: o.Target.ID, X: o.Place.X, Y: o.Place.Y, Signal: o.Value.Number(), Date: o.Time, Why: why[i]})
	}
	a.AllUnused = len(unused)
	fit := &radio.Calibration{}
	if len(measured) > 0 {
		if fit, err = there.Calibrate(r.ctx, q, measured); err != nil {
			return nil, err
		}
		a.Measured = r.compared(there, q, fit, len(measured))
		repeats := map[string]bool{}
		for _, d := range there.Devices {
			repeats[d.ID] = d.Repeats
		}
		for i, o := range rows {
			if page && o.Place.Storey == a.Storey {
				a.Points = append(a.Points, RadioMeasured{ID: o.ID, Device: o.Target.ID, X: o.Place.X, Y: o.Place.Y, Signal: o.Value.Number(), Date: o.Time, Expected: fit.Values[i].Expected, Repeats: repeats[o.Target.ID]})
			}
		}
	}
	changed := fit.Changed()
	used := q
	if changed {
		used = fit.Correct(q)
	}
	if r.args.Raw {
		used = q
	}
	cover, err := l.Estimate(r.ctx, used)
	if err != nil {
		return nil, err
	}
	if cover.Sending > 0 {
		a.Shares = &cover.Shares
		if changed && !r.args.Raw {
			raw := q
			other, err := l.Estimate(r.ctx, raw)
			if err != nil {
				return nil, err
			}
			a.Uncorr = &other.Shares
		}
		if !page {
			a.Rooms, a.GoodRooms = r.rooms(l, cover)
		}
	}
	r.describe(a, l, used)
	if err := r.kinds(a, groups, fit, cover); err != nil {
		return nil, err
	}
	if err := r.storeys(a, used); err != nil {
		return nil, err
	}
	if len(r.args.At) == 2 {
		if err := r.ways(a, l, used); err != nil {
			return nil, err
		}
	} else if len(r.args.At) > 0 {
		return nil, fault.New(fault.Usage, "at", "a place needs x and y")
	}
	r.notes(a, l, cover, changed, len(unused))
	if page {
		a.Map = drawn(l, cover)
		for _, f := range floors(r.b, r.g, r.lang, func(kind, category string) string { return r.typeName(kind) }) {
			if f.ID == a.Storey {
				f.Lines, f.Devices = []FloorLine{}, []FloorDevice{}
				a.Floor = &f
			}
		}
	}
	return a, nil
}

func (r *radioWork) bandName(id string) string {
	switch id {
	case "wlan_24":
		return r.say("WLAN 2.4 GHz")
	case "wlan_5":
		return r.say("WLAN 5 GHz")
	case "wlan_6":
		return r.say("WLAN 6 GHz")
	}
	return r.say("Thread 2.4 GHz")
}

func (r *radioWork) rooms(l *radio.Level, c *radio.Coverage) (poor []RadioRoom, good int) {
	result := make([]RadioRoom, len(l.Rooms))
	weakest := make([]float64, len(l.Rooms))
	for i, x := range l.Rooms {
		result[i] = RadioRoom{ID: x.ID, Name: harmlessText(x.Name), Shares: c.Rooms[i]}
	}
	for i, x := range c.Cells {
		if x.Class == radio.Outside || x.Class == radio.Good {
			continue
		}
		signal := x.Signal
		if x.Device < 0 {
			signal = -200
		}
		if result[x.Room].Worst == nil || signal < weakest[x.Room] {
			weakest[x.Room] = signal
			result[x.Room].Worst = []float64{c.From[0] + (float64(i%c.Cols)+0.5)*c.Step, c.From[1] + (float64(i/c.Cols)+0.5)*c.Step}
		}
	}
	for _, x := range result {
		switch {
		case x.Shares.Good == 1:
			good++
		case x.Worst != nil: // else it is smaller than the grid
			poor = append(poor, x)
		}
	}
	slices.SortStableFunc(poor, func(a, b RadioRoom) int { return cmp.Compare(a.Shares.Good, b.Shares.Good) })
	return poor[:min(len(poor), mostRooms)], good
}

// describe lists the devices of the building, also those that take no part, with the reason.
func (r *radioWork) describe(a *RadioAnswer, l *radio.Level, q radio.Question) {
	uplinks := map[string]string{}
	for _, u := range l.Uplinks(q) {
		switch {
		case u.From < 0 || u.Signal < q.Band.Weak:
			uplinks[l.Devices[u.Device].ID] = r.say("It probably receives nothing itself, so it passes nothing on.")
		case len(u.Unknown) > 0:
			uplinks[l.Devices[u.Device].ID] = r.say("Whether it receives enough itself is not known.")
		default:
			uplinks[l.Devices[u.Device].ID] = r.say("It receives %s dBm from %s itself and passes on no more than that.", r.number(u.Signal, 0), harmlessText(l.Devices[u.From].Name))
		}
	}
	add := func(d RadioDevice) {
		d.Receives = uplinks[d.ID]
		i := slices.IndexFunc(l.Devices, func(x radio.Device) bool { return x.ID == d.ID })
		if i >= 0 {
			if v, ok := l.Devices[i].Radiated[q.Band.ID]; ok {
				d.Radiated = &v
			}
		}
		a.Devices = append(a.Devices, d)
	}
	for _, n := range r.devices() {
		if r.leave[n.ID] {
			continue
		}
		d := RadioDevice{ID: n.ID, Type: n.Type, Name: r.names(n.Names, n.Name, r.typeName(n.Type)), Storey: n.Storey, X: n.Position[0], Y: n.Position[1], Planned: n.State == building.Planned}
		for key, to := range map[string]*string{radio.MeantKey: &d.Meant, radio.UplinkKey: &d.Uplink, radio.SourceKey: &d.Source} {
			text, _ := n.Props[key].(string)
			*to = harmlessText(text)
		}
		for _, b := range radio.Bands() {
			x := planning.RadioBand{Band: b.ID}
			for key, to := range map[string]**float64{radio.PowerKey(b.ID): &x.Power, radio.GainKey(b.ID): &x.Gain} {
				if v, ok := n.Props[key].(float64); ok {
					*to = &v
				}
			}
			if x.Power != nil || x.Gain != nil {
				d.Figures = append(d.Figures, x)
			}
		}
		_, _, incomplete := radio.Radiated(n.Props)
		has := slices.ContainsFunc(d.Figures, func(x planning.RadioBand) bool { return x.Band == q.Band.ID && x.Power != nil })
		switch {
		case n.Storey == "":
			d.Problem = r.say("It hangs outside; such devices are not computed yet.")
		case !n.Determined:
			d.Problem = r.say("Where it hangs is not known.")
		case !has:
			d.Problem = r.say("No figures for this network.")
		case slices.Contains(incomplete, q.Band.ID):
			d.Problem = r.say("The gain of the antenna is missing.")
		case slices.Contains(l.Left, n.ID):
			d.Problem = r.say("How high its storey lies is not known.")
		}
		add(d)
	}
	for _, x := range l.Devices {
		if strings.HasPrefix(x.ID, "try-") {
			add(RadioDevice{ID: x.ID, Name: x.Name, Storey: x.Storey, X: x.At[0], Y: x.At[1], Planned: true})
		}
	}
}

func (r *radioWork) number(v float64, digits int) string {
	text := strconv.FormatFloat(v, 'f', digits, 64)
	text = strings.ReplaceAll(text, "-", "−")
	if i18n.Language(r.lang) == "de" {
		text = strings.ReplaceAll(text, ".", ",")
	}
	return text
}

// kinds lists all kinds of walls the ways may pass, those that leave the result open first.
func (r *radioWork) kinds(a *RadioAnswer, groups []radio.Group, fit *radio.Calibration, c *radio.Coverage) error {
	sources := map[string]building.RadioLoss{}
	for _, l := range r.b.RadioLosses {
		if l.Range == r.band.Range {
			sources[l.Barrier] = l
		}
	}
	for _, g := range groups {
		k := RadioKind{ID: g.ID, Name: harmlessText(g.Name), Count: g.Count, Range: r.band.Range, Never: g.Never}
		if l, ok := sources[g.ID]; ok && !g.Never {
			k.Loss, k.Source = &l.DB, harmlessText(l.Source)
		}
		for _, f := range fit.Fits {
			if f.Group == g.ID {
				loss := f.Loss
				k.Measured, k.Values, k.AtLimit = &loss, f.Values, f.AtLimit
			}
		}
		for _, m := range c.Missing {
			if m.Group == g.ID {
				k.Open = m.Share
			}
		}
		a.Kinds = append(a.Kinds, k)
	}
	here := map[string]bool{}
	for _, g := range groups {
		here[g.ID] = !g.Never
	}
	var all map[string]bool // kinds of all storeys, looked for only when a loss fits none of those here
	for _, l := range r.b.RadioLosses {
		if l.Range != r.band.Range || here[l.Barrier] {
			continue
		}
		k := RadioKind{ID: l.Barrier, Name: r.wall(l.Barrier), Count: 1, Range: l.Range, Loss: &l.DB, Source: harmlessText(l.Source)}
		if _, category := r.b.Kind(l.Barrier); category == "" { // not a single wall
			if all == nil {
				all = map[string]bool{}
				for _, s := range r.g.Storeys {
					_, groups, err := radio.Of(r.g, s.ID, r.lang)
					if err != nil {
						return err
					}
					for _, g := range groups {
						all[g.ID] = !g.Never
					}
				}
			}
			if all[l.Barrier] {
				continue // on another storey, whose height nobody can compare with this one
			}
			k.Count, k.Gone = 0, true
		}
		a.Kinds = append(a.Kinds, k)
	}
	slices.SortStableFunc(a.Kinds, func(x, y RadioKind) int { return cmp.Compare(y.Open, x.Open) })
	return nil
}

// wall is a wall or an opening in words: between which rooms it is.
func (r *radioWork) wall(id string) string {
	room := func(id *string) string {
		if id != nil {
			return r.roomName(*id)
		}
		return r.say("outside")
	}
	if storey, ok := strings.CutPrefix(id, "height/"); ok {
		return r.say("%s: how high it lies is not known", r.storeyName(storey))
	}
	if pair, ok := strings.CutPrefix(id, "gap/"); ok {
		one, other, _ := strings.Cut(pair, "/")
		return r.say("between %s and %s, where no wall is entered", room(&one), room(&other))
	}
	for _, w := range r.g.Walls {
		if w.ID == id {
			if len(w.Faces) == 2 {
				return r.say("Wall between %s and %s", room(w.Faces[0].Room), room(w.Faces[1].Room))
			}
			return r.names(w.Names, w.Name, w.ID)
		}
	}
	for _, o := range r.g.Openings {
		if o.ID == id {
			return r.say("%s between %s and %s", r.names(o.Names, o.Name, r.openingName(o.Type)), room(o.Rooms[0]), room(o.Rooms[1]))
		}
	}
	if storey, ok := strings.CutPrefix(id, "slab/"); ok {
		return r.say("Floor under: %s", r.storeyName(storey))
	}
	return harmlessText(id)
}

func (r *radioWork) storeyName(id string) string {
	for _, s := range r.g.Storeys {
		if s.ID == id {
			return r.names(s.Names, s.Name, s.ID)
		}
	}
	return harmlessText(id)
}

func (r *radioWork) openingName(kind string) string {
	names := r.b.Registry.Describe(kind, "opening").Names
	return cmp.Or(names[i18n.Language(r.lang)], names["en"])
}

func (r *radioWork) compared(l *radio.Level, q radio.Question, fit *radio.Calibration, n int) *RadioCompared {
	c := &RadioCompared{Values: n, Before: fit.Before, MostBefore: fit.MostBefore, After: fit.After, MostAfter: fit.MostAfter, Rest: fit.Rest, Less: fit.Less, Dropped: fit.Dropped}
	for _, d := range l.Devices {
		if v := fit.Offsets[d.ID]; v != 0 {
			c.Offsets = append(c.Offsets, RadioOffset{Device: d.ID, Name: harmlessText(d.Name), DB: v})
		}
	}
	losses := fit.Correct(q).Losses
	for _, o := range fit.Odd {
		extra := r.number(o.Extra, 0)
		var names []string
		for _, id := range o.Barriers {
			names = append(names, r.wall(id))
		}
		switch {
		case len(names) == 0:
			c.Odd = append(c.Odd, r.say("In clear sight %s dB less arrives than expected. Look at the figures of the device and at the place.", extra))
			continue
		case len(names) > 1:
			c.Odd = append(c.Odd, r.say("One of these takes about %s dB more than expected: %s. Measure right behind each of them.", extra, strings.Join(names, "; ")))
			continue
		case o.Values == 1:
			c.Odd = append(c.Odd, r.say("%s: about %s dB more is lost than expected, but that was measured at one place only. Measure at a second one too.", names[0], extra))
			continue
		}
		c.Odd = append(c.Odd, r.say("%s: about %s dB more is lost than expected, at %s places. There may be metal in it, or something large stands in front of it.", names[0], extra, strconv.Itoa(o.Values)))
		for _, b := range l.Barriers {
			if b.ID == o.Barriers[0] {
				base, ok := losses[b.ID]
				if !ok {
					base = losses[b.Group]
				}
				c.Walls = append(c.Walls, OddOne{ID: b.ID, Name: names[0], Loss: math.Min(60, math.Round((base+o.Extra)*10)/10)})
			}
		}
	}
	return c
}

// storeys says for the whole building how far the devices reach, now and with the plan.
func (r *radioWork) storeys(a *RadioAnswer, q radio.Question) error {
	planned := len(r.args.Try) > 0 || slices.ContainsFunc(a.Devices, func(d RadioDevice) bool { return d.Planned })
	for _, s := range r.g.Storeys {
		if q.Coarse = overviewSteps; s.ID == a.Storey {
			q.Coarse = 0 // so that all numbers about this storey fit together
		}
		x := RadioStorey{ID: s.ID, Name: r.names(s.Names, s.Name, s.ID)}
		if len(r.g.Storeys) <= mostStoreys {
			for _, plan := range []bool{false, true} {
				if plan && !planned {
					continue
				}
				l, _, err := r.at(s.ID, plan)
				if err != nil {
					return err
				}
				c, err := l.Estimate(r.ctx, q)
				if err != nil {
					return err
				}
				if c.Sending == 0 || len(l.Rooms) == 0 {
					continue
				}
				if plan {
					x.Planned = &c.Shares
				} else {
					x.Now = &c.Shares
				}
			}
		}
		a.Storeys = append(a.Storeys, x)
	}
	return nil
}

func (r *radioWork) ways(a *RadioAnswer, l *radio.Level, q radio.Question) error {
	if !(math.Abs(r.args.At[0]) < 1e7 && math.Abs(r.args.At[1]) < 1e7) {
		return fault.New(fault.Usage, "at", "a number is out of range")
	}
	ways, err := l.WaysTo(q, r.args.At[0], r.args.At[1])
	if err != nil {
		return err
	}
	a.At = []RadioWay{}
	for _, w := range ways[:min(len(ways), mostWays)] {
		x := RadioWay{Device: l.Devices[w.Device].ID, Signal: w.Signal, AtMost: len(w.Unknown) > 0, Distance: math.Round(w.Distance/100) / 10, Through: []string{}}
		for _, i := range w.Barriers {
			x.Through = append(x.Through, r.wall(l.Barriers[i].ID))
		}
		a.At = append(a.At, x)
	}
	return nil
}

// notes says what limits this very result.
func (r *radioWork) notes(a *RadioAnswer, l *radio.Level, c *radio.Coverage, changed bool, unused int) {
	add := func(text string) { a.Notes = append(a.Notes, text) }
	if c.Sending == 0 {
		add(r.say("No device has figures for this network, so nothing can be computed."))
		return
	}
	if slices.ContainsFunc(l.Devices, func(d radio.Device) bool { _, ok := d.Radiated[r.band.ID]; return ok && d.Cautious }) {
		add(r.say("For some devices nobody has said whether the power contains the gain of the antenna. The gain is not added there."))
	}
	if len(l.Left) > 0 {
		add(r.say("How high a storey lies is not known. Devices on other storeys are left out."))
	}
	var open []string
	for _, x := range l.Touching {
		if x.Storey == a.Storey {
			open = append(open, r.say("%s and %s", r.roomName(x.One), r.roomName(x.Other)))
		}
	}
	if n := len(open); n > 0 {
		names := strings.Join(open[:min(n, mostNamed)], "; ")
		if n > mostNamed {
			names += " …"
		}
		add(r.say("No wall is entered between these rooms, and they touch. The map counts them as one open space: %s.", names))
	}
	if n := len(l.Endless); n > 0 {
		add(r.say("How high some walls go is not known, for example because the roof is not entered. They count up to the next storey."))
	}
	if r.lowRoof() {
		add(r.say("A roof between a low and a high part of the building is not counted. A signal that goes through it is probably weaker."))
	}
	if unused > 0 {
		add(r.say("%s measured signals do not count, for example because the device hangs somewhere else now.", strconv.Itoa(unused)))
	}
	if a.Measured == nil && unused > 0 {
		// said above
	} else if a.Measured == nil {
		add(r.say("Nothing has been measured yet, so nobody knows how well this fits."))
	} else if a.Measured.Dropped {
		add(r.say("The measured signals do not change the map: a correction from them would fit worse at other places."))
	} else if !changed {
		add(r.say("The measured signals do not change the map yet. That takes three at different places, behind the same kind of wall or in clear sight."))
	}
	add(r.say("Devices often send with less than the maximum of their data sheet. The rules of the country limit it, and so do settings."))
}

func (r *radioWork) roomName(id string) string {
	for _, x := range r.g.Rooms {
		if x.ID == id {
			return r.names(x.Names, x.Name, x.ID)
		}
	}
	return harmlessText(id)
}

// lowRoof says whether a roof lies lower than the highest storey, so that a way can go through it into the house.
func (r *radioWork) lowRoof() bool {
	var top *float64
	for _, s := range r.g.Storeys {
		if s.Elevation.Value != nil {
			top = s.Elevation.Value
		}
	}
	return top != nil && slices.ContainsFunc(r.g.Roofs, func(roof *geometry.Roof) bool {
		high := math.Inf(-1)
		for _, p := range roof.Planes {
			for _, at := range p.Ring {
				high = max(high, at[2])
			}
		}
		return !math.IsInf(high, -1) && high < *top+radioHeight
	})
}

// spread gives a room the places at its edge, whose middle lies in a wall or in the next room, with the value of the
// place beside them. That is only for the picture, which is cut to the room: the shares count without them.
func spread(c *radio.Coverage, room int) map[int]radio.Cell {
	cells := map[int]radio.Cell{}
	for i, x := range c.Cells {
		if x.Class != radio.Outside && x.Room == room {
			cells[i] = x
		}
	}
	for range 2 { // corners take two steps
		before := maps.Clone(cells)
		for _, i := range slices.Sorted(maps.Keys(before)) {
			for _, step := range [][2]int{{0, -1}, {0, 1}, {-1, 0}, {1, 0}} {
				row, col := i/c.Cols+step[0], i%c.Cols+step[1]
				if row < 0 || row >= c.Rows || col < 0 || col >= c.Cols {
					continue
				}
				if _, ok := cells[row*c.Cols+col]; !ok {
					cells[row*c.Cols+col] = before[i]
				}
			}
		}
	}
	return cells
}

func drawn(l *radio.Level, c *radio.Coverage) *RadioMap {
	m := &RadioMap{Step: c.Step, From: c.From, Cols: c.Cols, Rows: c.Rows, Runs: [][5]int{}, Rooms: make([][][]float64, len(l.Rooms)), Names: []string{}}
	for _, d := range l.Devices {
		m.Names = append(m.Names, harmlessText(d.Name))
	}
	for room, x := range l.Rooms {
		for _, p := range x.Ring {
			m.Rooms[room] = append(m.Rooms[room], []float64{p[0], p[1]})
		}
		cells := spread(c, room)
		for _, i := range slices.Sorted(maps.Keys(cells)) {
			n, row, col, class := len(m.Runs)-1, i/c.Cols, i%c.Cols, int(cells[i].Class)
			if n >= 0 && m.Runs[n][0] == row && m.Runs[n][1]+m.Runs[n][2] == col && m.Runs[n][3] == class && m.Runs[n][4] == room {
				m.Runs[n][2]++
			} else {
				m.Runs = append(m.Runs, [5]int{row, col, 1, class, room})
			}
		}
	}
	var cells strings.Builder
	for i, x := range c.Cells {
		if i > 0 {
			cells.WriteByte(',')
		}
		if x.Class != radio.Outside {
			fmt.Fprintf(&cells, "%.0f/%d/%d/%d/%d", x.Signal, x.Device, x.Walls, x.Class, x.Room)
		}
	}
	m.Cell = cells.String()
	return m
}
