package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/planning"
)

// Solar panels on the roof: choose a side, choose a panel, see how many fit. It is part of the plan and works without
// a script.

type solarData struct {
	Building store.Building
	Roofs    []solarSide
	Above    *solarDrawing // the roofs from above with the numbers of their sides
	Fields   []solarField
	Usual    solarForm
	Note     string
	Changed  bool
	Sun      *planning.Sunshine
	Around   *solarDrawing // the house from above with what stands beside it
	Sides    []solarSide   // of the house, by their letters
	Next     []solarNext
	Latitude string
	Moved    string       // the field whose panels were just moved
	Refused  solarRefusal // why they were not
	Unplaced []string     // windows in the roof that the panels do not go around
	Unsure   []string     // what the numbers about shade leave out or only assume, once for all fields
}

// solarNext is something next door with what its form holds, in metres.
type solarNext struct {
	ID, Name, Title                                     string
	Start, Distance, Width, Depth, Height, Eaves, Crown string
	Tree, Away                                          bool
	Placed                                              bool // its place can be said from a side of the house
	Sides                                               []solarSide
}

// solarRefusal keeps what somebody typed beside the reason why it did not work.
type solarRefusal struct{ ID, Reason, Panels, Way, Far string }

// solarHour is a line of the table of shade: an hour and its share in winter, spring and summer.
type solarHour struct {
	Hour  string
	Lost  [3]string
	Heavy [3]bool
}

type solarSide struct {
	Value, Name string
	Chosen      bool
}

// solarForm is what the fields of a form hold, in mm and W.
type solarForm struct {
	ID, Width, Length, Power, Yield, Gap, Edge, Clearance string
	Lying                                                 bool
	Sides                                                 []solarSide
}

type solarField struct {
	planning.Field
	Title, Total string
	Basis        string // where the measures of the roof come from
	Around       string
	Picture      *solarDrawing
	Form         solarForm
	Rows         []solarRow
	Yearly       string
	Sun, Lost    string // how many lose little, how much all lose
	TooLarge     bool
	Shaded       []string // row and column of those that lose much
	Near         string   // what moved panels come too near to
	Room         string   // for more panels, a little nearer to the edges
	Refused      solarRefusal
	Open         bool // the form for moving
	Hours        []solarHour
}

type solarRow struct {
	Row    int
	Places []solarPlace
}

type solarPlace struct {
	Value  string // row and column
	Column int
	Out    bool // left out by somebody
}

type solarDrawing struct {
	Box    string
	Width  int  // px from which on its numbers can be read; 0: any
	Slides bool // it may be wider than a phone
	Paths  []solarPath
	Labels []solarLabel
}

type solarPath struct{ Class, D string }

type solarLabel struct {
	X, Y, Size  float64
	Text, Class string
}

func outline(points [][2]float64) string {
	var b strings.Builder
	for i, p := range points {
		b.WriteString(map[bool]string{true: "M", false: "L"}[i == 0])
		fmt.Fprintf(&b, "%.0f %.0f", p[0], p[1])
	}
	return b.String() + "Z"
}

// drawSide draws a side of the roof with its panels. Up is up the slope.
func drawSide(p *planning.Picture) *solarDrawing {
	const margin = 700
	turn := func(ring [][2]float64) [][2]float64 {
		result := make([][2]float64, len(ring))
		for i, at := range ring {
			result[i] = [2]float64{at[0], p.Size[1] - at[1]}
		}
		return result
	}
	d := &solarDrawing{Box: fmt.Sprintf("%d -100 %.0f %.0f", -margin, p.Size[0]+margin+100, p.Size[1]+200)}
	if all := slices.Concat(p.Panels, p.Without); len(all) > 0 {
		const short, phone = 30, 320 // px: of a panel, and of a card on a phone
		d.Width = int(math.Ceil((p.Size[0] + margin + 100) / min(all[0].Size[0], all[0].Size[1]) * short))
		d.Slides = d.Width > phone
	}
	d.Paths = append(d.Paths, solarPath{"side", outline(turn(p.Outline))})
	for _, ring := range p.KeptFree {
		d.Paths = append(d.Paths, solarPath{"free", outline(turn(ring))})
	}
	rows := map[int]bool{}
	add := func(places []planning.PanelPlace, class string) {
		for _, x := range places {
			a, b := x.At, [2]float64{x.At[0] + x.Size[0], x.At[1] + x.Size[1]}
			d.Paths = append(d.Paths, solarPath{class, outline(turn([][2]float64{a, {b[0], a[1]}, b, {a[0], b[1]}}))})
			y, size := p.Size[1]-(a[1]+b[1])/2, math.Min(x.Size[0], x.Size[1])/2.6
			if middle := (a[0] + b[0]) / 2; x.Lost != nil && *x.Lost >= planning.MuchShade {
				d.Paths[len(d.Paths)-1].Class = "panel shaded"
				d.Labels = append(d.Labels, solarLabel{middle, y - size*0.6, size, strconv.Itoa(x.Column), class},
					solarLabel{middle, y + size*0.6, size * 0.72, "−" + strconv.FormatFloat(math.Round(*x.Lost*100), 'f', 0, 64) + " %", class})
			} else {
				d.Labels = append(d.Labels, solarLabel{middle, y, size, strconv.Itoa(x.Column), class})
			}
			if !rows[x.Row] {
				rows[x.Row] = true
				d.Labels = append(d.Labels, solarLabel{-margin / 2, y, size, strconv.Itoa(x.Row), ""})
			}
		}
	}
	add(p.Panels, "panel")
	add(p.Without, "out")
	return d
}

func percent(language string, share float64) string { return planning.Percent(language, share) }

// unsure says what is not in the numbers about shade, or only assumed.
func unsure(language string, sun *planning.Sunshine) (result []string) {
	if sun == nil || !slices.ContainsFunc(sun.Fields, func(f planning.FieldSun) bool { return !f.TooLarge }) {
		return nil
	}
	for _, x := range []struct {
		key   string
		names []string
	}{{"solar.uncounted", sun.Uncounted}, {"solar.see_through", sun.Open}, {"solar.left_out", sun.LeftOut}, {"solar.guessed", sun.Guessed}} {
		if len(x.names) > 0 {
			result = append(result, i18n.T(language, x.key, "name", line(planning.Names(language, x.names), 2000)))
		}
	}
	if sun.NorthAssumed {
		result = append(result, i18n.T(language, "solar.north_assumed"))
	}
	return result
}

// drawAround draws the house from above with the letters of its sides, what stands beside it, and north.
func drawAround(a *survey.RoofAnswer) *solarDrawing {
	if len(a.Sides) == 0 {
		return nil
	}
	low, high := [2]float64{math.Inf(1), math.Inf(1)}, [2]float64{math.Inf(-1), math.Inf(-1)}
	see := func(x, y float64) {
		low, high = [2]float64{min(low[0], x), min(low[1], y)}, [2]float64{max(high[0], x), max(high[1], y)}
	}
	for _, r := range a.Above {
		for _, p := range r.Ring {
			see(p[0], p[1])
		}
	}
	for _, x := range a.Sides {
		see(x.From[0], x.From[1])
		see(x.To[0], x.To[1])
	}
	for _, ring := range a.Next {
		for _, p := range ring {
			see(p[0], p[1])
		}
	}
	for _, x := range a.Trees {
		see(x[0]-x[2], x[1]-x[2])
		see(x[0]+x[2], x[1]+x[2])
	}
	size := math.Max(high[0]-low[0], high[1]-low[1])
	letter := size / 18
	at := func(x, y float64) [2]float64 { return [2]float64{x - low[0], high[1] - y} }
	d := &solarDrawing{}
	// the frame around everything that is drawn, letters and arrow too
	from, to := [2]float64{0, 0}, [2]float64{high[0] - low[0], high[1] - low[1]}
	frame := func(p [2]float64, around float64) {
		from, to = [2]float64{min(from[0], p[0]-around), min(from[1], p[1]-around)}, [2]float64{max(to[0], p[0]+around), max(to[1], p[1]+around)}
	}
	draw := func(ring [][]float64, class string) {
		points := make([][2]float64, len(ring))
		for i, p := range ring {
			points[i] = at(p[0], p[1])
		}
		d.Paths = append(d.Paths, solarPath{class, outline(points)})
	}
	for _, ring := range a.Next {
		draw(ring, "next")
	}
	for _, x := range a.Trees {
		p := at(x[0], x[1])
		d.Paths = append(d.Paths, solarPath{"tree", fmt.Sprintf("M%.0f %.0fa%.0f %.0f 0 1 0 %.0f 0a%.0f %.0f 0 1 0 %.0f 0Z", p[0]-x[2], p[1], x[2], x[2], 2*x[2], x[2], x[2], -2*x[2])})
	}
	for _, r := range a.Above {
		draw(r.Ring, "side")
	}
	for _, x := range a.Sides {
		a, b := at(x.From[0], x.From[1]), at(x.To[0], x.To[1])
		long := math.Max(math.Hypot(b[0]-a[0], b[1]-a[1]), 1)
		// outwards: the house lies on the left of its sides, and the picture has y downwards
		out := [2]float64{-(b[1] - a[1]) / long, (b[0] - a[0]) / long}
		d.Paths = append(d.Paths, solarPath{"house", outline([][2]float64{a, b})})
		middle := [2]float64{(a[0]+b[0])/2 + out[0]*1.1*letter, (a[1]+b[1])/2 + out[1]*1.1*letter}
		d.Labels = append(d.Labels, solarLabel{middle[0], middle[1], letter, x.Letter, "letter"})
		frame(middle, 0.7*letter)
	}
	if a.North != nil {
		sin, cos := math.Sincos(*a.North * math.Pi / 180)
		// beside the picture at the top, with room for the arrow and its N whichever way it points
		const reach = 2.1
		top := [2]float64{to[0] + reach*letter, from[1] + reach*letter}
		frame(top, reach*letter)
		tip := func(along, aside float64) [2]float64 {
			return [2]float64{top[0] + letter*(along*cos-aside*sin), top[1] - letter*(along*sin+aside*cos)}
		}
		d.Paths = append(d.Paths, solarPath{"north", outline([][2]float64{tip(0.9, 0), tip(-0.5, 0.4), tip(-0.2, 0), tip(-0.5, -0.4)})})
		n := tip(1.5, 0)
		d.Labels = append(d.Labels, solarLabel{n[0], n[1], letter * 0.8, "N", "letter"})
	}
	const line = 0.1 // of a letter, for the thickness of the lines
	d.Box = fmt.Sprintf("%.0f %.0f %.0f %.0f", from[0]-line*letter, from[1]-line*letter, to[0]-from[0]+2*line*letter, to[1]-from[1]+2*line*letter)
	return d
}

func drawAbove(sides []survey.RoofSide) *solarDrawing {
	if len(sides) < 2 {
		return nil // nothing to choose between
	}
	d, _, _ := drawSides(sides)
	return d
}

// drawSides also says which part of the plan it shows.
func drawSides(sides []survey.RoofSide) (d *solarDrawing, low, high [2]float64) {
	if len(sides) == 0 {
		return nil, low, high
	}
	low, high = [2]float64{math.Inf(1), math.Inf(1)}, [2]float64{math.Inf(-1), math.Inf(-1)}
	for _, s := range sides {
		for _, p := range s.Ring {
			for n := range 2 {
				low[n], high[n] = min(low[n], p[n]), max(high[n], p[n])
			}
		}
	}
	size := math.Max(high[0]-low[0], high[1]-low[1])
	d = &solarDrawing{Box: fmt.Sprintf("%.0f %.0f %.0f %.0f", -size/50, -size/50, high[0]-low[0]+size/25, high[1]-low[1]+size/25)}
	for _, s := range sides {
		ring := make([][2]float64, len(s.Ring))
		var middle [2]float64
		for i, p := range s.Ring {
			ring[i] = [2]float64{p[0] - low[0], high[1] - p[1]}
			middle[0] += ring[i][0] / float64(len(ring))
			middle[1] += ring[i][1] / float64(len(ring))
		}
		d.Paths = append(d.Paths, solarPath{"side", outline(ring)})
		d.Labels = append(d.Labels, solarLabel{middle[0], middle[1], size / 16, strconv.Itoa(s.Number), ""})
	}
	return d, low, high
}

func (s *Server) solarPage(w http.ResponseWriter, r *http.Request, c *call) error {
	return s.showSolar(w, r, c, http.StatusOK, solarRefusal{})
}

func (s *Server) showSolar(w http.ResponseWriter, r *http.Request, c *call, status int, refused solarRefusal) error {
	b, err := s.readable(r, c)
	if err != nil {
		return err
	}
	result, err := s.Pool.DeriveFrom(r.Context(), c.person.ID, s.work(r.Context(), c, b.ID, b.HeadID, survey.Tool{Name: survey.ToolRoof, Args: []byte("{}")}, false))
	if err != nil {
		return err
	}
	var answer survey.RoofAnswer
	if err := json.Unmarshal(result.Answer, &answer); err != nil {
		return err
	}
	number := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	local := func(v float64, digits int) string {
		text := strconv.FormatFloat(v, 'f', digits, 64)
		if c.language == "de" {
			text = strings.ReplaceAll(text, ".", ",")
		}
		return text
	}
	sides := func(roof, plane string) []solarSide {
		var result []solarSide
		for _, x := range answer.Roofs {
			name := fmt.Sprintf("%d · %s · %s m² · %s°", x.Number, strings.TrimSuffix(x.Name, fmt.Sprintf(" (%d)", x.Number)), local(x.Area, 0), local(x.Pitch, 0))
			if x.FallUnknown { // a phone cuts off long names, and this must not be missing
				name = fmt.Sprintf("%d · %s m² · %s", x.Number, local(x.Area, 0), i18n.T(c.language, "solar.fall_unknown"))
			}
			result = append(result, solarSide{x.Roof + " " + x.Plane, name, x.Roof == roof && x.Plane == plane})
		}
		return result
	}
	d := solarData{Building: b, Moved: r.URL.Query().Get("moved"), Refused: refused, Roofs: sides("", ""), Above: drawAbove(answer.Above), Note: i18n.T(c.language, "solar.note"), Changed: r.URL.Query().Get("saved") != ""}
	d.Usual = solarForm{Width: number(planning.UsualWidth), Length: number(planning.UsualLength), Power: number(planning.UsualPower),
		Gap: number(planning.UsualGap), Edge: number(planning.UsualEdge), Clearance: number(planning.UsualClearance), Sides: d.Roofs}
	if len(answer.Panels) > 0 {
		d.Sun, d.Around = answer.Sun, drawAround(&answer)
		for _, x := range answer.Sides {
			name := x.Letter + " · " + local(x.Length/1000, 1) + " m"
			if x.Facing != "" {
				name += " · " + x.Facing
			}
			d.Sides = append(d.Sides, solarSide{Value: x.Letter, Name: name})
		}
		for _, x := range answer.Plan.Around {
			d.Next = append(d.Next, nextForm(x, d.Sides, func(mm float64) string { return local(mm/1000, -1) }, local(x.Height/1000, 1)))
		}
		if answer.Sun != nil && answer.Sun.Latitude != nil {
			d.Latitude = local(*answer.Sun.Latitude, 1)
		}
	}
	d.Unplaced, d.Unsure = answer.Unplaced, unsure(c.language, answer.Sun)
	for _, f := range answer.Panels {
		x := solarField{Field: f, Title: line(f.Title(c.language), 2000), Around: planning.Names(c.language, f.KeptFree), Near: planning.Names(c.language, f.On), Open: f.ID == d.Moved}
		if f.ID == refused.ID {
			x.Refused, x.Open = refused, true
		}
		if f.Name == "" {
			x.Title = capital(x.Title)
		}
		switch {
		case f.TooMany:
			x.Total = i18n.T(c.language, "solar.too_many")
		case !f.Known:
			x.Total = i18n.T(c.language, "solar.unknown")
		case f.Count == 0:
			x.Total = i18n.T(c.language, "solar.none_fit")
		case f.Count == 1:
			x.Total = i18n.T(c.language, "solar.count_one")
		default:
			x.Total = i18n.T(c.language, "solar.count", "n", strconv.Itoa(f.Count))
		}
		if f.Kilowatts != nil && f.Count > 0 {
			x.Total += " · " + local(*f.Kilowatts, 1) + " kWp"
		}
		if f.Closer != nil {
			x.Room = i18n.T(c.language, "solar.closer", "edge", number(f.Closer.Edge), "n", strconv.Itoa(f.Closer.More))
		}
		if f.Known {
			x.Basis = roofBasis(c.language, f.Basis)
		}
		x.Form = solarForm{ID: f.ID, Width: number(f.Width), Length: number(f.Length), Gap: number(f.Gap), Edge: number(f.Edge),
			Clearance: number(f.Clearance), Lying: !f.Upright, Sides: sides(f.Roof, f.Plane)}
		if f.Power != nil {
			x.Form.Power = number(*f.Power)
		}
		if f.Yield != nil {
			x.Form.Yield = number(*f.Yield)
		}
		if f.Yearly != nil {
			x.Yearly = i18n.T(c.language, "solar.yearly", "n", local(*f.Yearly, 0))
		}
		if answer.Sun != nil {
			for _, sun := range answer.Sun.Fields {
				if sun.ID == f.ID {
					x.shade(c.language, sun)
				}
			}
		}
		if p := answer.Pictures[f.ID]; p != nil {
			x.Picture = drawSide(p)
			x.Rows = solarRows(p)
		}
		d.Fields = append(d.Fields, x)
	}
	s.render(w, c, status, "solar", "solar.title", d)
	return nil
}

func capital(text string) string {
	first, n := utf8.DecodeRuneInString(text)
	return string(unicode.ToUpper(first)) + text[n:]
}

// nextForm is the form to change something next door.
func nextForm(x planning.Next, sides []solarSide, metres func(mm float64) string, about string) solarNext {
	f := solarNext{ID: x.ID, Name: x.Name, Title: x.Name + " · " + about + " m", Height: metres(x.Height), Tree: x.Tree, Away: x.Away, Sides: sides}
	if x.Unnamed {
		f.Name = ""
	}
	if x.Eaves != nil {
		f.Eaves = metres(*x.Eaves)
	}
	if x.Tree {
		f.Crown = metres(x.Crown)
	}
	if b := x.Beside; b != nil {
		f.Placed, f.Sides = true, slices.Clone(sides)
		f.Start, f.Distance, f.Width, f.Depth = metres(b.Start), metres(b.Distance), metres(b.Width), metres(b.Depth)
		for i := range f.Sides {
			f.Sides[i].Chosen = f.Sides[i].Value == b.Side
		}
	}
	return f
}

// roofBasis says where the measures of the roof come from; a number of panels is worth no more than they are.
func roofBasis(language string, basis geometry.Provenance) string {
	switch basis {
	case observation.Survey:
		return i18n.T(language, "solar.basis_survey")
	case observation.Plan:
		return i18n.T(language, "solar.basis_plan")
	}
	return i18n.T(language, "solar.basis_assumed")
}

// shade puts what is known about the sun into words.
func (x *solarField) shade(language string, sun planning.FieldSun) {
	if x.TooLarge = sun.TooLarge; x.TooLarge {
		return
	}
	x.Lost = i18n.T(language, "solar.lost", "n", percent(language, sun.Lost))
	if len(sun.Shaded) == 0 {
		x.Sun = i18n.T(language, "solar.sun_all")
	} else {
		x.Sun = i18n.T(language, "solar.sun_some", "n", strconv.Itoa(sun.Good), "all", strconv.Itoa(x.Count))
	}
	for _, p := range sun.Shaded {
		x.Shaded = append(x.Shaded, fmt.Sprintf("%d,%d", p.Row, p.Column))
	}
	lines := map[int]*solarHour{}
	for i, day := range sun.Seasons {
		for _, h := range day.Hours {
			if lines[h.Hour] == nil {
				lines[h.Hour] = &solarHour{Hour: strconv.Itoa(h.Hour) + ":00", Lost: [3]string{"–", "–", "–"}}
			}
			if i < 3 {
				lines[h.Hour].Lost[i], lines[h.Hour].Heavy[i] = percent(language, h.Lost)+" %", h.Lost >= planning.MuchShade
			}
		}
	}
	for _, hour := range slices.Sorted(maps.Keys(lines)) {
		x.Hours = append(x.Hours, *lines[hour])
	}
}

// solarRows lists the places from the top row down, as they are drawn.
func solarRows(p *planning.Picture) []solarRow {
	places := map[int]map[int]bool{}
	top, right := 0, 0
	for out, list := range map[bool][]planning.PanelPlace{false: p.Panels, true: p.Without} {
		for _, x := range list {
			if places[x.Row] == nil {
				places[x.Row] = map[int]bool{}
			}
			places[x.Row][x.Column] = out
			top, right = max(top, x.Row), max(right, x.Column)
		}
	}
	var result []solarRow
	for row := top; row > 0; row-- {
		if places[row] == nil {
			continue
		}
		line := solarRow{Row: row}
		for column := 1; column <= right; column++ {
			if out, ok := places[row][column]; ok {
				line.Places = append(line.Places, solarPlace{fmt.Sprintf("%d,%d", row, column), column, out})
			}
		}
		result = append(result, line)
	}
	return result
}

// sendSun sends the shade on the planned panels of a version, which geometry.json does not have.
func (s *Server) sendSun(w http.ResponseWriter, r *http.Request, c *call) error {
	building, version, err := buildingAndVersion(r)
	if err != nil {
		return err
	}
	var v store.Version
	if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error {
		v, err = tx.Version(r.Context(), building, version)
		return err
	}); err != nil {
		return err
	}
	// It takes seconds and depends on nothing else, so nobody has to wait for it twice.
	etag := `"` + fingerprint([]byte(v.InputHash+" "+survey.CoreVersion+" "+c.language)) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, no-cache")
	if strings.Contains(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return nil
	}
	result, err := s.Pool.DeriveFrom(r.Context(), c.person.ID, s.work(r.Context(), c, building, version, survey.Tool{Name: survey.ToolSun, Args: []byte("{}")}, false))
	if err != nil {
		w.Header().Del("ETag")
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(result.Answer) // the client may have gone
	return nil
}

func (s *Server) writeSolar(w http.ResponseWriter, r *http.Request, c *call) error {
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
	request, key, err := solarRequest(r)
	if err != nil {
		return err
	}
	data, err := json.Marshal(request)
	if err != nil {
		return err
	}
	if err := s.storeWritten(r, c, b, i18n.T(c.language, key), survey.Tool{Name: survey.ToolPlanning, Args: data, Confirmed: r.PostForm.Get("anyway") != "", Via: "browser"}, false); err != nil {
		if fault.CodeOf(err) == fault.Expectation {
			s.askSolar(w, c, b, r.PostForm, fault.All(err))
			return nil
		}
		if p := (*Problem)(nil); r.PostForm.Get("do") == "move" && errors.As(err, &p) && p.Code == "E_ENTRY" {
			form := r.PostForm // the reason stands beside what was typed
			return s.showSolar(w, r, c, p.Status, solarRefusal{ID: form.Get("id"), Reason: capital(p.Args[1]), Panels: form.Get("panels"), Way: form.Get("way"), Far: line(form.Get("far"), 12)})
		}
		return err
	}
	address := "/buildings/" + b.ID + "/solar?saved=1"
	if r.PostForm.Get("do") == "move" {
		id := r.PostForm.Get("id")
		address += "&moved=" + url.QueryEscape(id) + "#" + url.PathEscape(id)
	}
	return redirect(w, r, address)
}

// solarCosts is a change that takes panels from a field, with everything that was typed, to be sent once more.
type solarCosts struct {
	Building store.Building
	Lines    []string
	Typed    []solarSide
}

func (s *Server) askSolar(w http.ResponseWriter, c *call, b store.Building, form url.Values, losses fault.List) {
	d := solarCosts{Building: b}
	for _, x := range losses {
		d.Lines = append(d.Lines, capital(x.Message))
	}
	for _, name := range slices.Sorted(maps.Keys(form)) {
		for _, value := range form[name] {
			d.Typed = append(d.Typed, solarSide{Name: name, Value: value})
		}
	}
	s.render(w, c, http.StatusUnprocessableEntity, "solarcosts", "solar.costs", d)
}

func solarRequest(r *http.Request) (request planning.Request, message string, err error) {
	form := r.PostForm
	switch id := form.Get("id"); form.Get("do") {
	case "remove":
		request.Remove = []string{id}
		return request, "planning.message_remove", nil
	case "built":
		request.Built = []string{id}
		return request, "planning.message_built", nil
	case "single":
		p := &planning.Panels{ID: id}
		for name, list := range map[string]*[][2]int{"take": &p.TakeAway, "put": &p.PutBack} {
			if *list, err = places(form[name]); err != nil {
				return request, "", err
			}
		}
		request.Panels = p
		return request, "solar.message", nil
	case "move":
		m := &planning.Move{}
		if m.Panels, err = places(strings.Fields(form.Get("panels"))); err != nil {
			return request, "", err
		}
		far, err := typed(form.Get("far"))
		if err != nil {
			return request, "", err
		}
		if far != nil {
			switch form.Get("way") {
			case "right":
				m.Right = *far
			case "left":
				m.Right = -*far
			case "up":
				m.Up = *far
			case "down":
				m.Up = -*far
			}
		}
		request.Panels = &planning.Panels{ID: id, Move: m}
		return request, "solar.message_move", nil
	case "straight":
		request.Panels = &planning.Panels{ID: id, Straight: true}
		return request, "solar.message", nil
	case "sky":
		sky := &planning.Sky{Estimated: form.Get("rough") != ""}
		if sky.Latitude, err = typed(form.Get("latitude")); err != nil {
			return request, "", err
		}
		degrees, err := typed(form.Get("degrees"))
		if err != nil {
			return request, "", err
		}
		if degrees != nil {
			sky.Facing = &planning.Facing{Side: form.Get("side"), Degrees: *degrees}
		}
		request.Sky = sky
		return request, "solar.message_sky", nil
	case "next", "tree":
		x := &planning.Shade{ID: id, Name: line(form.Get("name"), 80), Away: form.Get("away") != ""}
		beside := planning.Beside{Side: form.Get("side")}
		if id == "" || form.Has("side") { // a place that cannot be said from a side of the house stays as it is
			x.Beside = &beside
		}
		height := math.NaN()
		for name, field := range map[string]*float64{"start": &beside.Start, "distance": &beside.Distance, "width": &beside.Width, "depth": &beside.Depth,
			"height": &height, "crown": &x.Crown} {
			v, err := typed(form.Get(name))
			if err != nil {
				return request, "", err
			}
			if v != nil {
				*field = math.Round(*v * 1000) // the page asks for metres
			}
		}
		if !math.IsNaN(height) {
			x.Height = &height
		}
		if x.Eaves, err = typed(form.Get("eaves")); err != nil { // empty is a flat roof, 0 one that begins at the ground
			return request, "", err
		} else if x.Eaves != nil {
			*x.Eaves = math.Round(*x.Eaves * 1000)
		}
		if id != "" { // the page shows all of it, so an empty field was emptied
			for field, empty := range map[string]bool{"name": x.Name == "", "eaves": x.Eaves == nil, "away": !x.Away} {
				if empty {
					x.Clear = append(x.Clear, field)
				}
			}
			slices.Sort(x.Clear)
		}
		request.Shade = x
		return request, "solar.message_next", nil
	case "lay":
		roof, plane, _ := strings.Cut(form.Get("side"), " ")
		upright := form.Get("lying") == ""
		p := &planning.Panels{ID: id, Roof: roof, Plane: plane, Upright: &upright}
		for name, field := range map[string]**float64{"width": &p.Width, "length": &p.Length, "power": &p.Power, "yield": &p.Yield, "gap": &p.Gap, "edge": &p.Edge, "clearance": &p.Clearance} {
			v, err := typed(form.Get(name))
			if err != nil {
				return request, "", err
			}
			if v == nil {
				if (name == "power" || name == "yield") && id != "" {
					p.Clear = append(p.Clear, name)
				}
				continue
			}
			*field = v
		}
		request.Panels = p
		return request, "solar.message", nil
	}
	return request, "", &Problem{Status: http.StatusBadRequest, Code: "E_REQUEST"}
}

// places reads rows and columns of panels, each as "2,3".
func places(values []string) ([][2]int, error) {
	var result [][2]int
	for _, value := range values {
		row, column, _ := strings.Cut(value, ",")
		a, err1 := strconv.Atoi(row)
		b, err2 := strconv.Atoi(column)
		if err1 != nil || err2 != nil {
			return nil, &Problem{Status: http.StatusBadRequest, Code: "E_REQUEST"}
		}
		result = append(result, [2]int{a, b})
	}
	return result, nil
}

// typed reads a number somebody has typed, with a point or a comma; nil when there is none.
func typed(text string) (*float64, error) {
	text = strings.ReplaceAll(strings.TrimSpace(text), ",", ".")
	if text == "" {
		return nil, nil
	}
	v, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return nil, &Problem{Status: http.StatusUnprocessableEntity, Code: "E_NUMBER", Args: []string{"value", line(text, 40)}}
	}
	return &v, nil
}

// Beside gives a form for something next door the words of the page.
func (v View) Beside(f solarNext) any {
	return struct {
		Page View
		Form solarNext
	}{v, f}
}

// NewNext is the empty form for something next door.
func (d solarData) NewNext(tree bool) solarNext {
	return solarNext{Tree: tree, Placed: true, Start: "0", Distance: "0", Sides: d.Sides}
}

// All are the panels of a row that are there, to move them together.
func (r solarRow) All() string {
	var values []string
	for _, p := range r.Places {
		if !p.Out {
			values = append(values, p.Value)
		}
	}
	return strings.Join(values, " ")
}

// Panel gives a form for panels the words of the page.
func (v View) Panel(f solarForm) any {
	return struct {
		Page View
		Form solarForm
	}{v, f}
}
