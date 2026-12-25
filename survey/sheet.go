package survey

// The measuring sheet: an A4 PDF with form fields, one per value, to be filled in on a tablet.

import (
	"cmp"
	"crypto/sha256"
	"fmt"
	"io"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/pdf"
	"github.com/layer87-labs/nosquare/internal/plane"
)

const (
	pageWidth, pageHeight = 595.28, 841.89
	margin, bottom        = 28.0, 34.0
	cellW, cellH, fieldH  = 94.0, 40.0, 25.0
	planSize              = 150.0
	maxPages              = 500
)

func rgb(hex uint32) pdf.Color {
	return pdf.Color{R: float64(hex>>16&255) / 255, G: float64(hex>>8&255) / 255, B: float64(hex&255) / 255}
}

var (
	black, white       = rgb(0), rgb(0xffffff)
	red, blue, grey    = rgb(0xb42318), rgb(0x1d4ed8), rgb(0x6b7280)
	wallColor, roomBG  = rgb(0x4b5563), rgb(0xf3f4f6)
	windowBG, doorBG   = rgb(0xbfdbfe), rgb(0xfde7c0)
	headerBG, beamLine = rgb(0xe5e7eb), rgb(0x92400e)
)

// SheetField says which number on the sheet stands for which value.
type SheetField struct {
	Number int    `json:"n"`
	Name   string `json:"name"`
	Key    string `json:"key"`
	Page   int    `json:"page"`
	Label  string `json:"label"`
}

// Sheet is the record of one measuring sheet, stored under sheets/.
type Sheet struct {
	ID       string       `json:"sheet"`
	Building string       `json:"building"`
	Date     string       `json:"date"`
	Fields   []SheetField `json:"fields"`
	Pages    int          `json:"pages"`
	Locale   string       `json:"locale"`
	// Places are the names on a sheet for outdoors and the points they meant when it was printed: the letters move on
	// when the house gets another corner.
	Places map[string]string `json:"places,omitempty"`
	// Corners are the numbers of the corners of each room as printed, for the found rows: a number turns when the
	// room is measured.
	Corners map[string]map[string]string `json:"corners,omitempty"`
	// Clashes are texts on top of each other, for tests.
	Clashes []string `json:"-"`
}

type drawer struct {
	storey   string // the one being drawn
	c        *Catalogue
	sel      *Selection
	t        Texts
	doc      *pdf.Document
	page     *pdf.Page
	y        float64
	sheet    *Sheet
	short    map[string]string // short labels of beam, niche and roof window fields by key
	building string            // name
	err      error
}

// cm writes a length in centimetres with a decimal comma.
func cm(mm float64) string {
	text := strconv.FormatFloat(mm/10, 'f', 1, 64)
	return strings.ReplaceAll(strings.TrimSuffix(text, ".0"), ".", ",")
}

// WriteSheet draws the PDF of a selection and returns its record.
func (c *Catalogue) WriteSheet(out io.Writer, sel *Selection, locale, date string) (*Sheet, error) {
	info := c.Building.Info
	keys := make([]string, 0, len(c.Items))
	for k := range c.Items {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var rooms []string
	for _, r := range c.Rooms() {
		if sel.rooms[r.ID] {
			rooms = append(rooms, r.ID)
		}
	}
	// the input hash moves with every value, so a sheet already handed out keeps its own record
	seed := fmt.Sprintf("%d %q %q %q %d %t %q %q %q", sheetLayout, info.ID, locale, date, sel.Priority, sel.MissingOnly, rooms, keys, c.Building.InputHash())
	if sel.Needed != nil { // what is asked decides how the fields are numbered
		seed += fmt.Sprintf(" %q", slices.Sorted(maps.Keys(sel.Needed)))
	}
	digest := sha256.Sum256([]byte(seed))
	doc, err := pdf.New(pageWidth, pageHeight)
	if err != nil {
		return nil, err
	}
	d := &drawer{
		c: c, sel: sel, t: TextsFor(locale), doc: doc, short: map[string]string{}, building: deref(info.Name, info.ID),
		sheet: &Sheet{ID: fmt.Sprintf("%x", digest[:4]), Building: info.ID, Date: date, Locale: locale, Fields: []SheetField{}},
	}
	doc.Title = d.t["title"] + " " + d.building
	doc.Keywords = nosquare.SheetPrefix + d.sheet.ID + ":" + info.ID
	d.page, d.y = doc.AddPage(), pageHeight-margin
	d.draw()
	if d.err != nil {
		return nil, d.err
	}
	d.sheet.Pages, d.sheet.Clashes = doc.Pages(), doc.Clashes()
	return d.sheet, doc.Write(out)
}

// ---- primitives

func (d *drawer) text(x, y float64, value string, size float64, f pdf.Font, color pdf.Color, align pdf.Align, width float64) {
	d.page.Text(d.doc, x, y, value, f, size, color, align, width)
}

func (d *drawer) wrap(value string, size, width float64) []string {
	var lines []string
	line := ""
	for _, word := range strings.Fields(value) {
		next := strings.TrimPrefix(line+" "+word, " ")
		if line != "" && d.doc.TextWidth(next, pdf.Regular, size) > width {
			lines = append(lines, line)
			next = word
		}
		line = next
	}
	return append(lines, line)
}

func (d *drawer) paragraph(value string, size float64, color pdf.Color, indent float64) {
	for _, line := range d.wrap(value, size, pageWidth-2*margin-indent) {
		d.need(size + 4)
		d.y -= size + 3
		d.text(margin+indent, d.y, line, size, pdf.Regular, color, pdf.Left, pageWidth-2*margin-indent)
	}
}

func (d *drawer) footer() {
	line := d.t.Get("footer", "building", d.building, "sheet", d.sheet.ID, "date", d.sheet.Date,
		"page", strconv.Itoa(d.doc.Pages()))
	d.text(margin, 18, line, 7, pdf.Regular, grey, pdf.Left, 0)
}

func (d *drawer) newPage() {
	if d.doc.Pages() >= maxPages {
		d.err = fmt.Errorf("the sheet would have more than %d pages; choose rooms or a lower priority", maxPages)
		d.y = pageHeight - margin
		return
	}
	d.footer()
	d.page, d.y = d.doc.AddPage(), pageHeight-margin
}

// need starts a new page unless there is room for the height.
func (d *drawer) need(height float64) {
	if d.y-height < bottom && d.err == nil {
		d.newPage()
	}
}

func (d *drawer) heading(value string, size, keep float64) {
	d.need(size + keep)
	d.y -= size + 4
	d.text(margin, d.y, value, size, pdf.Bold, black, pdf.Left, pageWidth-2*margin)
	d.y -= 4
}

func (d *drawer) field(name, title string, x, y, width, height float64, key, hinted string, multiline bool) {
	n := len(d.sheet.Fields) + 1
	d.sheet.Fields = append(d.sheet.Fields, SheetField{Number: n, Name: name, Key: key, Page: d.doc.Pages(), Label: strings.TrimPrefix(title, mustMark)})
	number := strconv.Itoa(n)
	d.text(x+1, y+height+3, number, 7, pdf.Bold, grey, pdf.Left, 0)
	offset := d.doc.TextWidth(number, pdf.Bold, 7) + 4
	full := strings.TrimPrefix(title, mustMark)
	font := pdf.Regular
	if rest, must := strings.CutPrefix(title, mustMark); must {
		title, font = rest, pdf.Bold
		d.page.Rect(x+offset, y+height+3.5, 5, 5, black)
		offset += 8
		const w = 1.8
		corners := []pdf.Point{{X: x - 1, Y: y - 1}, {X: x + width + 1, Y: y - 1}, {X: x + width + 1, Y: y + height + 1}, {X: x - 1, Y: y + height + 1}}
		for k := range corners {
			d.page.Line(corners[k], corners[(k+1)%4], black, w, 0)
		}
	}
	// a long title first loses the expected value beside it, then its middle: the start says what, the end where
	room := width - offset
	if hinted != "" {
		if beside := room - d.doc.TextWidth(hinted, pdf.Regular, 7) - 2; d.doc.TextWidth(title, font, smallest) <= beside {
			room = beside
			d.text(x+width, y+height+3, hinted, 7, pdf.Regular, grey, pdf.Right, 0)
		}
	}
	d.text(x+offset, y+height+3, d.shorten(title, font, room), 8, font, black, pdf.Left, room)
	limit := 24
	if multiline {
		limit = 400
	}
	d.page.TextField(pdf.Field{Name: name, Tooltip: number + ": " + full, X: x, Y: y, W: width, H: height,
		MaxLen: limit, Multiline: multiline})
}

const smallest = 6 // the size text shrinks to at most

// shorten cuts the middle out of a text that does not fit even in the smallest size.
func (d *drawer) shorten(value string, f pdf.Font, width float64) string {
	if d.doc.TextWidth(value, f, smallest) <= width {
		return value
	}
	runes := []rune(value)
	for keep := len(runes) - 2; keep > 2; keep-- {
		cut := string(runes[:keep/2]) + "…" + string(runes[len(runes)-(keep-keep/2):])
		if d.doc.TextWidth(cut, f, smallest) <= width {
			return cut
		}
	}
	return "…"
}

func valueHint(i *Item) string {
	if i.IsMeasured() {
		if len(i.Measured) > 0 && len(i.Measured[len(i.Measured)-1].Value) == 1 {
			return "= " + cm(i.Measured[len(i.Measured)-1].Value.Number())
		}
		return "="
	}
	expected := cmp.Or(i.Expected, i.Guess)
	if expected == nil || i.Group == "bow" {
		return ""
	}
	return "~ " + cm(*expected)
}

// label is what an item is called, in the language of the sheet.
func label(t Texts, i *Item) string {
	group := i.Group
	switch {
	case group == "side" && strings.HasPrefix(i.Label, "A"):
		group = "outline"
	case i.Opening != "" && group == "width":
		return t["width"]
	case group == "stair":
		group = "stair_" + i.Key[strings.LastIndex(i.Key, "|")+1:]
	case group == "niche" || group == "roof_window":
		group += "_" + i.Key[strings.LastIndex(i.Key, "|")+1:]
	case i.ForShutter():
		return t[i.Template.Param]
	case group == "beam_size":
		group = "beam_" + i.Key[strings.LastIndex(i.Key, "|")+1:]
	}
	return t.Get(group, "label", i.Label)
}

// named is the label where nothing around it says which opening is meant: on its own "width" could be any of them.
func named(t Texts, i *Item) string {
	text := label(t, i)
	if i.Opening != "" && (i.Group == "width" || i.Group == "opening_height" || i.Group == "sill" || i.ForShutter()) {
		text += " " + i.Label
	}
	return text
}

func (d *drawer) cell(i *Item, x, y, width float64, again string) {
	name := i.Key
	if again != "" {
		name += "#" + again
	}
	title := label(d.t, i)
	if again != "" {
		title = named(d.t, i)
	}
	if short := d.short[i.Key]; short != "" {
		title = short
	}
	if i.Group == "storey" && i.Template.To == d.storey {
		title = d.t["storey_below"]
	}
	if d.sel.Known(i) && again == "" {
		d.text(x+4, y+14, title+" "+valueHint(i), 8, pdf.Regular, grey, pdf.Left, width-8)
		return
	}
	if d.sel.Must(i) { // readable without colour: a square before the number and a heavy frame
		title = mustMark + title
	}
	d.field(name, title, x+2, y+2, width-4, fieldH, i.Key, valueHint(i), false)
}

// cells lays out rows of items; each row starts its own line.
func (d *drawer) cells(rows [][]*Item, x float64, columns int) {
	for _, row := range rows {
		for chunk := range slices.Chunk(row, columns) {
			d.need(cellH)
			d.y -= cellH
			for k, item := range chunk {
				d.cell(item, x+float64(k)*cellW, d.y, cellW, "")
			}
		}
	}
}

// ---- drawings

func (d *drawer) circle(at plane.P2, mark string, color pdf.Color, radius float64) {
	d.page.Circle(at[0], at[1], radius, color)
	size := markSize(mark)
	d.text(at[0], at[1]-2.6, mark, size, pdf.Bold, white, pdf.Center, 0)
}

func (d *drawer) polygon(ring []plane.P2, fill pdf.Color, stroke *pdf.Color) {
	points := make([]pdf.Point, len(ring))
	for i, p := range ring {
		points[i] = pdf.Point{X: p[0], Y: p[1]}
	}
	d.page.Polygon(points, fill, stroke)
}

// fit maps building coordinates into a box. A corridor is widened to the narrowest share of its length, so that
// its labels stay apart.
func fit(points []plane.P2, x, y, width, height, pad, narrowest float64) func(plane.P2) plane.P2 {
	low, high := plane.Ring(points).Bounds()
	spans := [2]float64{high[0] - low[0], high[1] - low[1]}
	for i := range spans {
		if spans[i] == 0 {
			spans[i] = 1
		}
	}
	widen := [2]float64{max(1, narrowest*spans[1]/spans[0]), max(1, narrowest*spans[0]/spans[1])}
	scale := min((width-2*pad)/(spans[0]*widen[0]), (height-2*pad)/(spans[1]*widen[1]))
	sx, sy := scale*widen[0], scale*widen[1]
	ox := x + (width-sx*spans[0])/2 - sx*low[0]
	oy := y + (height-sy*spans[1])/2 - sy*low[1]
	return func(p plane.P2) plane.P2 { return plane.P2{ox + sx*p[0], oy + sy*p[1]} }
}

// inward is a label position next to a vertex, inside a clockwise ring.
func inward(points []plane.P2, at int, distance float64) plane.P2 {
	here, before, after := points[at], points[(at+len(points)-1)%len(points)], points[(at+1)%len(points)]
	u, v := plane.Unit(here, before), plane.Unit(here, after)
	sum := plane.P2{u[0] + v[0], u[1] + v[1]}
	length := math.Hypot(sum[0], sum[1])
	cross := v.Cross(u)
	if length < 0.2 { // straight: the right side of a clockwise ring is inside
		sum, length, cross = plane.P2{v[1], -v[0]}, 1, -1
	}
	sign := 1.0
	if cross > 0 {
		sign = -1
	}
	return here.Add(sign*distance/length, sum)
}

func (d *drawer) roomPlan(room *Room, x, y float64) {
	ring := room.Boundary
	positions := room.Positions
	schematic := slices.ContainsFunc(ring, func(p string) bool { _, ok := positions[p]; return !ok })
	if schematic {
		ring = room.Corners
		positions = map[string]plane.P2{}
		for i, p := range ring {
			angle := (135 - 360*float64(i)/float64(len(ring))) * math.Pi / 180
			positions[p] = plane.P2{math.Cos(angle), math.Sin(angle)}
		}
	}
	at := make([]plane.P2, len(ring))
	for i, p := range ring {
		at[i] = positions[p]
	}
	where := fit(at, x, y, planSize, planSize, 12, 0.55)
	points := make([]plane.P2, len(ring))
	for i := range at {
		points[i] = where(at[i])
	}
	stroke := wallColor
	d.polygon(points, roomBG, &stroke)
	for _, beam := range room.Beams {
		var run []plane.P2
		for _, p := range beam.Run {
			if q, ok := positions[p]; ok {
				run = append(run, where(q))
			}
		}
		if len(run) == 2 {
			d.page.Line(pdf.Point{X: run[0][0], Y: run[0][1]}, pdf.Point{X: run[1][0], Y: run[1][1]}, beamLine, 1.5, 4)
		}
	}
	d.sketchOpenings(room, points)
	var taken []plane.P2
	for _, corners := range []bool{true, false} { // corners keep their place, the others give way
		for i, p := range ring {
			mark := room.Marks[p]
			corner := slices.Contains(room.Corners, p)
			if mark == "" || corner != corners {
				continue
			}
			color, radius, in := blue, 5.0, 8.0
			switch {
			case corner:
				color, radius, in = red, 6, 10
			case mark[0] < '0' || mark[0] > '9':
				color = grey
			}
			anchor := inward(points, i, in)
			at := d.free(anchor, inward(points, i, in+30), taken, radius+5.5, mark)
			if at != anchor {
				d.page.Line(pdf.Point{X: points[i][0], Y: points[i][1]}, pdf.Point{X: at[0], Y: at[1]}, color, 0.6, 0)
			}
			taken = append(taken, at)
			d.circle(at, mark, color, radius)
		}
	}
	for _, e := range d.c.Building.Points { // helper marks and beam ends off the ring, in file order
		q, placed := positions[e.ID]
		if mark := room.Marks[e.ID]; mark != "" && placed && !slices.Contains(ring, e.ID) {
			at := where(q)
			d.circle(d.free(at, at.Add(30, plane.P2{0, 1}), nil, 0, mark), mark, grey, 5)
		}
	}
	if schematic {
		d.text(x+planSize/2, y+2, d.t["schematic"], 6, pdf.Regular, grey, pdf.Center, 0)
	}
}

func (r *Room) ring(where func(plane.P2) plane.P2) []plane.P2 {
	var out []plane.P2
	for _, p := range r.Boundary {
		if q, ok := r.Positions[p]; ok {
			out = append(out, where(q))
		}
	}
	return out
}

func (d *drawer) storeyPlan(storey *Storey, height float64) {
	var all []plane.P2
	var walls []plane.Ring
	for _, w := range d.c.Facts.Walls {
		if w.Storey != storey.ID {
			continue
		}
		for _, ring := range w.Rings {
			if len(ring) > 2 {
				walls = append(walls, ring)
				all = append(all, ring...)
			}
		}
	}
	identity := func(p plane.P2) plane.P2 { return p }
	for _, r := range storey.Rooms {
		all = append(all, r.ring(identity)...)
	}
	if len(all) == 0 {
		return
	}
	d.y -= height
	where := fit(all, margin, d.y, pageWidth-2*margin, height, 6, 0)
	mapped := func(ring []plane.P2) []plane.P2 {
		out := make([]plane.P2, len(ring))
		for i, p := range ring {
			out[i] = where(p)
		}
		return out
	}
	for _, r := range storey.Rooms {
		if ring := r.ring(where); len(ring) > 2 {
			d.polygon(ring, roomBG, nil)
		}
	}
	for _, ring := range walls {
		d.polygon(mapped(ring), wallColor, nil)
	}
	type centre struct {
		at     plane.P2
		number int
	}
	var centres []centre
	for _, o := range storey.Openings {
		if quad, ok := d.c.Facts.Openings[o.ID]; ok {
			shape := mapped(quad[:])
			fill := doorBG
			if strings.Contains(o.Type, "window") {
				fill = windowBG
			}
			d.polygon(shape, fill, nil)
			sum := plane.P2{}
			for _, p := range shape {
				sum = sum.Add(0.25, p)
			}
			centres = append(centres, centre{sum, o.Number})
			continue
		}
		spec := d.c.Building.Opening(o.ID)
		if spec == nil {
			continue
		}
		for _, r := range storey.Rooms {
			var ends []plane.P2
			for _, p := range spec.Jambs.Inside {
				if q, ok := r.Positions[p]; ok {
					ends = append(ends, where(q))
				}
			}
			if len(ends) == 2 {
				centres = append(centres, centre{plane.Mid(ends[0], ends[1]), o.Number})
			}
		}
	}
	// Names first, then the numbers of openings, then corners: in a large building whatever would lie on a text
	// already there is left to the sketch of the room.
	for order, r := range storey.Rooms {
		ring := r.ring(where)
		if len(ring) < 3 {
			continue
		}
		low, high := plane.Ring(ring).Bounds()
		width := max(high[0]-low[0]-16, 40)
		x, middle := (low[0]+high[0])/2, (low[1]+high[1])/2
		lines := d.wrap(fmt.Sprintf("%d. %s", order+1, r.Name), 8, width)
		fits := !slices.ContainsFunc(lines, func(l string) bool { return d.doc.TextWidth(l, pdf.Bold, smallest) > width })
		for k, line := range lines {
			y := middle + 4.5*float64(len(lines)-1) - 9*float64(k)
			fits = fits && d.page.Free(d.doc, x, y, line, pdf.Bold, 8, pdf.Center)
		}
		if !fits { // the number alone still says which room is meant
			lines = []string{strconv.Itoa(order + 1)}
			if !d.page.Free(d.doc, x, middle, lines[0], pdf.Bold, 8, pdf.Center) {
				continue
			}
		}
		for k, line := range lines {
			d.text(x, middle+4.5*float64(len(lines)-1)-9*float64(k), line, 8, pdf.Bold, black, pdf.Center, width)
		}
	}
	for _, c := range centres {
		if d.page.Free(d.doc, c.at[0], c.at[1]-2.6, strconv.Itoa(c.number), pdf.Bold, 7.5, pdf.Center) {
			d.circle(c.at, strconv.Itoa(c.number), blue, 6.5)
		}
	}
	for _, r := range storey.Rooms {
		ring := r.ring(where)
		if len(ring) < 3 || len(ring) != len(r.Boundary) {
			continue
		}
		for i, p := range r.Boundary {
			at := inward(ring, i, 8)
			if slices.Contains(r.Corners, p) && d.page.Free(d.doc, at[0], at[1]-2.5, r.Marks[p], pdf.Bold, 7, pdf.Center) {
				d.text(at[0], at[1]-2.5, r.Marks[p], 7, pdf.Bold, red, pdf.Center, 0)
			}
		}
	}
}

// ---- sections

func (d *drawer) roomName(id string) string {
	for _, r := range d.c.Rooms() {
		if r.ID == id {
			return r.Name
		}
	}
	return id
}

// where names the room or rooms of an item.
func (d *drawer) where(i *Item) string {
	if i.Room != "" {
		return d.roomName(i.Room)
	}
	if _, outside := outdoorSigma[i.Group]; outside {
		return d.t["outdoors"]
	}
	for _, s := range d.c.Storeys {
		for _, o := range s.Openings {
			if o.ID == i.Opening {
				names := make([]string, len(o.Rooms))
				for k, r := range o.Rooms {
					names[k] = d.roomName(r)
				}
				return strings.Join(names, ", ")
			}
		}
	}
	return ""
}

// roomState is how good a room is now and, where the sheet was planned, after it.
func (d *drawer) roomState(r *Room) string {
	rating := func(g geometry.Grade) string {
		text := d.t["grade_"+cmp.Or(g.Grade, string(Sketch))]
		if g.Sigma != nil {
			text += " (±" + strconv.Itoa(int(math.Ceil(*g.Sigma))) + " mm)"
		}
		return text
	}
	key := "summary_room"
	// a shape that only comes from the plan has not been checked by anybody
	if d.c.Facts.Rooms[r.ID] == Sketch && d.c.Facts.Quality[r.ID].Grade != string(Sketch) {
		key = "summary_room_plan"
	}
	line := d.t.Get(key, "room", r.Name, "grade", rating(d.c.Facts.Quality[r.ID]))
	if after, ok := d.sel.After[r.ID]; ok {
		line += " " + d.t.Get("summary_after", "grade", rating(after))
	}
	return line
}

// legend names the beams, niches and roof windows of a room once; their fields only carry B1, N1 or W1.
func (d *drawer) legend(room *Room) []string {
	numbers, count := map[string]string{}, map[string]int{}
	var parts []string
	for _, i := range room.Items {
		prefix := map[string]string{"underside": "B", "beam_size": "B", "spacing": "B", "niche": "N", "roof_window": "W"}[i.Group]
		if prefix == "" || !(d.sel.Wants(i) || d.sel.Known(i)) {
			continue
		}
		cut := strings.LastIndex(i.Key, "|")
		element := i.Key[:cut]
		short, ok := numbers[element]
		if !ok {
			if prefix == "B" { // the number its ends carry in the sketch
				for k, b := range room.Beams {
					if strings.Contains(element, "|"+b.ID) {
						short = prefix + strconv.Itoa(k+1)
					}
				}
			}
			if short == "" {
				count[prefix]++
				short = prefix + strconv.Itoa(count[prefix])
			}
			numbers[element] = short
			parts = append(parts, short+" = "+i.Label)
		}
		param := i.Key[cut+1:]
		key := "short_" + param
		if i.Group == "underside" {
			key = "short_underside"
		}
		d.short[i.Key] = d.t.Get(key, "label", short)
	}
	var lines []string
	for _, part := range append(d.foundHere(room), parts...) {
		lines = append(lines, d.wrap(part, 8, pageWidth-2*margin-planSize)...)
	}
	return lines
}

// summary says what the data there are good enough for.
func (d *drawer) summary() {
	if len(d.c.Facts.Storeys) == 0 {
		return
	}
	d.heading(d.t["summary_title"], 12, 60)
	for _, s := range d.c.Storeys {
		_, ok := d.c.Facts.Storeys[s.ID]
		// a sheet for some rooms says nothing about the other storeys
		if !ok || !slices.ContainsFunc(s.Rooms, func(r *Room) bool { return d.sel.Room(r.ID) }) {
			continue
		}
		must, other := 0, 0
		for _, i := range d.storeyWanted(s) {
			if i.IsMeasured() || len(i.Blocked) > 0 {
				continue
			}
			if d.sel.Must(i) {
				must++
			} else {
				other++
			}
		}
		d.paragraph(d.t.Get("summary_missing", "storey", s.Name,
			"minimal", strconv.Itoa(must), "normal", strconv.Itoa(other)), 9, black, 0)
		for _, r := range s.Rooms {
			if d.sel.Room(r.ID) {
				d.paragraph(d.roomState(r), 8, black, 8)
			}
		}
	}
	d.paragraph(d.t["summary_hint"], 8, grey, 0)
	d.y -= 6
}

func (d *drawer) remeasure() {
	if len(d.sel.Remeasure) == 0 && len(d.sel.Blocked) == 0 {
		return
	}
	d.heading(d.t["remeasure_title"], 15, 40)
	for _, r := range d.sel.Remeasure {
		value := "?"
		if len(r.Observation.Value) == 1 {
			value = d.t.length(r.Item, r.Observation.Value.Number())
		}
		key := "suspect"
		if !r.Suspect.Certain {
			key = "doubtful"
		}
		d.paragraph(d.t.Get(key, "label", named(d.t, r.Item), "room", d.where(r.Item), "value", value)+d.c.hint(d.t, r.Item, r.Suspect), 9, black, 0)
		d.need(cellH)
		d.y -= cellH
		d.cell(r.Item, margin, d.y, cellW*2, r.Observation.ID)
	}
	for _, i := range d.sel.Blocked {
		d.paragraph(d.t.Get("blocked", "label", named(d.t, i), "room", d.where(i)), 9, black, 0)
		if i.Group != "diagonal" || i.Room == "" {
			continue
		}
		for _, room := range d.c.Rooms() {
			k := slices.Index(room.Corners, i.Template.From)
			if room.ID == i.Room && k >= 0 {
				wall := room.Marks[i.Template.From] + "-" + room.Marks[room.Corners[(k+1)%len(room.Corners)]]
				d.paragraph(d.t.Get("blocked_cmd", "room", room.ID, "wall", wall, "to", room.Marks[i.Template.To]),
					7, grey, 8)
			}
		}
	}
	d.y -= 10
}

// sheetLayout goes up when the fields of a sheet are numbered differently: a new sheet must not take over the record
// of one that is already printed.
const sheetLayout = 4

const mustMark = "\x00must "

const asBuiltH = 52 // label and two lines of writing

var roomGroups = [][]string{{"side"}, {"diagonal"}, {"section"}, {"bow"}, {"height"},
	{"underside", "beam_size", "spacing"}, {"niche"}, {"roof_window"}}

func (d *drawer) roomBlock(room *Room, order int) {
	var rows [][]*Item
	const columns = 4 // cells that fit beside the plan
	lines := 0
	for _, groups := range roomGroups {
		var row []*Item
		for _, i := range room.Items {
			if slices.Contains(groups, i.Group) && (d.sel.Wants(i) || d.sel.Known(i)) {
				row = append(row, i)
			}
		}
		if len(row) > 0 {
			rows = append(rows, row)
			lines += (len(row) + columns - 1) / columns
		}
	}
	if !slices.ContainsFunc(room.Items, d.sel.Wants) {
		return
	}
	legend := d.legend(room)
	total := float64(12*len(legend)) + 20 + max(planSize, float64(lines)*cellH) + asBuiltH + foundH
	if total > pageHeight-margin-bottom {
		total = 20 + planSize + asBuiltH + foundH
	}
	d.need(total)
	d.y -= 16
	d.page.Rect(margin, d.y-4, pageWidth-2*margin, 17, headerBG)
	d.text(margin+4, d.y+1, fmt.Sprintf("%d. %s", order, room.Name), 11, pdf.Bold, black, pdf.Left, pageWidth-2*margin-8)
	d.y -= 4
	for _, line := range legend {
		d.y -= 11
		d.text(margin+planSize, d.y+2, line, 8, pdf.Regular, black, pdf.Left, pageWidth-2*margin-planSize)
	}
	top, page := d.y, d.doc.Pages()
	d.roomPlan(room, margin, top-planSize)
	d.cells(rows, margin+planSize, columns)
	if page == d.doc.Pages() {
		d.y = min(d.y, top-planSize)
	}
	// what was built differs from what was drawn: a place to say so next to the room it concerns
	d.need(asBuiltH)
	d.y -= asBuiltH - 6
	d.field("notes|"+room.ID, d.t["as_built"], margin, d.y, pageWidth-2*margin, asBuiltH-18, "notes|"+room.ID, "", true)
	d.y -= 6
	d.foundBlock(room)
}

var (
	openingFirst  = []string{"width", "height", "sill", "thickness"}
	openingSecond = []string{"thickness_b", "cross_a", "cross_b"}
)

func (d *drawer) openings(storey *Storey) {
	wanted := func(o *Opening, names []string) bool {
		return slices.ContainsFunc(names, func(n string) bool { return o.Items[n] != nil && d.sel.Wants(o.Items[n]) })
	}
	var rows []*Opening
	for _, o := range storey.Openings {
		if (wanted(o, openingFirst) || wanted(o, openingSecond)) && d.sel.anyRoom(o.Rooms) {
			rows = append(rows, o)
		}
	}
	if len(rows) == 0 {
		return
	}
	d.heading(d.t["openings"], 12, 50+2*cellH)
	d.paragraph(d.t["openings_rules"], 8, grey, 0)
	left := pageWidth - 2*margin - 4*cellW
	for _, o := range rows {
		second := wanted(o, openingSecond)
		if second {
			d.need(2 * cellH) // one opening stays on one page
		} else {
			d.need(cellH)
		}
		d.y -= cellH
		kind := "other"
		for _, k := range []string{"window", "door", "passage"} {
			if strings.Contains(o.Type, k) {
				kind = k
				break
			}
		}
		names := make([]string, len(o.Rooms))
		for k, r := range o.Rooms {
			names[k] = d.roomName(r)
		}
		d.circle(plane.P2{margin + 8, d.y + 18}, strconv.Itoa(o.Number), blue, 8)
		d.text(margin+20, d.y+20, d.t["type_"+kind], 9, pdf.Bold, black, pdf.Left, left-22)
		// two long room names go one below the other instead of being squeezed
		for k, line := range d.wrap(strings.Join(names, " / "), 7.5, left-22) {
			d.text(margin+20, d.y+9-float64(k)*8.5, line, 7.5, pdf.Regular, grey, pdf.Left, left-22)
		}
		d.openingRow(o, openingFirst, left)
		if second {
			d.y -= cellH
			d.openingRow(o, openingSecond, left+cellW)
		}
	}
}

// shutters asks for the measures outside, only at the windows that are to get a shutter.
func (d *drawer) shutters(storey *Storey) {
	const columns = 5
	left, first := pageWidth-2*margin-columns*cellW, true
	for _, o := range storey.Openings {
		if !d.sel.anyRoom(o.Rooms) || !slices.ContainsFunc(o.Outside, d.sel.Wants) {
			continue
		}
		var asked []*Item
		for _, i := range o.Outside {
			if d.sel.Wants(i) || d.sel.Known(i) {
				asked = append(asked, i)
			}
		}
		height := float64((len(asked)+columns-1)/columns) * cellH
		if first {
			d.heading(d.t["shutters"], 12, 50+height)
			d.paragraph(d.t["shutters_rules"], 8, grey, 0)
			first = false
		}
		d.need(height) // one window stays on one page
		d.circle(plane.P2{margin + 8, d.y - cellH + 18}, strconv.Itoa(o.Number), blue, 8)
		d.cells([][]*Item{asked}, margin+left, columns)
	}
}

func (d *drawer) openingRow(o *Opening, names []string, left float64) {
	k := 0
	for _, name := range names {
		item := o.Items[name]
		if item == nil {
			continue
		}
		x := margin + left + float64(k)*cellW
		k++
		if !d.sel.Wants(item) && !item.IsMeasured() && d.sel.Needed != nil {
			continue
		}
		if d.sel.Wants(item) {
			d.cell(item, x, d.y, cellW, "")
			continue
		}
		known := "–"
		if item.IsMeasured() {
			known = valueHint(item)
		}
		d.text(x+6, d.y+10, label(d.t, item)+" "+known, 8, pdf.Regular, grey, pdf.Left, cellW-8)
	}
}

func (d *drawer) levels(storey *Storey) {
	const columns = 5
	type row struct {
		name  string
		items []*Item
	}
	var rows []row
	add := func(name string, items []*Item, group string) {
		var found []*Item
		for _, i := range items {
			// a storey height belongs to two storeys and is asked once
			asked := slices.ContainsFunc(d.sheet.Fields, func(f SheetField) bool { return f.Key == i.Key })
			if i.Group == group && d.sel.Wants(i) && !asked {
				found = append(found, i)
			}
		}
		if len(found) > 0 {
			rows = append(rows, row{name, found})
		}
	}
	for _, r := range storey.Rooms {
		if d.sel.Room(r.ID) {
			add(r.Name, r.Items, "level")
		}
	}
	for _, group := range []string{"lean", "step", "storey", "side"} {
		if len(d.sel.rooms) == 0 || group == "storey" || group == "step" {
			add("", storey.Items, group)
		}
	}
	if len(rows) == 0 {
		return
	}
	d.heading(d.t["levels"], 12, 60+cellH)
	d.paragraph(d.t["levels_rules"], 8, grey, 0)
	for _, r := range rows {
		if r.name != "" {
			d.need(12 + cellH)
			d.y -= 12
			d.text(margin, d.y+1, r.name, 9, pdf.Bold, black, pdf.Left, 0)
		}
		d.cells([][]*Item{r.items}, margin, columns)
	}
}

// storeyWanted are the items of a storey that get a field.
func (d *drawer) storeyWanted(storey *Storey) []*Item {
	var all []*Item
	for _, r := range storey.Rooms {
		if d.sel.Room(r.ID) {
			all = append(all, r.Items...)
		}
	}
	for _, o := range storey.Openings {
		if d.sel.anyRoom(o.Rooms) {
			for _, name := range slices.Concat(openingFirst, openingSecond) {
				if i := o.Items[name]; i != nil {
					all = append(all, i)
				}
			}
			all = append(all, o.Outside...)
		}
	}
	for _, i := range storey.Items {
		// with some rooms only, what belongs to the whole storey stays: stairwell, steps and height
		if len(d.sel.rooms) == 0 || (i.Group == "stair" || i.Group == "slab" || i.Group == "storey" || i.Group == "step") &&
			slices.ContainsFunc(storey.Rooms, func(r *Room) bool { return d.sel.Room(r.ID) }) {
			all = append(all, i)
		}
	}
	return slices.DeleteFunc(all, func(i *Item) bool { return !d.sel.Wants(i) })
}

func (d *drawer) draw() {
	d.summary()
	d.remeasure()
	first := true
	for _, storey := range d.c.Storeys {
		wanted := d.storeyWanted(storey)
		if len(wanted) == 0 {
			continue
		}
		if !first {
			d.newPage()
		}
		first = false
		d.storey = storey.ID
		d.heading(d.t["title"]+": "+storey.Name, 15, 200)
		for _, key := range []string{"rules", "codes", "legend"} {
			d.paragraph(d.t[key], 8, black, 0)
		}
		if slices.ContainsFunc(wanted, func(i *Item) bool { return i.Group == "bow" }) {
			d.paragraph(d.t["bow_rules"], 8, black, 0)
		}
		names := make([]string, len(storey.Rooms))
		for i, r := range storey.Rooms {
			names[i] = r.Name
		}
		d.paragraph(d.t.Get("walk", "rooms", strings.Join(names, " > ")), 8, grey, 0)
		d.y -= 6
		if d.y-bottom-10 < 150 {
			d.newPage()
		}
		d.storeyPlan(storey, min(300, d.y-bottom-10))
		d.example()
		d.newPage()
		for order, room := range storey.Rooms {
			if d.sel.Room(room.ID) && d.err == nil {
				d.roomBlock(room, order+1)
			}
		}
		d.openings(storey)
		d.shutters(storey)
		d.stairwell(storey)
		d.levels(storey)
		// the remarks take what is left of the page, and never start one for themselves
		if d.y-bottom < 40 {
			d.newPage()
		}
		height := min(72, d.y-bottom-18)
		d.y -= height + 14
		d.field("notes|"+storey.ID, d.t["notes"], margin, d.y, pageWidth-2*margin, height, "notes|"+storey.ID, "", true)
	}
	if first {
		d.paragraph(d.t["nothing"], 11, black, 0)
	}
	d.footer()
}

// stairwell is the block for the hole a stair comes up through.
func (d *drawer) stairwell(storey *Storey) {
	var items []*Item
	for _, i := range storey.Items {
		if (i.Group == "stair" || i.Group == "slab") && d.sel.Wants(i) {
			items = append(items, i)
		}
	}
	if len(items) == 0 {
		return
	}
	d.heading(d.t["stairwell"], 12, 40+2*cellH)
	d.paragraph(d.t["stairwell_rules"], 8, grey, 0)
	d.cells([][]*Item{items}, margin, 4)
}

// free moves a mark from its place until no other mark or text is under it: first towards the middle of the room,
// then around its place.
func (d *drawer) free(at, towards plane.P2, taken []plane.P2, distance float64, mark string) plane.P2 {
	size := markSize(mark)
	clear := func(p plane.P2) bool {
		return d.page.Free(d.doc, p[0], p[1]-2.6, mark, pdf.Bold, size, pdf.Center) &&
			!slices.ContainsFunc(taken, func(o plane.P2) bool { return plane.Dist(o, p) < distance })
	}
	u := plane.Unit(at, towards)
	for step := range 6 {
		if p := at.Add(7*float64(step), u); clear(p) {
			return p
		}
	}
	for ring := 1.0; ring <= 10; ring++ {
		for turn := range 16 {
			angle := float64(turn) * math.Pi / 8
			if p := at.Add(7*ring, plane.P2{math.Cos(angle), math.Sin(angle)}); clear(p) {
				return p
			}
		}
	}
	return at
}

func markSize(mark string) float64 {
	if len(mark) >= 3 {
		return 5.5
	}
	return 7.5
}

// sketchOpenings draws doors and windows into the sketch of a room, so that they differ by shape and not only by
// colour: a window has two thin lines in the wall, a door a leaf standing open into the room, a passage a gap.
func (d *drawer) sketchOpenings(room *Room, points []plane.P2) {
	for _, storey := range d.c.Storeys {
		if storey.ID != room.Storey {
			continue
		}
		for _, o := range storey.Openings {
			at := map[string]plane.P2{}
			for i, p := range room.Boundary {
				if len(points) == len(room.Boundary) {
					at[room.Marks[p]] = points[i]
				}
			}
			number := strconv.Itoa(o.Number)
			a, okA := at[number+"a"]
			b, okB := at[number+"b"]
			if !okA || !okB {
				continue
			}
			line := func(p, q plane.P2, color pdf.Color, width float64) {
				d.page.Line(pdf.Point{X: p[0], Y: p[1]}, pdf.Point{X: q[0], Y: q[1]}, color, width, 0)
			}
			line(a, b, white, 3.5) // the wall is open here
			u := plane.Unit(a, b)
			out := plane.Left(u)
			switch {
			case strings.Contains(o.Type, "window"):
				for _, side := range []float64{-1.8, 1.8} {
					line(a.Add(side, out), b.Add(side, out), black, 0.7)
				}
			case strings.Contains(o.Type, "door"):
				// towards the middle of the sketch, which is inside for the rooms people build
				var middle plane.P2
				for _, p := range points {
					middle = middle.Add(1/float64(len(points)), p)
				}
				if middle.Sub(a).Dot(out) < 0 {
					out = plane.P2{-out[0], -out[1]}
				}
				// the usual sign: the leaf standing open and the quarter circle it swings along
				width := plane.Dist(a, b)
				from := a.Add(width, out)
				line(a, from, black, 1.2)
				for k := 1; k <= 8; k++ {
					turn := float64(k) * math.Pi / 16
					to := a.Add(width*math.Cos(turn), out).Add(width*math.Sin(turn), u)
					line(from, to, grey, 0.5)
					from = to
				}
			}
		}
	}
}

// example draws one door between two rooms with everything that is measured there, in the space the storey plan
// left on its page.
func (d *drawer) example() {
	const height = 190.0
	if d.y-bottom < height {
		return
	}
	d.y -= 14
	d.text(margin, d.y, d.t["example"], 11, pdf.Bold, black, pdf.Left, 0)
	d.y -= 12
	d.paragraph(d.t["example_text"], 8, black, 0)
	base := d.y - 130
	left, right := margin+70.0, margin+290.0
	low, high := base+55, base+85 // the two faces of the wall
	a, b := left+70, right-70     // the edges of the door
	line := func(x0, y0, x1, y1 float64, color pdf.Color, width, dash float64) {
		d.page.Line(pdf.Point{X: x0, Y: y0}, pdf.Point{X: x1, Y: y1}, color, width, dash)
	}
	for _, part := range [][2]float64{{left, a}, {b, right}} {
		d.page.Rect(part[0], low, part[1]-part[0], high-low, wallColor)
	}
	line(left, base, left, low, wallColor, 3, 0)
	line(right, base, right, low, wallColor, 3, 0)
	line(left, base, right, base, wallColor, 3, 0)
	line(left, base+12, right, base+12, black, 0.6, 0) // a wall, from corner to corner
	d.text((left+right)/2, base+15, d.t["example_wall"], 8, pdf.Regular, black, pdf.Center, 0)
	line(a, low-7, b, low-7, black, 0.6, 0) // clear width
	d.text((a+b)/2, low-16, d.t["width"], 8, pdf.Regular, black, pdf.Center, 0)
	line(a-12, low, a-12, high, black, 0.6, 0) // thickness at the left edge
	d.text(a-15, low+11, d.t.Get("thickness", "label", "a"), 8, pdf.Regular, black, pdf.Right, 0)
	line(b+12, low, b+12, high, black, 0.6, 0)
	d.text(b+15, low+11, d.t.Get("thickness", "label", "b"), 8, pdf.Regular, black, pdf.Left, 0)
	line(a, low, b, high, red, 1.2, 0)  // from the left edge here to the left edge as seen from over there
	line(b, low, a, high, blue, 1.2, 4) // and the other one
	d.circle(plane.P2{a, low}, "a", black, 5.5)
	d.circle(plane.P2{b, low}, "b", black, 5.5)
	d.circle(plane.P2{b, high}, "a", grey, 5.5)
	d.circle(plane.P2{a, high}, "b", grey, 5.5)
	d.text((left+right)/2, high+10, d.t["example_there"], 8, pdf.Regular, grey, pdf.Center, 0)
	d.text((left+right)/2, base+28, d.t["example_here"], 8, pdf.Regular, grey, pdf.Center, 0)
	key := right + 20
	line(key, high-4, key+20, high-4, red, 1.2, 0)
	d.text(key+25, high-7, d.t.Get("cross", "label", "a–a"), 8, pdf.Regular, black, pdf.Left, 0)
	line(key, high-20, key+20, high-20, blue, 1.2, 4)
	d.text(key+25, high-23, d.t.Get("cross", "label", "b–b"), 8, pdf.Regular, black, pdf.Left, 0)
	d.y = base - 8
}
