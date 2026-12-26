package planning

import (
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/radio"
)

// RadioData is what a data sheet says about a device that sends. Nothing of it is made up here: a figure that is
// missing gives no result.
type RadioData struct {
	Bands  []RadioBand `json:"bands,omitempty" jsonschema:"for a device that sends (net:access_point, net:border_router, net:radio_node): its figures for each band, from its data sheet"`
	Meant  string      `json:"power_is,omitempty" jsonschema:"how the data sheet means the power: conducted (without the gain of the antenna) or eirp (the gain is in it). Leave it out when it does not say; then the gain is not added, and an older answer goes"`
	Uplink string      `json:"uplink,omitempty" jsonschema:"cable, or radio for a repeater that gets its own connection by radio"`
	Same   string      `json:"same_as,omitempty" jsonschema:"id of a device of the same model in this building: its bands, power_is and radio_source are taken, so leave those out"`
	Source string      `json:"radio_source,omitempty" jsonschema:"where the figures come from, such as data sheet of March 2026, maximum of the hardware; needed with bands"`
}

// RadioBand are the figures for one band.
type RadioBand struct {
	Band  string   `json:"band" jsonschema:"wlan_24, wlan_5, wlan_6 or thread"`
	Power *float64 `json:"power,omitempty" jsonschema:"transmit power in dBm; left out: it is not known any more"`
	Gain  *float64 `json:"gain,omitempty" jsonschema:"gain of the antenna in dBi"`
}

// Radio changes what the radio map is computed from.
type Radio struct {
	Device string `json:"device,omitempty" jsonschema:"id of a device whose figures these are"`
	RadioData
	Losses   []RadioLoss   `json:"losses,omitempty" jsonschema:"what kinds of walls, openings and floors take, only as the person or a source they name says"`
	Measured []RadioSignal `json:"measured,omitempty" jsonschema:"signals the person has read off on site"`
	Forget   []string      `json:"forget,omitempty" jsonschema:"ids of measured signals that were wrong"`
}

// RadioLoss is what one kind of wall takes, or one single wall.
type RadioLoss struct {
	Barrier string   `json:"barrier" jsonschema:"id of a kind as radio_coverage lists them under kinds, or of a single wall or opening"`
	Range   string   `json:"range" jsonschema:"2.4, 5 or 6 (GHz); thread belongs to 2.4"`
	DB      *float64 `json:"db,omitempty" jsonschema:"dB, 0 to 60; left out: not known any more"`
	Source  string   `json:"source,omitempty" jsonschema:"where the value comes from"`
}

// RadioSignal is one measured value.
type RadioSignal struct {
	Device string  `json:"device" jsonschema:"id of the device that was received"`
	Band   string  `json:"band" jsonschema:"wlan_24, wlan_5, wlan_6 or thread"`
	Storey string  `json:"storey"`
	X      float64 `json:"x" jsonschema:"mm, in the plan coordinates of the building"`
	Y      float64 `json:"y" jsonschema:"mm"`
	Height float64 `json:"height" jsonschema:"mm above the floor at which the phone or laptop was held"`
	Signal float64 `json:"signal" jsonschema:"dBm as shown, such as -67, not percent or bars"`
}

const (
	radioFile    = "model/radio.yaml"
	radioJournal = "observations/radio.jsonl"
	maxSource    = 300
	mostSignals  = 200 // in one change
)

func (e *editor) radio(r *Radio, done *Done) error {
	given := r.Device != "" || r.Same != "" || len(r.Bands) > 0 || r.Uplink != "" || r.Meant != ""
	if !given && len(r.Losses)+len(r.Measured)+len(r.Forget) == 0 {
		return fault.New(fault.Usage, "radio", "nothing to change")
	}
	if given {
		n := e.b.Node(r.Device)
		if n == nil {
			return fault.New(fault.Ref, r.Device, "there is no such device")
		}
		if err := e.radioData(n.ID, n.Type, r.RadioData); err != nil {
			return err
		}
	}
	if err := e.radioLosses(r.Losses); err != nil {
		return err
	}
	if len(r.Measured)+len(r.Forget) > mostSignals {
		return fault.New(fault.Limit, "measured", "at most %d at once", mostSignals)
	}
	if len(r.Measured) > 0 {
		if err := room(e.b, len(r.Measured)); err != nil {
			return err
		}
	}
	if given && slices.ContainsFunc(r.Measured, func(s RadioSignal) bool { return s.Device == r.Device }) {
		return errTogether(r.Device)
	}
	for _, s := range r.Measured {
		if err := e.signal(s, done); err != nil {
			return err
		}
	}
	return e.unsay(r.Forget, done)
}

// radioData records the figures of a device as properties, so that they have a source and a date.
func (e *editor) radioData(id, kind string, r RadioData) error {
	if len(r.Bands) == 0 && r.Uplink == "" && r.Meant == "" && r.Same == "" {
		return nil
	}
	if !radio.Sends(kind) {
		return fault.New(fault.Usage, id, "only access points, border routers and repeaters have radio data")
	}
	if r.Same != "" {
		if len(r.Bands) > 0 || r.Meant != "" || r.Source != "" {
			return fault.New(fault.Usage, "same_as", "give either the figures or a device they are the same as, not both")
		}
		if err := e.same(&r); err != nil {
			return err
		}
	}
	source := strings.TrimSpace(r.Source)
	if len(r.Bands) > 0 && source == "" || utf8.RuneCountInString(source) > maxSource {
		return fault.New(fault.Usage, "radio_source", "say where the figures come from, in at most %d letters", maxSource)
	}
	set := func(param string, value any) error {
		return e.observe(map[string]any{"kind": "property", "target": id, "param": param, "value": value, "source": "statement"})
	}
	figure := func(param string, v *float64) error {
		if v == nil {
			return set(param, nil)
		}
		p, _ := e.b.Registry.Property(param)
		if math.IsNaN(*v) || p.Min != nil && *v < *p.Min || p.Max != nil && *v > *p.Max {
			return fault.New(fault.Usage, param, "a power in dBm or a gain in dBi is out of range")
		}
		return set(param, math.Round(*v*10)/10)
	}
	seen := map[string]bool{}
	for _, b := range r.Bands {
		if _, ok := radio.BandOf(b.Band); !ok || seen[b.Band] {
			return fault.New(fault.Usage, "band", "give each band once: wlan_24, wlan_5, wlan_6 or thread")
		}
		seen[b.Band] = true
		if err := figure(radio.PowerKey(b.Band), b.Power); err != nil {
			return err
		}
		if err := figure(radio.GainKey(b.Band), b.Gain); err != nil {
			return err
		}
	}
	if len(r.Bands) > 0 || r.Meant != "" {
		switch r.Meant {
		case radio.Conducted, radio.EIRP:
			if err := set(radio.MeantKey, r.Meant); err != nil {
				return err
			}
		case "":
			if err := set(radio.MeantKey, nil); err != nil {
				return err
			}
		default:
			return fault.New(fault.Usage, "power_is", "has to be conducted or eirp")
		}
	}
	if r.Uplink != "" {
		if r.Uplink != "cable" && r.Uplink != "radio" {
			return fault.New(fault.Usage, "uplink", "has to be cable or radio")
		}
		if err := set(radio.UplinkKey, r.Uplink); err != nil {
			return err
		}
	}
	if source != "" {
		return set(radio.SourceKey, source)
	}
	return nil
}

// same takes the figures of another device of the same model, with their source.
func (e *editor) same(r *RadioData) error {
	i := slices.IndexFunc(e.nodes(), func(n *geometry.Node) bool { return n.ID == r.Same })
	if i < 0 {
		return fault.New(fault.Ref, r.Same, "there is no such device")
	}
	props := e.nodes()[i].Props
	for _, b := range radio.Bands() {
		x := RadioBand{Band: b.ID}
		for key, to := range map[string]**float64{radio.PowerKey(b.ID): &x.Power, radio.GainKey(b.ID): &x.Gain} {
			if v, ok := props[key].(float64); ok {
				*to = &v
			}
		}
		if x.Power != nil || x.Gain != nil {
			r.Bands = append(r.Bands, x)
		}
	}
	r.Meant, _ = props[radio.MeantKey].(string)
	r.Source, _ = props[radio.SourceKey].(string)
	if len(r.Bands) == 0 || r.Source == "" {
		return fault.New(fault.Usage, r.Same, "this device has no radio data to take over")
	}
	return nil
}

func (e *editor) nodes() []*geometry.Node { return nodesOf(e.g) }

func nodesOf(g *geometry.Geometry) (all []*geometry.Node) {
	for _, s := range g.Systems {
		all = append(all, s.Nodes...)
	}
	return all
}

func (e *editor) radioLosses(losses []RadioLoss) error {
	if len(losses) == 0 {
		return nil
	}
	all := slices.Clone(e.b.RadioLosses)
	seen := map[string]bool{}
	for _, l := range losses {
		l.Source, l.Barrier = strings.TrimSpace(l.Source), strings.TrimSpace(l.Barrier)
		if seen[l.Barrier+"\n"+l.Range] {
			return fault.New(fault.Usage, l.Barrier, "give each kind of wall once for a range")
		}
		seen[l.Barrier+"\n"+l.Range] = true
		if l.Barrier == "" || utf8.RuneCountInString(l.Barrier) > 200 || !slices.Contains([]string{"2.4", "5", "6"}, l.Range) {
			return fault.New(fault.Usage, "losses", "a loss needs a kind of wall and a range of 2.4, 5 or 6")
		}
		all = slices.DeleteFunc(all, func(o building.RadioLoss) bool { return o.Barrier == l.Barrier && o.Range == l.Range })
		if l.DB == nil {
			continue
		}
		if !(*l.DB >= 0 && *l.DB <= 60) {
			return fault.New(fault.Usage, l.Barrier, "a loss is between 0 and 60 dB")
		}
		if l.Source == "" || utf8.RuneCountInString(l.Source) > maxSource {
			return fault.New(fault.Usage, l.Barrier, "say where the loss comes from, in at most %d letters", maxSource)
		}
		all = append(all, building.RadioLoss{Barrier: l.Barrier, Range: l.Range, DB: math.Round(*l.DB*10) / 10, Source: l.Source, Date: e.day})
	}
	slices.SortFunc(all, func(a, b building.RadioLoss) int {
		return strings.Compare(a.Barrier+"\n"+a.Range, b.Barrier+"\n"+b.Range)
	})
	if e.files[radioFile] == nil {
		root, err := canon.FromValue(map[string]any{"losses": []any{}})
		if err != nil {
			return err
		}
		e.roots[radioFile] = root
	}
	root, err := e.root(radioFile)
	if err != nil {
		return err
	}
	list := &canon.Node{Kind: canon.List}
	for _, l := range all {
		node, err := canon.FromValue(l)
		if err != nil {
			return err
		}
		list.Items = append(list.Items, node)
	}
	root.Set("losses", list)
	return nil
}

// signal records a measured value as what it is: an observation with a place and the device that was received.
func (e *editor) signal(s RadioSignal, done *Done) error {
	sender, err := heard(e.b, e.g, s)
	if err != nil {
		return err
	}
	id := e.next("o-radio-")
	node, err := canon.FromValue(map[string]any{"sender": sender, "id": id, "kind": "signal", "target": s.Device, "param": s.Band, "value": math.Round(s.Signal*10) / 10,
		"place": map[string]any{"storey": s.Storey, "x": math.Round(s.X), "y": math.Round(s.Y)}, "height": math.Round(s.Height), "source": "survey", "time": e.day})
	if err != nil {
		return err
	}
	e.files[radioJournal] = append(slices.Clone(e.files[radioJournal]), canon.JSONL([]*canon.Node{node})...)
	done.Created = append(done.Created, id)
	return nil
}

// Heard checks measured signals among rows that somebody wants to add, as strictly as those of a change of the plan,
// and writes down in each where the device hangs and what it sends with. Nobody else can say that: a signal with a
// sender of its own is refused. A row the format refuses anyway is left to it.
func Heard(b *building.Building, g *geometry.Geometry, rows []*canon.Node) error {
	devices, changed, count := map[string]bool{}, map[string]bool{}, 0
	for _, row := range rows {
		if text(row, "kind") != "signal" {
			changed[text(row, "target")] = true
			continue
		}
		var r struct {
			Target, Param string
			Value, Height *float64
			Place         *observation.Place
		}
		if row.Get("sender") != nil {
			return fault.New(fault.Usage, "sender", "leave sender out: it is filled in with where the device hangs and what it sends with now")
		}
		if err := row.Decode(&r); err != nil || r.Value == nil || r.Height == nil || r.Place == nil {
			continue
		}
		sender, err := heard(b, g, RadioSignal{Device: r.Target, Band: r.Param, Storey: r.Place.Storey, X: r.Place.X, Y: r.Place.Y, Height: *r.Height, Signal: *r.Value})
		if err != nil {
			return err
		}
		node, err := canon.FromValue(sender)
		if err != nil {
			return err
		}
		row.Set("sender", node)
		devices[r.Target] = true
		count++
	}
	for id := range devices {
		if changed[id] {
			return errTogether(id)
		}
	}
	if count == 0 {
		return nil
	}
	return room(b, count)
}

// errTogether: what a device sent with when it was measured has to be known before the signal is.
func errTogether(id string) error {
	return fault.New(fault.Usage, id, "store the figures or the place of this device first, and its measured signals after that")
}

// room says whether so many more signals fit into the building.
func room(b *building.Building, more int) error {
	for _, o := range b.Observations {
		if o.Kind == observation.Signal {
			more++
		}
	}
	if more > radio.MaxMeasured {
		return fault.New(fault.Limit, "measured", "more than %d measured values", radio.MaxMeasured)
	}
	return nil
}

// heard says whether a signal can have been read off, and returns where its device hangs and what it sends with. Once
// one of them has changed, the signal says nothing about the device any more.
func heard(b *building.Building, g *geometry.Geometry, s RadioSignal) (sender map[string]any, err error) {
	n := b.Node(s.Device)
	if n == nil || !radio.Sends(n.Type) || n.State == building.Removed {
		return nil, fault.New(fault.Ref, s.Device, "there is no such device that sends")
	}
	if n.State == building.Planned {
		return nil, fault.New(fault.Usage, s.Device, "a device that is only planned cannot be measured")
	}
	if _, ok := radio.BandOf(s.Band); !ok {
		return nil, fault.New(fault.Usage, "band", "give each band once: wlan_24, wlan_5, wlan_6 or thread")
	}
	if !(s.Signal >= -120 && s.Signal <= 0) {
		return nil, fault.New(fault.Usage, "signal", "a signal is a number in dBm between -120 and 0, such as -67")
	}
	if !(s.Height >= 0 && s.Height <= 5000) || !(math.Abs(s.X) < 1e7 && math.Abs(s.Y) < 1e7) {
		return nil, fault.New(fault.Usage, "", "a number is out of range")
	}
	if !slices.ContainsFunc(g.Rooms, func(r *geometry.Room) bool {
		return r.Storey == s.Storey && r.State != building.Removed && r.Polygon.Contains([2]float64{s.X, s.Y})
	}) {
		return nil, fault.New(fault.Usage, s.Storey, "this place is in no room")
	}
	nodes := nodesOf(g)
	i := slices.IndexFunc(nodes, func(n *geometry.Node) bool { return n.ID == s.Device })
	if i < 0 || !nodes[i].Determined || nodes[i].Storey == "" {
		return nil, fault.New(fault.Usage, s.Device, "where this device hangs is not known, so its signal says nothing")
	}
	radiated, _, _ := radio.Radiated(nodes[i].Props)
	power, ok := radiated[s.Band]
	if !ok {
		return nil, fault.New(fault.Usage, s.Device, "enter first what this device sends with in this network; without it a measured signal says nothing")
	}
	at := nodes[i].Position
	sender = map[string]any{"storey": nodes[i].Storey, "x": math.Round(at[0]), "y": math.Round(at[1]), "radiated": power}
	if floor := radio.FloorOf(g, nodes[i].Storey); floor != nil {
		sender["height"] = math.Round(at[2] - *floor)
	}
	return sender, nil
}

// unsay takes measured signals out; the version before keeps them.
func (e *editor) unsay(ids []string, done *Done) error {
	for _, id := range ids {
		found := false
		for _, name := range e.names("observations/", ".jsonl") {
			nodes, _, err := canon.ParseJSONL(e.files[name], name)
			if err != nil {
				return err
			}
			kept := slices.DeleteFunc(slices.Clone(nodes), func(n *canon.Node) bool { return text(n, "id") == id && text(n, "kind") == "signal" })
			if len(kept) == len(nodes) {
				continue
			}
			found = true
			if len(kept) == 0 {
				delete(e.files, name)
			} else {
				e.files[name] = canon.JSONL(kept)
			}
		}
		if !found {
			return fault.New(fault.Ref, id, "there is no measured signal of this id")
		}
		done.Removed = append(done.Removed, id)
	}
	return nil
}
