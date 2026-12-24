package survey

// The measuring sheet for outdoors: a plan of the house with letters at its corners, and one row for each point with
// distances from three of them, the height of the terrain and the depth of the lines.

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/furniture"
	"github.com/layer87-labs/nosquare/internal/pdf"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/plot"
)

const (
	plotPrefix  = "plot|" // of the names of all fields outdoors: plot|<point>|<what>
	newPoints   = 14      // empty rows on a sheet
	plotLayout  = 1
	tapes       = 3 // distances per point
	uncertain   = 100.0
	shallow     = 50.0 // mm: nobody buries a line less deep on purpose
	groupTape   = "site"
	groupLevel  = "site_level"
	groupDepth  = "site_depth"
	plotRow     = 34.0
	plotFieldH  = 17.0
	unknownRow  = "new-"
	plotRemarks = "notes|plot"
)

// outdoorSigma is how well a value from the garden is known, whatever it was measured with.
var outdoorSigma = map[string]float64{groupTape: 30, groupLevel: 15, groupDepth: 50}

// outdoorItem describes an observation of the plot like an item of the sheet, so that it is judged like one.
func (c *Catalogue) outdoorItem(kind observation.Kind, from, to string) *Item {
	i := &Item{Template: observation.Observation{Kind: kind, From: from, To: to}, Storey: c.Building.Info.Datum.Storey}
	switch kind {
	case observation.Distance:
		i.Group, i.Instrument, i.Key = groupTape, "tape", "distance|"+pair(from, to)
		a, b := c.Facts.Points[from], c.Facts.Points[to]
		if a.X != nil && b.X != nil && a.Determined && b.Determined {
			expected := math.Hypot(*a.X-*b.X, *a.Y-*b.Y)
			i.Expected, i.ExpectedSigma = &expected, math.Hypot(a.SigmaXY, b.SigmaXY)
		}
	case observation.LevelTransfer: // how much higher the floor is than the terrain
		i.Group, i.Instrument, i.Key = groupLevel, "laser", "transfer|"+pair(from, to)
	default:
		i.Group, i.Key = groupDepth, "dimension|"+from+"|depth"
		i.Template = observation.Observation{Kind: observation.Dimension, Param: "depth"}
		i.Template.Target.ID = from
	}
	return i
}

// outdoorLabel names an observation of the plot by what people call its points.
func (c *Catalogue) outdoorLabel(o *observation.Observation) string {
	places := plot.NewPlaces(c.Derived.Geometry)
	var names []string
	for _, id := range slices.Concat([]string{o.From, o.At, o.To, o.Target.ID}, o.Chord) {
		if id != "" && id != plot.GroundStorey(c.Building) {
			names = append(names, places.Label(id))
		}
	}
	return strings.Join(names, "–")
}

// PlotSheet draws the PDF for measuring outdoors. all asks for every point again; otherwise only for what is missing.
func (c *Catalogue) PlotSheet(out io.Writer, locale, date string, all bool) (*Sheet, error) {
	info := c.Building.Info
	digest := sha256.Sum256(fmt.Appendf(nil, "plot %d %q %q %q %t %q", plotLayout, info.ID, locale, date, all, c.Building.InputHash()))
	doc, err := pdf.New(pageWidth, pageHeight)
	if err != nil {
		return nil, err
	}
	d := &drawer{
		c: c, sel: &Selection{}, t: TextsFor(locale), doc: doc, short: map[string]string{}, building: deref(info.Name, info.ID),
		sheet: &Sheet{ID: fmt.Sprintf("%x", digest[:4]), Building: info.ID, Date: date, Locale: locale, Fields: []SheetField{}},
	}
	d.sheet.Places = plot.NewPlaces(c.Derived.Geometry).Names()
	doc.Title = d.t["plot_title"] + " " + d.building
	doc.Keywords = nosquare.SheetPrefix + d.sheet.ID + ":" + info.ID
	d.page, d.y = doc.AddPage(), pageHeight-margin
	d.plot(all)
	if d.err != nil {
		return nil, d.err
	}
	d.footer()
	d.sheet.Pages, d.sheet.Clashes = doc.Pages(), doc.Clashes()
	return d.sheet, doc.Write(out)
}

func (d *drawer) plot(all bool) {
	points := plot.Points(d.c.Building, d.c.Derived)
	d.heading(d.t["plot_title"]+": "+d.building, 15, 200)
	for _, key := range []string{"plot_rules", "plot_level_rules", "plot_depth_rules"} {
		d.paragraph(d.t[key], 8, black, 0)
	}
	d.y -= 6
	d.plotPlan(points, 330)
	header := func() {
		d.need(plotRow + 26)
		d.y -= 12
		for _, h := range []struct {
			x    float64
			text string
		}{{0, "plot_point"}, {plotTape(0), "plot_distances"}, {plotColumn(0), "plot_below"}, {plotColumn(1), "plot_depth"}} {
			d.text(margin+h.x, d.y, d.t[h.text], 7, pdf.Bold, black, pdf.Left, 0)
		}
	}
	first := true
	for _, p := range points {
		place := all || !p.Checked || p.Sigma > uncertain
		depth := p.Line && (all || !p.Depth)
		if !place && !depth {
			continue
		}
		if first {
			title := "plot_missing"
			if all {
				title = "plot_all"
			}
			d.heading(d.t[title], 11, plotRow+40)
			header()
			first = false
		}
		if d.y-plotRow < bottom {
			d.newPage()
			header()
		}
		d.y -= plotRow
		d.text(margin, d.y+5, d.shorten(p.Name, pdf.Bold, plotTape(0)-6), 9, pdf.Bold, black, pdf.Left, plotTape(0)-6)
		if place {
			d.tapes(p)
			d.plotField(p.ID, "level", plotColumn(0))
		}
		if depth {
			d.plotField(p.ID, "depth", plotColumn(1))
		}
	}
	d.newPage()
	d.heading(d.t["plot_new"], 11, plotRow+40)
	d.paragraph(d.t["plot_new_rules"], 8, black, 0)
	header()
	for n := range newPoints {
		id := unknownRow + strconv.Itoa(n+1)
		d.y -= plotRow
		name := plotPrefix + id + "|name"
		d.field(name, d.t["plot_name"], margin, d.y, plotTape(0)-6, plotFieldH, name, "", false)
		d.tapes(plot.Survey{ID: id})
		d.plotField(id, "level", plotColumn(0))
		d.plotField(id, "depth", plotColumn(1))
	}
	height := min(90, d.y-bottom-18)
	d.y -= height + 16
	d.field(plotRemarks, d.t["plot_notes"], margin, d.y, pageWidth-2*margin, height, plotRemarks, "", true)
}

// the columns of a row, from the margin
func plotTape(n int) float64   { return 104 + float64(n)*104 }
func plotColumn(n int) float64 { return plotTape(tapes) + 2 + float64(n)*61 }

// tapes are three pairs of a corner and a distance. The corner is already named where the place is roughly known.
func (d *drawer) tapes(p plot.Survey) {
	for n := range tapes {
		x := margin + plotTape(n)
		name := plotPrefix + p.ID + "|" + strconv.Itoa(n+1)
		key, from, hinted := name, d.t["plot_from"], ""
		if n < len(p.Refs) {
			key, from = "distance|"+pair(p.Refs[n].Point, p.ID), p.From[n]
			if p.At != nil && p.Determined {
				hinted = "~ " + metre(plane.Dist(*p.At, p.Refs[n].At))
			}
		}
		d.field(name+"|from", from, x, d.y, 36, plotFieldH, key, "", false)
		d.field(name, d.t["plot_metres"], x+39, d.y, 58, plotFieldH, key, hinted, false)
	}
}

func metre(mm float64) string {
	return strings.ReplaceAll(strconv.FormatFloat(mm/1000, 'f', 2, 64), ".", ",")
}

func (d *drawer) plotField(id, what string, x float64) {
	name := plotPrefix + id + "|" + what
	d.field(name, d.t["plot_cm"], margin+x, d.y, 56, plotFieldH, name, "", false)
}

// plotPlan draws the house with the letters of its corners, and what is known around it.
func (d *drawer) plotPlan(points []plot.Survey, height float64) {
	g := d.c.Derived.Geometry
	house, corners := plot.House(g)
	var all []plane.P2
	for _, r := range house {
		all = append(all, r...)
	}
	for _, p := range points {
		if p.At != nil {
			all = append(all, *p.At)
		}
	}
	if len(all) == 0 {
		return
	}
	if len(points) == 0 { // leave room to draw into
		low, high := plane.Ring(all).Bounds()
		all = append(all, plane.P2{low[0] - 8000, low[1] - 8000}, plane.P2{high[0] + 8000, high[1] + 8000})
	}
	height = min(height, d.y-bottom-10)
	d.y -= height
	width := pageWidth - 2*margin
	d.page.Rect(margin, d.y, width, height, rgb(0xfafafa))
	where := fit(all, margin, d.y, width, height, 24, 0)
	outline := func(ring []plane.P2, fill pdf.Color, stroke pdf.Color) {
		on := make([]plane.P2, len(ring))
		for i, p := range ring {
			on[i] = where(p)
		}
		d.polygon(on, fill, &stroke)
	}
	if s := g.Site; s != nil {
		if s.Boundary != nil {
			var ring []plane.P2
			for _, p := range s.Boundary.Ring {
				ring = append(ring, p.Plan())
			}
			outline(ring, white, black)
		}
		for _, a := range s.Areas {
			var ring []plane.P2
			for _, p := range a.Ring {
				ring = append(ring, p.Plan())
			}
			outline(ring, rgb(0xf1f5ec), grey)
		}
	}
	for _, r := range house {
		outline(r, roomBG, wallColor)
	}
	var taken []plane.P2
	mark := func(at, towards plane.P2, name string, color pdf.Color, radius float64) {
		free := d.free(towards, towards.Add(24, plane.Unit(at, towards)), taken, radius+5, name)
		d.page.Line(pdf.Point{X: at[0], Y: at[1]}, pdf.Point{X: free[0], Y: free[1]}, color, 0.5, 0)
		taken = append(taken, free)
		d.circle(free, name, color, radius)
	}
	middle := plane.P2{}
	for _, c := range corners {
		middle = middle.Add(1/float64(len(corners)), where(c.At))
	}
	for _, c := range corners { // the letters stand inside the house, the garden is for the points
		at := where(c.At)
		mark(at, at.Add(13, plane.Unit(at, middle)), c.Mark, red, 6)
	}
	for _, p := range points {
		if p.At == nil {
			continue
		}
		at := where(*p.At)
		if len([]rune(p.Name)) <= 3 {
			mark(at, at.Add(9, plane.Unit(middle, at)), p.Name, blue, 5)
		} else {
			d.page.Circle(at[0], at[1], 1.4, blue)
		}
	}
	d.y -= 4
}

// groundCorner is the corner of the house at which a row tells nothing but the height of the ground. The letter has to
// mean the same corner as on the day the sheet was printed.
func (c *Catalogue) groundCorner(then, now *plot.Places, name string, r *outdoorRow) string {
	a, err := then.Find(name)
	b, failed := now.Find(name)
	if err != nil || failed != nil || a != b || !c.Building.GroundCorner(a) {
		return ""
	}
	for what, v := range r.values {
		if what != "name" && what != "level" && strings.TrimSpace(v.Value) != "" {
			return ""
		}
	}
	return a
}

type outdoorRow struct {
	id     string // of the row on the sheet
	point  string
	values map[string]Named
	reason string // why nothing of the row is taken
}

// outdoors takes the values about the plot out of an import: it finds the points they are about, adds the new ones to
// the model, and returns everything as values of items. b is the building with the new points.
func (c *Catalogue) outdoors(ctx context.Context, store building.Store, values []Named, o ImportOptions, res *ImportResult) (rest []Named, items map[string]*Item, b *building.Building, err error) {
	names, printed := o.Record.names(), map[string]string{} // the corner printed beside a field
	if o.Record != nil {
		for _, f := range o.Record.Fields {
			printed[f.Name] = f.Key
		}
	}
	var rows []*outdoorRow
	byID := map[string]*outdoorRow{}
	for _, v := range values {
		name := v.Name
		if n := names[name]; n != "" {
			name = n
		}
		tail, ours := strings.CutPrefix(name, plotPrefix)
		if !ours {
			rest = append(rest, v)
			continue
		}
		if v.Value = strings.TrimSpace(v.Value); v.Value == "" {
			continue
		}
		id, what, _ := strings.Cut(tail, "|")
		if byID[id] == nil {
			byID[id] = &outdoorRow{id: id, values: map[string]Named{}}
			rows = append(rows, byID[id])
		}
		byID[id].values[what] = v
	}
	if len(rows) == 0 {
		return rest, nil, c.Building, nil
	}
	change, err := plot.Begin(c.Building, c.Derived.Geometry, furniture.Origin{Date: o.Date})
	if err != nil {
		return nil, nil, nil, err
	}
	var printedNames map[string]string
	if o.Record != nil {
		printedNames = o.Record.Places
	}
	today := change.Places
	change.Places = plot.RecordedPlaces(printedNames, c.Building)
	held := func(r *outdoorRow, what, reason string) {
		res.Held = append(res.Held, Held{Key: plotPrefix + r.id + "|" + what, Text: r.values[what].Value, Reason: reason})
	}
	created, seen := false, map[string]bool{}
	for _, r := range rows {
		r.reason = "point_without_name"
		if !strings.HasPrefix(r.id, unknownRow) && c.Building.Outside(r.id) {
			r.point, seen[r.id] = r.id, true
		}
	}
	for _, r := range rows { // all names before the values, so that a new point can be measured from another new one
		if !strings.HasPrefix(r.id, unknownRow) {
			continue
		}
		name := r.values["name"].Value
		if name == "" {
			continue
		}
		// a corner may have got this letter after the sheet was printed, or have lost it since
		if slices.ContainsFunc([]*plot.Places{change.Places, today}, func(p *plot.Places) bool {
			id, err := p.Find(name)
			return err == nil && !change.Outside(id)
		}) {
			if id := c.groundCorner(change.Places, today, name, r); id != "" && !seen[id] {
				r.point, seen[id] = id, true
				continue
			}
			r.reason = "name_of_the_house"
			held(r, "name", r.reason)
			continue
		}
		id, added, err := change.Point(name, "", nil)
		if err != nil {
			r.reason = "unreadable"
			held(r, "name", r.reason)
			continue
		}
		if seen[id] {
			r.reason = "name_twice"
			held(r, "name", r.reason)
			continue
		}
		seen[id] = true
		r.point, created = id, created || added
		if added {
			res.Points = append(res.Points, id)
		}
	}
	items = map[string]*Item{}
	for _, r := range rows {
		whats := make([]string, 0, len(r.values))
		for what := range r.values {
			whats = append(whats, what)
		}
		slices.Sort(whats)
		for _, what := range whats {
			if what == "name" || strings.HasSuffix(what, "|from") {
				continue
			}
			if r.point == "" {
				held(r, what, r.reason)
				continue
			}
			var item *Item
			switch what {
			case "level":
				item = c.outdoorItem(observation.LevelTransfer, r.point, plot.GroundStorey(c.Building))
			case "depth":
				item = c.outdoorItem(observation.Dimension, r.point, "")
			default:
				from := ""
				if written := r.values[what+"|from"].Value; written != "" {
					from, _ = change.Places.Find(written)
				} else if key, ok := strings.CutPrefix(printed[plotPrefix+r.id+"|"+what], "distance|"); ok {
					first, second, _ := strings.Cut(key, "|")
					if from = first; first == r.point {
						from = second
					}
				}
				if from == "" || from == r.point {
					held(r, what, "unknown_point")
					continue
				}
				item = c.outdoorItem(observation.Distance, from, r.point)
			}
			if items[item.Key] != nil {
				held(r, what, "measured_twice")
				continue
			}
			v := r.values[what]
			v.Name = item.Key
			items[item.Key] = item
			rest = append(rest, v)
		}
	}
	if !created || o.DryRun {
		return rest, items, c.Building, nil
	}
	if _, err := change.Write(ctx, store, ""); err != nil {
		return nil, nil, nil, err
	}
	b, err = building.Load(ctx, store, building.Limits{})
	return rest, items, b, err
}
