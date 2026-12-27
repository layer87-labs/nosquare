package draw

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

const (
	marginLeft, margin = 20.0, 10.0 // filing margin and the other margins, mm
	blockWidth         = 180.0      // of the title block, also the width of a sheet folded to A4
	blockGap           = 5.0
	small              = 1.8 // height of small texts, mm
)

type format struct {
	name          string
	width, height float64
	strip         bool // not a standard format
}

var formats = []format{
	{"A4", 210, 297, false}, {"A4 quer", 297, 210, false}, {"A3", 420, 297, false}, {"A3 hoch", 297, 420, false},
	{"A2", 594, 420, false}, {"A2 hoch", 420, 594, false}, {"A1", 841, 594, false}, {"A0", 1189, 841, false},
}

var (
	sheetInk   = ink("A-SHEET", "thin")
	sheetFrame = ink("A-SHEET", "cut")
	sheetText  = ink("A-SHEET-TEXT", "thin")
)

// Sheet is a drawing on paper, ready to be written.
type Sheet struct {
	Drawing, Paper *Canvas // in mm of the building, and of the paper
	Width, Height  float64
	Origin         p2 // place of the origin of the building on the paper
	Size           string
	Title          string
	Name           string // for the file
	NotMade        string // why the drawing could not be computed; the sheet says so instead
}

// Scale is the number after 1:.
func (s *Sheet) Scale() float64 { return s.Drawing.Scale }

// drawing is what a view hands over to be put on a sheet.
type drawing struct {
	canvas   *Canvas
	title    string
	name     string
	storeys  []string
	subtitle string
	north    bool
	blocks   []*Canvas // legends, tables; paper mm, origin at the top left corner
	notes    []string
	arranged *arrangement // when the views have been placed already
	notMade  bool         // it only says that it could not be made: nothing on it has a scale
}

type arrangement struct {
	size          string
	width, height float64
	places        []p2 // top left corners of the blocks
	origin        p2
}

// Meta is what the title block says about the making of the drawing.
type Meta struct{ Date, Author string }

func wrap(text string, width, height float64) []string {
	lines := []string{""}
	for _, word := range strings.Fields(text) {
		last := &lines[len(lines)-1]
		longer := strings.TrimSpace(*last + " " + word)
		if *last == "" || textWidth(longer, height, false) <= width {
			*last = longer
		} else {
			lines = append(lines, word)
		}
	}
	return lines
}

// fit shortens a text with an ellipsis.
func fit(text string, width, height float64, bold bool) string {
	if textWidth(text, height, bold) <= width {
		return text
	}
	letters := []rune(text)
	for len(letters) > 0 && textWidth(string(letters)+"…", height, bold) > width {
		letters = letters[:len(letters)-1]
	}
	return strings.TrimRight(string(letters), " ") + "…"
}

// write puts a text on the paper, left of its middle line by default.
func (c *Canvas) write(x, y float64, text string, height float64, change ...func(*Text)) {
	t := Text{At: p2{x, y}, Value: text, Height: height, Style: sheetText, Align: Left}
	for _, do := range change {
		do(&t)
	}
	c.add(t)
}

func bold(t *Text)     { t.Bold = true }
func centered(t *Text) { t.Align = Center }
func toRight(t *Text)  { t.Align = Right }
func onBase(t *Text)   { t.Base = true }

func (m *Model) compose(d *drawing, number, total int, meta Meta) (*Sheet, error) {
	low, high := d.canvas.bounds()
	k := d.canvas.Scale
	extra := m.blocksOf(d)
	a := d.arranged
	if a == nil {
		var region [4]float64
		var err error
		if a, region, err = layout(p2{(high[0]-low[0])/k + 2, (high[1]-low[1])/k + 2}, m.blockHeights(d)); err != nil {
			return nil, err
		}
		a.origin = p2{
			(region[0]+region[2])/2 - (low[0]+high[0])/2/k, (region[1]+region[3])/2 - (low[1]+high[1])/2/k,
		}
	}
	paper := newCanvas(1, m.numbers)
	paper.ring(sheetFrame, "", rectangle(marginLeft, margin, a.width-margin, a.height-margin)...)
	for i, block := range append([]*Canvas{m.titleBlock(d, number, total, meta, a.size)}, extra...) {
		paper.paste(block, a.places[i])
	}
	return &Sheet{
		Drawing: d.canvas, Paper: paper, Width: a.width, Height: a.height, Origin: a.origin, Size: a.size,
		Title: m.name(m.g.Building.Named) + ": " + d.title, Name: d.name,
	}, nil
}

// blocksOf are the scale bar and the other blocks of a drawing.
func (m *Model) blocksOf(d *drawing) []*Canvas {
	if d.notMade {
		return d.blocks
	}
	return append([]*Canvas{m.scaleBar(d.canvas.Scale, d.north)}, d.blocks...)
}

// blockHeights are those of the title block, the scale bar and the other blocks of a drawing.
func (m *Model) blockHeights(d *drawing) []float64 {
	blocks := append([]*Canvas{m.titleBlock(d, 1, 1, Meta{}, "A4")}, m.blocksOf(d)...)
	heights := make([]float64, len(blocks))
	for i, b := range blocks {
		low, _ := b.bounds()
		heights[i] = -low[1]
	}
	return heights
}

// formatsFor lists sheets by size: the standard ones, and strips with the height of a standard sheet that are a given
// width or a block more.
func formatsFor(least float64) []format {
	result := slices.Clone(formats)
	for _, f := range formats {
		if len(f.name) != 2 || f.name == "A4" {
			continue
		}
		for _, extra := range []float64{0, blockWidth + blockGap} {
			if w := math.Ceil(settled((least+marginLeft+margin+extra)/10)) * 10; w > f.width {
				result = append(result, format{f.name + " × " + general(w), w, f.height, true})
			}
		}
	}
	// a strip has to save a third of the paper to be worth it
	size := func(f format) float64 {
		if f.strip {
			return f.width * f.height * 1.5
		}
		return f.width * f.height
	}
	slices.SortStableFunc(result, func(a, b format) int { return compare(size(a), size(b)) })
	return result
}

func (f format) label() string {
	if f.strip {
		return f.name
	}
	return f.name[:2]
}

// columns are ways to put the blocks into columns from the lower right corner.
type columns struct {
	count  int
	height float64 // of the highest column
	places []p2    // top left corners
}

func columnsOf(heights []float64, f format) []columns {
	width, height := f.width-marginLeft-margin, f.height-2*margin
	total := 0.0
	for _, h := range heights {
		total += h
	}
	var result []columns
	for count := 1; count <= max(1, int((width+0.1)/blockWidth)); count++ {
		limit := max(heights[0], total/float64(count))
		stacks := stack(heights, limit)
		for i := 0; i < 40 && len(stacks) > count; i++ {
			limit *= 1.05
			stacks = stack(heights, limit)
		}
		if len(stacks) > count {
			continue
		}
		c := columns{count: len(stacks)}
		i := 0
		for n, size := range stacks {
			y := margin
			for range size {
				y += heights[i]
				c.places = append(c.places, p2{f.width - margin - blockWidth*float64(n+1), y})
				i++
			}
			c.height = max(c.height, y-margin)
		}
		if c.height <= height {
			result = append(result, c)
		}
	}
	return result
}

// stack fills columns up to a height one after the other and returns how many blocks each one has.
func stack(heights []float64, limit float64) []int {
	stacks, room := []int{1}, limit-heights[0]
	for _, h := range heights[1:] {
		if h <= room+1e-6 {
			stacks[len(stacks)-1]++
			room -= h
		} else {
			stacks = append(stacks, 1)
			room = limit - h
		}
	}
	return stacks
}

func tooLarge() error {
	return fault.New(fault.Scale, "--scale", "does not fit on a sheet of 841 mm height; use a smaller scale")
}

// layout finds the smallest sheet on which drawing and blocks fit: the drawing beside the blocks or above them.
func layout(need p2, heights []float64) (*arrangement, [4]float64, error) {
	for _, f := range formatsFor(max(need[0], need[1])) {
		most := -1.0 // of several ways to arrange a sheet the one with the most space around the drawing
		var best *arrangement
		var where [4]float64
		for _, c := range columnsOf(heights, f) {
			for _, r := range [][4]float64{
				{marginLeft, margin + c.height, f.width - margin, f.height - margin},
				{marginLeft, margin, f.width - margin - blockWidth*float64(c.count), f.height - margin},
			} {
				space := min(r[2]-r[0]-need[0], r[3]-r[1]-need[1])
				if space >= 0 && space > most+1e-9 {
					most, where = space, r
					best = &arrangement{size: f.label(), width: f.width, height: f.height, places: c.places}
				}
			}
		}
		if best != nil {
			return best, where, nil
		}
	}
	return nil, [4]float64{}, tooLarge()
}

// pack puts several views on the smallest sheet up to an area of largest mm². The views keep their order from the top
// left; the gaps between them grow until the sheet is filled. It returns the top left corners of the views, or nil.
func pack(sizes []p2, heights []float64, largest float64) (*arrangement, []p2) {
	least := 0.0
	for _, s := range sizes {
		least = max(least, s[0], s[1])
	}
	for _, f := range formatsFor(least) {
		if f.width*f.height > largest {
			continue
		}
		widest := 0.0 // of several ways to put the blocks the one that leaves the widest gaps
		var best *arrangement
		var corners []p2
		for _, c := range columnsOf(heights, f) {
			var taken [][4]float64
			for i, p := range c.places {
				taken = append(taken, [4]float64{p[0], p[1] - heights[i], p[0] + blockWidth, p[1]})
			}
			for gap := 5.0; gap <= 40; gap += 5 {
				found := arrange(sizes, taken, gap, f)
				if found == nil {
					break
				}
				if gap > widest {
					widest, corners = gap, found
					best = &arrangement{size: f.label(), width: f.width, height: f.height, places: c.places}
				}
			}
		}
		if best != nil {
			return best, corners
		}
	}
	return nil, nil
}

func arrange(sizes []p2, taken [][4]float64, gap float64, f format) []p2 {
	var boxes [][4]float64
	var result []p2
	lefts, tops := []float64{marginLeft + gap}, []float64{f.height - margin - gap}
	for _, s := range sizes {
		slices.Sort(lefts)
		slices.SortFunc(tops, func(a, b float64) int { return cmp.Compare(b, a) })
		spot, ok := firstFree(slices.Compact(tops), slices.Compact(lefts), func(x, y float64) bool {
			b := [4]float64{x, y - s[1], x + s[0], y}
			if b[2] > f.width-margin-gap || b[1] < margin+gap {
				return false
			}
			clear := func(o [4]float64) bool {
				return b[2]+gap <= o[0] || o[2]+gap <= b[0] || b[3]+gap <= o[1] || o[3]+gap <= b[1]
			}
			return !slices.ContainsFunc(boxes, func(o [4]float64) bool { return !clear(o) }) &&
				!slices.ContainsFunc(taken, func(o [4]float64) bool { return !clear(o) })
		})
		if !ok {
			return nil
		}
		boxes = append(boxes, [4]float64{spot[0], spot[1] - s[1], spot[0] + s[0], spot[1]})
		lefts, tops = append(lefts, spot[0]+s[0]+gap), append(tops, spot[1]-s[1]-gap)
		result = append(result, spot)
	}
	return result
}

func firstFree(tops, lefts []float64, free func(x, y float64) bool) (p2, bool) {
	for _, y := range tops {
		for _, x := range lefts {
			if free(x, y) {
				return p2{x, y}, true
			}
		}
	}
	return p2{}, false
}

type field struct {
	from, to    float64
	label, text string
	height      float64
}

func (m *Model) titleBlock(d *drawing, number, total int, meta Meta, size string) *Canvas {
	word, c := m.t.word, newCanvas(1, m.numbers)
	rounding := word["rounding"]
	if m.numbers.Precision > 0 {
		rounding = m.t.fill("rounding_fixed", "value", general(m.numbers.Precision))
	}
	units := m.t.fill("units", "storey", m.datumName())
	quality := m.qualityNotes(d.storeys)
	notes := append([]string{
		units + " " + rounding, quality[0], strings.Join(append(quality[1:], word["convention"]), " "),
	}, d.notes...)
	if missing := m.g.Incomplete(m.language); missing != "" {
		notes = slices.Insert(notes, 0, missing)
	}
	if len(m.rough) > 0 {
		notes = slices.Insert(notes, 0, m.t.fill("rough", "names", strings.Join(m.rough, ", ")))
	}
	if m.planned && m.hasPlanned() {
		notes = append(notes, word["planned_note"])
	}
	y := -4.5
	c.write(3, y, word["status"], 2.5, bold)
	y -= 1.2
	for _, note := range notes {
		for _, l := range wrap(note, blockWidth-6, small) {
			y -= 3.2
			c.write(3, y, l, small)
		}
	}
	y -= 3
	top := y
	content := d.title
	if d.subtitle != "" {
		content += ", " + d.subtitle
	}
	hash := m.g.InputHash[strings.LastIndexByte(m.g.InputHash, ':')+1:]
	drawn := []field{{62, 128, word["drawn"], cmp.Or(meta.Author, "Nosquare"), 2.5}}
	if date := meta.Date; date != "" {
		if day, err := time.Parse(time.DateOnly, date); err == nil {
			date = day.Format(word["date_layout"])
		}
		drawn[0].from = 95
		drawn = append(drawn, field{62, 95, word["date"], date, 2.5})
	}
	scale := "1:" + general(d.canvas.Scale)
	if d.notMade {
		scale = "–"
	}
	rows := []struct {
		height float64
		fields []field
	}{
		{15, []field{{0, 180, word["project"], m.name(m.g.Building.Named), 3.5}}},
		{17, []field{{0, 180, word["content"], content, 5}}},
		{11, append(drawn, []field{
			{0, 30, word["scale"], scale, 3.5}, {30, 62, word["size"], size, 2.5},
			{128, 155, word["state"], hash[:min(8, len(hash))], 2.5},
			{155, 180, word["sheet"], general(float64(number)) + " / " + general(float64(total)), 3.5},
		}...)},
	}
	for _, r := range rows {
		c.line(sheetInk, p2{0, y}, p2{blockWidth, y})
		for _, f := range r.fields {
			if f.from > 0 {
				c.line(sheetInk, p2{f.from, y}, p2{f.from, y - r.height})
			}
			c.write(f.from+2, y-3, f.label, small)
			space := f.to - f.from - 4
			for textWidth(f.text, f.height, true) > space && f.height > 2.5 {
				f.height -= 0.5
			}
			c.write(f.from+2, y-r.height+2, fit(f.text, space, f.height, true), f.height, bold, onBase)
		}
		y -= r.height
	}
	c.ring(sheetFrame, "", rectangle(0, y, blockWidth, 0)...)
	c.line(sheetInk, p2{0, top}, p2{blockWidth, top})
	return c
}

// datumName is the storey whose finished floor is level zero.
func (m *Model) datumName() string {
	if s := m.storey[m.g.Building.Datum.Storey]; s != nil {
		return m.name(s.Named)
	}
	return ""
}

// qualityNotes say how accurate the drawing is and where its numbers come from; the accuracy comes first.
func (m *Model) qualityNotes(storeys []string) []string {
	word := m.t.word
	total, measured, some, none, sure, placed := 0, 0, 0, 0, true, true
	for _, r := range m.rooms {
		if slices.Contains(storeys, r.Storey) {
			total++
			switch m.knows(r) {
			case certain:
				if r.Provenance == observation.Survey {
					measured++
				}
			case partial:
				some++
				sure = sure && m.placed(r.Points)
			case unmeasured:
				none, sure = none+1, false
			}
		}
	}
	notes := []string{word["accuracy_unknown"]}
	place, known := m.accuracy(storeys)
	if room, ok := m.roomAccuracy(storeys); known && ok {
		write := func(mm float64) string { return strings.Replace(general(mm/10), ".", word["decimal"], 1) }
		// a room cannot be less certain in itself than its corners are
		notes[0] = m.t.fill("accuracy", "room", write(min(room, place)), "place", write(place))
	}
	n, all := general(float64(measured)), general(float64(total))
	switch {
	case total == 0: // nothing to say about rooms
	case none == total:
		notes = append(notes, word["source_none"])
	case some > 0:
		notes = append(notes, m.t.fill("source_partly", "n", n, "some", general(float64(some)), "total", all))
	case measured == total:
		notes = append(notes, word["source_survey"])
	case measured == 0:
		notes = append(notes, word["source_plan"])
	default:
		notes = append(notes, m.t.fill("source_mixed", "n", n, "total", all))
	}
	for _, w := range m.walls {
		sure = sure && (m.stands(w) || !slices.Contains(storeys, w.Storey))
	}
	for _, o := range m.openings {
		placed = placed && (o.Determined || !slices.Contains(storeys, o.Storey))
	}
	if !sure {
		notes = append(notes, word["undetermined_note"])
	}
	if !placed {
		notes = append(notes, word["openings_assumed"])
	}
	return notes
}

func (m *Model) scaleBar(k float64, north bool) *Canvas {
	c := newCanvas(1, m.numbers)
	height := 15.0
	if north {
		height = 24
	}
	c.ring(sheetInk, "", rectangle(0, -height, blockWidth, 0)...)
	step := map[float64]float64{10: 200, 20: 400, 25: 500, 50: 1000, 100: 2000, 500: 10_000}[k]
	if step == 0 {
		step = 4000
	}
	y, x, d := -height/2-1, 8.0, step/k
	for i := range 5 {
		fill := black
		if i%2 == 1 {
			fill = white
		}
		c.ring(sheetInk, fill, rectangle(x+float64(i)*d, y, x+float64(i+1)*d, y+1.5)...)
	}
	for i := range 6 {
		label := strings.Replace(general(float64(i)*step/1000), ".", m.t.word["decimal"], 1)
		c.write(x+float64(i)*d, y+3.4, label, small, centered)
	}
	c.write(x+5*d+3, y+3.4, "m", small)
	c.write(x+5*d+10, y+0.7, "1:"+general(k), 2.5, bold)
	if north {
		m.northArrow(c, p2{164, -height / 2}, 7)
	}
	return c
}

func (m *Model) northArrow(c *Canvas, at p2, r float64) {
	if m.g.Building.North == nil {
		c.circle(at, r, sheetInk.dashed("undetermined"), "")
		c.write(at[0], at[1], "?", 3.5, bold, centered)
		for i, l := range wrap(m.t.word["north_unknown"], 30, small) {
			c.write(at[0]-r-3, at[1]+1.5-3.2*float64(i), l, small, toRight)
		}
		return
	}
	c.circle(at, r, sheetInk, "")
	sin, cos := sincos(*m.g.Building.North)
	u := p2{cos, sin}
	p := func(along, side float64) p2 { return at.Add(along*r, u).Add(side*r, plane.Left(u)) }
	c.ring(sheetInk, black, p(1, 0), p(-0.7, 0.45), p(-0.35, 0))
	c.ring(sheetInk, white, p(1, 0), p(-0.7, -0.45), p(-0.35, 0))
	c.write(p(1.4, 0)[0], p(1.4, 0)[1], m.t.word["north"], 3.5, bold, centered)
}

// legendRow has a function that draws a symbol around a point.
type legendRow struct {
	symbol func(*Canvas, p2)
	label  string
}

// legend has its origin at the top left corner, like every block.
func legend(title string, rows []legendRow, columns int) *Canvas {
	const height = 7.0
	c := newCanvas(1, Numbers{})
	width := blockWidth / float64(columns)
	per := (len(rows) + columns - 1) / columns
	c.write(3, -4.5, title, 2.5, bold)
	for i, r := range rows {
		x, y := float64(i/per)*width, -11-float64(i%per)*height
		r.symbol(c, p2{x + 9, y})
		lines := wrap(r.label, width-21, small)
		up := 0.0
		if textWidth(r.label, small, false) > width-21 {
			up = 1.4
		}
		for n, l := range lines[:min(2, len(lines))] {
			c.write(x+18, y-float64(n)*2.8+up, l, small)
		}
	}
	c.ring(sheetInk, "", rectangle(0, -9-float64(per)*height, blockWidth, 0)...)
	return c
}

func table(title string, head []string, rows [][]string, widths []float64) *Canvas {
	const height = 4.4
	c := newCanvas(1, Numbers{})
	c.write(3, -4.5, title, 2.5, bold)
	y := -8.0
	for i, cells := range append([][]string{head}, rows...) {
		x := 0.0
		for j, text := range cells {
			c.write(x+3, y-height/2, fit(text, widths[j]-4, small, i == 0), small, func(t *Text) { t.Bold = i == 0 })
			x += widths[j]
		}
		y -= height
		c.line(ink("A-SHEET", "dim"), p2{0, y}, p2{blockWidth, y})
	}
	c.ring(sheetInk, "", rectangle(0, y-2, blockWidth, 0)...)
	return c
}

// swatch shows a pattern as the drawing does: insulation is a zigzag only where its layers are drawn.
func swatch(pattern string, detailed bool) func(*Canvas, p2) {
	return func(c *Canvas, at p2) {
		r := rectangle(at[0]-6, at[1]-2.2, at[0]+6, at[1]+2.2)
		if pattern == "insulation" && detailed {
			c.add(Hatch{
				Areas: []area{{r}}, Pattern: pattern, Lines: zigzag(r, p2{1, 0}, []area{{r}}, 1), Style: ink("A-SHEET", "hatch"),
			})
		} else {
			c.hatch(plane.Polygon(r), pattern, "A-SHEET", "")
		}
		c.ring(sheetInk, "", r...)
	}
}

func stroke(pen, dash, color string) func(*Canvas, p2) {
	return func(c *Canvas, at p2) {
		c.line(ink("A-SHEET", pen).dashed(dash).in(color), at.Add(-6, p2{1, 0}), at.Add(6, p2{1, 0}))
	}
}

func (m *Model) materialLegend(used usedPatterns, detailed bool) *Canvas {
	var rows []legendRow
	for _, pattern := range sortedKeys(used) {
		_, unknown := used["unknown"]
		_, contradictory := used["contradictory"]
		var label string
		switch {
		case pattern == "contradictory" && unknown:
			continue // both are the same grey, so they share a row
		case pattern == "unknown" && contradictory:
			label = m.t.word["unknown_or_contradictory"]
		case pattern == "unknown":
			label = m.t.word["unknown_material"]
		case pattern == "contradictory":
			label = m.t.word["contradictory_material"]
		default:
			label = cmp.Or(m.t.patterns[pattern], pattern)
			if names := sortedKeys(used[pattern]); len(names) > 0 {
				label += ": " + strings.Join(names, ", ")
			}
		}
		rows = append(rows, legendRow{swatch(pattern, detailed), label})
	}
	return legend(m.t.word["materials"], rows, 2)
}

func sortedKeys[V any](of map[string]V) []string {
	keys := make([]string, 0, len(of))
	for key := range of {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func (m *Model) planDrawing(storey string, scale float64, markers []Marker) *drawing {
	p := m.newPlan(storey, scale)
	p.markers = markers
	p.draw()
	if m.around && m.onGround(p.storey) {
		first := len(p.Items)
		m.plot(p.Canvas, m.house(), plotStyle{color: pale})
		p.under(first)
	}
	// A drawing without anything is dropped together with its notes, and marks or posts alone explain nothing.
	low, high := p.Canvas.bounds()
	nothing := math.IsInf(low[0], 0)
	if nothing {
		low, high = p2{}, p2{}
	}
	if nothing || m.withoutOutline(p.storey) {
		var spots []spot
		for _, up := range []float64{0, 10, -10, 20, -20} {
			spots = append(spots, spot{p2{(low[0] + high[0]) / 2, (low[1]+high[1])/2 + p.mm(up)}, m.t.word["no_outline"], 0})
		}
		p.place(spots, lettering{style: sheetText, mask: true})
	}
	d := &drawing{
		canvas: p.Canvas, title: m.t.word["plan"] + " " + m.name(m.storey[storey].Named), name: "plan-" + shortID(storey, "s-"),
		storeys: []string{storey}, north: true,
	}
	if len(p.used) > 0 {
		d.blocks = []*Canvas{m.materialLegend(p.used, p.Scale <= 50)}
	}
	d.notes = slices.Concat(m.lostLines(storey, ""), m.withoutSheet(), m.leftOut())
	if m.around && m.onGround(p.storey) {
		d.notes = append(d.notes, m.plannedNote(m.plannedOutside(), 20)...)
	}
	return d
}

func shortID(id, prefix string) string { return strings.TrimPrefix(id, prefix) }
