package web

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
	"github.com/layer87-labs/nosquare/planning"
	"github.com/layer87-labs/nosquare/radio"
)

// How far WLAN and other home networks reach: a map of one storey, what is missing for it, and measured signals. It
// works without a script; the script only lets somebody tap a place instead of choosing a room.

type radioData struct {
	Building       store.Building
	A              *survey.RadioAnswer
	Changed        bool
	Storeys, Bands []solarSide
	Now, Raw       bool
	Query          string // of this view, for the forms
	Picture        *radioPicture
	Good           string // the first sentence: how much is good
	Shares         []radioShare
	Uncorrected    string
	Table          []radioRow
	WithPlan       bool // the table has a second column
	WithNow        bool // and a first one
	OpenShares     bool // some of a storey is unknown, so the table has a column for it
	OpenHint       string
	Invented       bool        // the building is an example, and nobody shall take its values for real ones
	Missing        []radioKind // what is not in the model
	Unused         []radioSignal
	AllUnused      int
	Exists         bool // the device to enter is probably there already: it is the first one that sends
	Range          string
	Measurable     []solarSide // devices that are there
	Asked, Known   []radioKind
	Here, Others   []radioDevice
	Signals        []radioSignal
	Compared       []string
	Walls          []radioWall
	Places         []solarSide // the middle of every room, for those without a script
	Fields         []radioFigure
	Same           []solarSide // devices whose figures another one can take
	Limits         [2]string
	Height         string
	Words          string
}

type radioShare struct{ Class, Name, Share string }

type radioRow struct {
	Name   string
	Link   string
	Chosen bool
	Now    []string
	Plan   []string
}

type radioKind struct {
	survey.RadioKind
	Value, Told, Open string
	At                int // counts through both lists, as the form does
}

type radioWall struct {
	survey.OddOne
	Told string // the loss as a person writes it
}

type radioDevice struct {
	survey.RadioDevice
	Number int
	Told   string // what it sends with
	Fields []radioFigure
}

type radioFigure struct {
	Band, Name, Power, Gain string
	Shown                   bool // the band that is looked at; the others are under More
}

type radioSignal struct {
	survey.RadioMeasured
	Told, Why string
}

type radioPicture struct {
	Box     string
	Wide    bool
	Hatch   float64
	Line    float64
	Half    float64
	Floor   string
	Rooms   []radioRoom
	Paths   []solarPath
	Devices []radioMark
	Signals []radioMark
	Size    float64
	Cells   string // for the script
}

// radioRoom is the colours of a room, which end at its walls.
type radioRoom struct {
	Clip  string
	Areas []solarPath
}

type radioMark struct {
	X, Y, R, T float64 // T: where its text stands
	Text       string
	Planned    bool
}

const (
	muchUnknown    = 0.1 // from this part of a storey on, the first sentence says that it is not known
	inventedSource = "invented for this example"
)

var radioClasses = map[int]string{int(radio.Good): "good", int(radio.Weak): "weak", int(radio.None): "none", int(radio.Unknown): "unknown"}

// drawRadio draws the storey with the map under its walls.
func drawRadio(a *survey.RadioAnswer, numbers map[string]int, now bool) *radioPicture {
	if a.Floor == nil || a.Map == nil || len(a.Floor.Rooms) == 0 {
		return nil
	}
	low, high := [2]float64{math.Inf(1), math.Inf(1)}, [2]float64{math.Inf(-1), math.Inf(-1)}
	see := func(ring [][]float64) {
		for _, p := range ring {
			for n := range 2 {
				low[n], high[n] = min(low[n], p[n]), max(high[n], p[n])
			}
		}
	}
	for _, r := range a.Floor.Rooms {
		see(r.Polygon)
	}
	for _, w := range a.Floor.Walls {
		see(w)
	}
	width, height := high[0]-low[0], high[1]-low[1]
	size := math.Max(width, height)
	margin := size / 60
	p := &radioPicture{Box: fmt.Sprintf("%.0f %.0f %.0f %.0f", -margin, -margin, width+2*margin, height+2*margin), Wide: width > 1.6*height, Size: size / 62}
	if width > 1.6*height {
		p.Size = height / 26
	}
	p.Hatch = p.Size * 0.9
	p.Line, p.Half = p.Hatch/4, p.Hatch/2
	line := func(ring [][]float64) string {
		points := make([][2]float64, len(ring))
		for i, at := range ring {
			points[i] = [2]float64{at[0] - low[0], high[1] - at[1]}
		}
		return outline(points)
	}
	var rooms strings.Builder
	for _, r := range a.Floor.Rooms {
		if len(r.Polygon) > 2 {
			rooms.WriteString(line(r.Polygon))
		}
	}
	p.Floor = rooms.String()
	if a.Shares != nil {
		rooms := make([]radioRoom, len(a.Map.Rooms))
		for i, ring := range a.Map.Rooms {
			if len(ring) > 2 {
				rooms[i].Clip = line(ring)
			}
		}
		areas := map[[2]int]*strings.Builder{}
		for _, r := range a.Map.Runs {
			key := [2]int{r[4], r[3]}
			if areas[key] == nil {
				areas[key] = &strings.Builder{}
			}
			w := float64(r[2]) * a.Map.Step
			fmt.Fprintf(areas[key], "M%.0f %.0fh%.0fv%.0fh%.0fz", a.Map.From[0]+float64(r[1])*a.Map.Step-low[0], high[1]-a.Map.From[1]-float64(r[0]+1)*a.Map.Step, w, a.Map.Step, -w)
		}
		for room := range rooms {
			for class := range 5 {
				if x := areas[[2]int{room, class}]; x != nil {
					rooms[room].Areas = append(rooms[room].Areas, solarPath{radioClasses[class], x.String()})
				}
			}
			if rooms[room].Clip != "" && len(rooms[room].Areas) > 0 {
				p.Rooms = append(p.Rooms, rooms[room])
			}
		}
	}
	for _, w := range a.Floor.Walls {
		if len(w) > 2 {
			p.Paths = append(p.Paths, solarPath{"wall", line(w)})
		}
	}
	for _, o := range a.Floor.Openings {
		p.Paths = append(p.Paths, solarPath{"opening", line(o.Polygon)})
	}
	for _, d := range a.Devices {
		if d.Storey == a.Storey && d.Problem == "" && !(now && d.Planned) {
			x, y := d.X-low[0], high[1]-d.Y
			p.Devices = append(p.Devices, radioMark{X: x, Y: y, R: p.Size, T: y, Text: strconv.Itoa(numbers[d.ID]), Planned: d.Planned})
		}
	}
	for _, m := range a.Points {
		x, y := m.X-low[0], high[1]-m.Y
		p.Signals = append(p.Signals, radioMark{X: x, Y: y, R: p.Size / 3, T: y - p.Size, Text: strings.ReplaceAll(strconv.FormatFloat(m.Signal, 'f', 0, 64), "-", "−")})
	}
	cells, _ := json.Marshal(map[string]any{"rooms": a.Map.Rooms, "step": a.Map.Step, "from": a.Map.From, "cols": a.Map.Cols, "rows": a.Map.Rows, "low": low, "high": high, "devices": a.Map.Names, "cells": a.Map.Cell})
	p.Cells = string(cells)
	return p
}

func (s *Server) radioPage(w http.ResponseWriter, r *http.Request, c *call) error {
	b, err := s.readable(r, c)
	if err != nil {
		return err
	}
	query := r.URL.Query()
	args := survey.RadioArgs{Storey: line(query.Get("storey"), 200), Band: line(query.Get("band"), 20), Now: query.Get("now") != "", Raw: query.Get("raw") != ""}
	for name, to := range map[string]**float64{"good": &args.Good, "weak": &args.Weak} {
		if *to, err = typed(strings.ReplaceAll(query.Get(name), "−", "-")); err != nil {
			return err
		}
	}
	if args.Height, err = centimetres(query.Get("height")); err != nil {
		return err
	}
	data, err := json.Marshal(args)
	if err != nil {
		return err
	}
	result, err := s.Pool.DeriveFrom(r.Context(), c.person.ID, s.work(r.Context(), c, b.ID, b.HeadID, survey.Tool{Name: survey.ToolRadioPage, Args: data}, false))
	if err != nil {
		return err
	}
	var a survey.RadioAnswer
	if err := json.Unmarshal(result.Answer, &a); err != nil {
		return err
	}
	s.render(w, c, http.StatusOK, "radio", "radio.title", radioView(c.language, b, &a, args, query.Get("saved") != ""))
	return nil
}

func radioView(language string, b store.Building, a *survey.RadioAnswer, args survey.RadioArgs, changed bool) radioData {
	t := func(key string, pairs ...string) string { return i18n.T(language, "radio."+key, pairs...) }
	number := func(v float64) string {
		text := strings.ReplaceAll(strconv.FormatFloat(v, 'f', -1, 64), "-", "−")
		if language == "de" {
			text = strings.ReplaceAll(text, ".", ",")
		}
		return text
	}
	whole := func(v float64) string { return number(math.Round(v)) }
	share := func(v float64) string { // a little is not nothing, and nearly all is not all
		switch p := math.Round(v * 100); {
		case p == 0 && v > 0:
			return "< 1 %"
		case p == 100 && v < 1:
			return "> 99 %"
		default:
			return whole(p) + " %"
		}
	}
	d := radioData{Building: b, A: a, Changed: changed, Now: args.Now, Raw: args.Raw, Limits: [2]string{number(a.Good), number(a.Weak)}, Height: number(a.Height / 10)}
	view := func(storey string) string {
		v := url.Values{"storey": {storey}, "band": {a.Band}}
		if args.Now {
			v.Set("now", "1")
		}
		if args.Raw {
			v.Set("raw", "1")
		}
		for name, x := range map[string]*float64{"good": args.Good, "weak": args.Weak} {
			if x != nil {
				v.Set(name, strconv.FormatFloat(*x, 'f', -1, 64))
			}
		}
		if args.Height != nil {
			v.Set("height", strconv.FormatFloat(*args.Height/10, 'f', -1, 64))
		}
		return v.Encode()
	}
	d.Query = view(a.Storey)
	address := "/buildings/" + b.ID + "/radio?"
	numbers := map[string]int{}
	names := map[string]string{}
	bands := map[string]string{}
	for _, x := range a.Bands {
		d.Bands = append(d.Bands, solarSide{x.Type, x.Name, x.Type == a.Band})
		bands[x.Type] = x.Name
		d.Fields = append(d.Fields, radioFigure{Band: x.Type, Name: x.Name, Shown: x.Type == a.Band})
	}
	parts := func(s *radio.Shares) []string {
		if s == nil {
			return nil
		}
		return []string{share(s.Good), share(s.Weak), share(s.None), share(s.Unknown)}
	}
	storeyName := map[string]string{}
	for _, x := range a.Storeys {
		storeyName[x.ID] = x.Name
		d.Storeys = append(d.Storeys, solarSide{x.ID, x.Name, x.ID == a.Storey})
		d.Table = append(d.Table, radioRow{x.Name, address + view(x.ID), x.ID == a.Storey, parts(x.Now), parts(x.Planned)})
		d.WithPlan, d.WithNow = d.WithPlan || x.Planned != nil, d.WithNow || x.Now != nil
		for _, y := range []*radio.Shares{x.Now, x.Planned} {
			d.OpenShares = d.OpenShares || y != nil && y.Unknown > 0
		}
	}
	slices.Reverse(d.Table) // as the house stands
	if a.Shares != nil {
		usual, _ := radio.BandOf(a.Band)
		for i, text := range parts(a.Shares) {
			class := []string{"good", "weak", "none", "unknown"}[i]
			name := t(class)
			if class == "good" && a.Good != usual.Good {
				name += " " + t("own_good", "n", number(a.Good))
			}
			if class == "none" && a.Weak != usual.Weak {
				name += " " + t("own_weak", "n", number(a.Weak))
			}
			if class != "unknown" || a.Shares.Unknown > 0 {
				d.Shares = append(d.Shares, radioShare{class, name, text})
			}
		}
		d.Good = t("shares", "good", d.Shares[0].Share, "storey", storeyName[a.Storey])
		if a.Shares.Unknown >= muchUnknown {
			d.Good = t("shares_open", "good", d.Shares[0].Share, "unknown", share(a.Shares.Unknown), "storey", storeyName[a.Storey])
		}
		if a.Uncorr != nil {
			d.Uncorrected = t("uncorrected", "n", share(a.Uncorr.Good))
		}
	}
	source := func(text string) string { // what the example says of itself is said in the language of the page
		if text == inventedSource {
			d.Invented = true
			return t("invented_source")
		}
		return text
	}
	d.Exists = !slices.ContainsFunc(a.Devices, func(x survey.RadioDevice) bool { return x.Problem == "" })
	models := map[string]bool{}
	for _, x := range a.Devices {
		numbers[x.ID] = len(numbers) + 1
		names[x.ID] = x.Name
		e := radioDevice{RadioDevice: x, Number: numbers[x.ID], Fields: slices.Clone(d.Fields)}
		for i := range e.Fields {
			for _, f := range x.Figures {
				if f.Band == e.Fields[i].Band {
					if f.Power != nil {
						e.Fields[i].Power = number(*f.Power)
					}
					if f.Gain != nil {
						e.Fields[i].Gain = number(*f.Gain)
					}
				}
			}
		}
		if !x.Planned && x.Problem == "" {
			d.Measurable = append(d.Measurable, solarSide{Value: x.ID, Name: x.Name})
		}
		if len(x.Figures) > 0 && x.Source != "" {
			if figures, _ := json.Marshal([]any{x.Figures, x.Meant, x.Source}); !models[string(figures)] {
				models[string(figures)] = true
				d.Same = append(d.Same, solarSide{Value: x.ID, Name: x.Name})
			}
		}
		e.Source = source(x.Source)
		if x.Radiated != nil {
			e.Told = t("sends", "n", number(*x.Radiated))
		}
		if x.Storey == a.Storey {
			d.Here = append(d.Here, e)
		} else {
			d.Others = append(d.Others, e)
		}
	}
	for _, k := range a.Kinds {
		x := radioKind{RadioKind: k}
		if k.Loss != nil {
			x.Value = number(*k.Loss)
			x.Told = t("loss_told", "n", x.Value, "source", source(k.Source))
		}
		if k.Measured != nil {
			if x.Told != "" {
				x.Told += " · "
			}
			x.Told += t("loss_measured", "n", number(*k.Measured), "values", strconv.Itoa(k.Values))
			if k.AtLimit {
				x.Told += " " + t("at_limit")
			}
			if k.Loss != nil && *k.Measured < *k.Loss {
				x.Told += " " + t("loss_own")
			}
		}
		if k.Never {
			if k.Open > 0 {
				x.Open = t("open_part", "n", share(k.Open))
				d.Missing = append(d.Missing, x)
			}
			continue
		}
		if k.Gone {
			x.Told += " · " + t("gone")
		}
		if k.Loss == nil && k.Measured == nil && k.Open > 0 {
			x.Open = t("open_part", "n", share(k.Open))
			d.Asked = append(d.Asked, x)
		} else {
			if x.Told == "" {
				x.Told = t("unknown_loss")
			}
			d.Known = append(d.Known, x)
		}
	}
	for i := range d.Asked {
		d.Asked[i].At = i
	}
	for i := range d.Known {
		d.Known[i].At = len(d.Asked) + i
	}
	if len(d.Asked) > 0 {
		if d.OpenHint = t("open_hint"); len(d.Measurable) == 0 {
			d.OpenHint = t("open_hint_plan")
		}
	}
	if band, ok := radio.BandOf(a.Band); ok {
		d.Range = band.Range
	}
	if m := a.Measured; m != nil {
		if m.Before != nil {
			d.Compared = append(d.Compared, t("before", "values", strconv.Itoa(m.Values), "n", whole(*m.Before), "most", whole(*m.MostBefore)))
		}
		if m.Dropped {
			d.Compared = append(d.Compared, t("dropped", "n", whole(*m.After)))
		} else if m.After != nil {
			d.Compared = append(d.Compared, t("after", "n", whole(*m.After), "most", whole(*m.MostAfter)))
		}
		if m.Less > 0 {
			d.Compared = append(d.Compared, t("less", "n", whole(m.Less)))
		}
		for _, x := range m.Offsets {
			d.Compared = append(d.Compared, t("offset", "device", x.Name, "n", number(x.DB)))
		}
		if m.Rest != 0 {
			d.Compared = append(d.Compared, t("offset_rest", "n", number(-m.Rest)))
		}
		d.Compared = append(d.Compared, m.Odd...)
		for _, x := range m.Walls {
			d.Walls = append(d.Walls, radioWall{x, number(x.Loss)})
		}
	}
	for _, m := range a.Points {
		x := radioSignal{RadioMeasured: m, Told: number(m.Signal) + " dBm · " + names[m.Device]}
		if m.Expected != nil {
			key := "expected"
			if m.Repeats {
				key = "expected_repeater"
			}
			x.Told += " · " + t(key, "n", whole(*m.Expected))
		}
		d.Signals = append(d.Signals, x)
	}
	d.AllUnused = a.AllUnused
	for _, m := range a.Unused {
		x := radioSignal{RadioMeasured: m, Told: number(m.Signal) + " dBm", Why: m.Why}
		if names[m.Device] != "" {
			x.Told += " · " + names[m.Device]
		}
		d.Unused = append(d.Unused, x)
	}
	if a.Floor != nil && a.Map != nil {
		d.Places = roomPlaces(a)
	}
	d.Picture = drawRadio(a, numbers, args.Now)
	words := map[string]string{}
	for _, key := range []string{"here", "here_none", "here_open", "here_unknown", "here_outside", "walls_0", "walls_1", "walls_n", "tapped"} {
		words[key] = t(key)
	}
	if len(d.Asked) > 0 && len(d.Measurable) > 0 {
		for _, key := range []string{"here_open", "here_unknown"} {
			words[key] += " " + t("open_next")
		}
	}
	text, _ := json.Marshal(words)
	d.Words = string(text)
	return d
}

// roomPlaces gives a place in every room to those who cannot tap: the cell nearest to the middle of its corners.
func roomPlaces(a *survey.RadioAnswer) []solarSide {
	inside := func(ring [][]float64, x, y float64) bool {
		in := false
		for i, p := range ring {
			q := ring[(i+len(ring)-1)%len(ring)]
			if (p[1] > y) != (q[1] > y) && x < (q[0]-p[0])*(y-p[1])/(q[1]-p[1])+p[0] {
				in = !in
			}
		}
		return in
	}
	var result []solarSide
	for _, r := range a.Floor.Rooms {
		if len(r.Polygon) < 3 {
			continue
		}
		var x, y float64
		for _, p := range r.Polygon {
			x, y = x+p[0]/float64(len(r.Polygon)), y+p[1]/float64(len(r.Polygon))
		}
		if !inside(r.Polygon, x, y) {
			continue
		}
		result = append(result, solarSide{Value: fmt.Sprintf("%.0f %.0f", x, y), Name: r.Name})
	}
	return result
}

func (s *Server) writeRadio(w http.ResponseWriter, r *http.Request, c *call) error {
	b, err := s.writable(r, c)
	if err != nil {
		return err
	}
	if r.ContentLength < 0 {
		return &Problem{Status: http.StatusLengthRequired, Code: "E_LENGTH"}
	}
	leave, err := s.receive(w, r, c)
	if err != nil {
		return err
	}
	defer leave()
	if err := r.ParseForm(); err != nil {
		return broken(err)
	}
	if r.PostForm.Get("head") != b.HeadID {
		return store.ErrConflict
	}
	request, key, err := radioRequest(c.language, r.PostForm)
	if err != nil {
		return err
	}
	data, err := json.Marshal(request)
	if err != nil {
		return err
	}
	if err := s.storeWritten(r, c, b, i18n.T(c.language, key), survey.Tool{Name: survey.ToolPlanning, Args: data, Confirmed: true, Via: "browser"}, false); err != nil {
		return err
	}
	back := url.Values{"saved": {"1"}}
	for _, name := range []string{"storey", "band", "now", "raw", "good", "weak", "height"} {
		if v := line(r.URL.Query().Get(name), 200); v != "" {
			back.Set(name, v)
		}
	}
	return redirect(w, r, "/buildings/"+b.ID+"/radio?"+back.Encode())
}

func radioRequest(language string, form url.Values) (request planning.Request, message string, err error) {
	signed := func(name string) (*float64, error) { return typed(strings.ReplaceAll(form.Get(name), "−", "-")) }
	place := func() (x, y float64, err error) {
		a, b, _ := strings.Cut(form.Get("place"), " ")
		x, err1 := strconv.ParseFloat(a, 64)
		y, err2 := strconv.ParseFloat(b, 64)
		if err1 != nil || err2 != nil || !(math.Abs(x) < 1e7 && math.Abs(y) < 1e7) { // also NaN
			return 0, 0, &Problem{Status: http.StatusUnprocessableEntity, Code: "E_PLACE"}
		}
		return x, y, nil
	}
	figures := func() (planning.RadioData, error) {
		if same := form.Get("same"); same != "" {
			return planning.RadioData{Same: same, Uplink: form.Get("uplink")}, nil
		}
		data := planning.RadioData{Meant: form.Get("power_is"), Uplink: form.Get("uplink"), Source: form.Get("source")}
		if data.Source == i18n.T(language, "radio.invented_source") { // left as the page shows it
			data.Source = inventedSource
		}
		for _, b := range radio.Bands() {
			power, err := signed("power." + b.ID)
			if err != nil {
				return data, err
			}
			gain, err := signed("gain." + b.ID)
			if err != nil {
				return data, err
			}
			if power != nil || gain != nil || form.Get("had."+b.ID) != "" { // emptied: not known any more
				data.Bands = append(data.Bands, planning.RadioBand{Band: b.ID, Power: power, Gain: gain})
			}
		}
		return data, nil
	}
	request.Radio = &planning.Radio{}
	switch form.Get("do") {
	case "losses":
		for i, id := range form["barrier"] {
			name := strconv.Itoa(i)
			v, err := signed("db." + name)
			if err != nil {
				return request, "", err
			}
			if v == nil && form.Get("had."+name) == "" {
				continue
			}
			if v != nil && strings.TrimSpace(form.Get("db."+name)) == form.Get("had."+name) {
				continue // left as it was, with its own source
			}
			request.Radio.Losses = append(request.Radio.Losses, planning.RadioLoss{Barrier: id, Range: form.Get("range"), DB: v, Source: form.Get("source")})
		}
		return request, "radio.message_losses", nil
	case "wall":
		v, err := signed("db")
		if err != nil || v == nil {
			return request, "", &Problem{Status: http.StatusBadRequest, Code: "E_REQUEST"}
		}
		request.Radio.Losses = []planning.RadioLoss{{Barrier: form.Get("id"), Range: form.Get("range"), DB: v, Source: i18n.T(language, "radio.from_signals")}}
		return request, "radio.message_losses", nil
	case "figures":
		request.Radio.Device = form.Get("id")
		request.Radio.RadioData, err = figures()
		return request, "radio.message_figures", err
	case "device":
		x, y, err := place()
		if err != nil {
			return request, "", err
		}
		height, err := centimetres(form.Get("height"))
		if err != nil {
			return request, "", err
		}
		data, err := figures()
		request.Radio, request.Device = nil, &planning.Device{Type: form.Get("type"), Name: line(form.Get("name"), 80), RadioData: data, Exists: form.Get("exists") == "1",
			Place: planning.Place{Storey: form.Get("storey"), X: &x, Y: &y, Height: height}}
		if request.Device.Exists {
			return request, "radio.message_exists", err
		}
		return request, "planning.message_device", err
	case "remove":
		request.Radio, request.Remove = nil, []string{form.Get("id")}
		return request, "planning.message_remove", nil
	case "signal":
		x, y, err := place()
		if err != nil {
			return request, "", err
		}
		height, err := centimetres(form.Get("height"))
		if err != nil {
			return request, "", err
		}
		v, err := signed("signal")
		if err != nil {
			return request, "", err
		}
		if v == nil || height == nil {
			return request, "", &Problem{Status: http.StatusUnprocessableEntity, Code: "E_NUMBER", Args: []string{"value", ""}}
		}
		if *v > 0 {
			*v = -*v // nobody types the sign on a phone
		}
		request.Radio.Measured = []planning.RadioSignal{{Device: form.Get("id"), Band: form.Get("band"), Storey: form.Get("storey"), X: x, Y: y, Height: *height, Signal: *v}}
		return request, "radio.message_signal", nil
	case "forget":
		request.Radio.Forget = []string{form.Get("id")}
		return request, "radio.message_forget", nil
	}
	return request, "", &Problem{Status: http.StatusBadRequest, Code: "E_REQUEST"}
}

// Figures gives a form for the data of a device the words of the page.
func (v View) Figures(d radioDevice) any {
	return struct {
		Page   View
		Device radioDevice
	}{v, d}
}

// NoFigures is the same for a device that is not there yet.
func (v View) NoFigures(fields []radioFigure) any { return v.Figures(radioDevice{Fields: fields}) }

// Sender gives a device of the list the page and the address its forms go to.
func (v View) Sender(d radioDevice, post string) any {
	return struct {
		Page      View
		Device    radioDevice
		Post      string
		Removable bool
	}{v, d, post, d.Planned || planning.Entered(d.ID)}
}

// Pair gives the fields of one band the words of the page.
func (v View) Pair(f radioFigure) any {
	return struct {
		Page  View
		Field radioFigure
	}{v, f}
}

// Reach gives the cells of a table the words of the page.
func (v View) Reach(shares []string, open bool) any {
	return struct {
		Page   View
		Shares []string
		Open   bool // with what is not known
	}{v, shares, open}
}
