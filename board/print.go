package board

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/pdf"
)

// Print says how the sheet for the door is made.
type Print struct {
	Boards    []string // nodes; none means all
	Landscape bool
	Title     string // heading instead of the name of the box
}

const (
	margin   = 30.0
	maxPages = 100
)

// The most modules drawn side by side, so that what is written on a device stays readable.
const (
	portraitModules  = 24
	landscapeModules = 36
)

// tints tell the residual current devices apart; the table names them too, so a black and white print loses nothing.
var tints = []pdf.Color{{R: 0.78, G: 0.87, B: 1}, {R: 0.79, G: 0.94, B: 0.78}, {R: 1, G: 0.87, B: 0.68},
	{R: 0.91, G: 0.82, B: 0.98}, {R: 0.73, G: 0.93, B: 0.93}, {R: 1, G: 0.82, B: 0.86}, {R: 0.96, G: 0.94, B: 0.66}}

var (
	white = pdf.Color{R: 1, G: 1, B: 1}
	plain = pdf.Color{R: 0.91, G: 0.92, B: 0.93}
	rail  = pdf.Color{R: 0.72, G: 0.74, B: 0.78}
)

// Notice is what every print of a box says.
func Notice(lang string) string {
	return i18n.T(lang, "This is a record of what somebody entered. It is no proof that anything is dead. Work on the box is for electricians.")
}

// Rating is the protection in the short form written on devices, e.g. "B16 3p".
func Rating(d *building.Device) string {
	var parts []string
	if d.Rating > 0 {
		unit := " A"
		if d.Characteristic != "" {
			unit = ""
		}
		parts = append(parts, d.Characteristic+strconv.FormatFloat(d.Rating, 'f', -1, 64)+unit)
	}
	if d.Residual > 0 {
		parts = append(parts, strconv.FormatFloat(d.Residual, 'f', -1, 64)+" mA")
	}
	switch {
	case d.Neutral:
		parts = append(parts, strconv.Itoa(max(d.Poles, 1))+"+N")
	case d.Poles > 1:
		parts = append(parts, strconv.Itoa(d.Poles)+"p")
	}
	return strings.Join(parts, " ")
}

// Mark is the label of a device, with a question mark when nobody is sure about it.
func Mark(d *building.Device) string {
	switch {
	case d.Kind == "blank":
		return ""
	case d.Kind == "free":
		return "–"
	case d.State != "known":
		return Label(d) + " ?"
	}
	return Label(d)
}

type sheet struct {
	doc    *pdf.Document
	page   *pdf.Page
	wrap   *pdf.Flow // only for breaking lines
	y      float64
	lang   string
	colors map[string]pdf.Color // by id of a residual current device, of the box being printed
	foot   string
	view   *View
	repeat func()
	// of a row of devices: a box with many rows gets lower ones, so that it stays on one sheet
	rowHeight float64
}

func (s *sheet) text(x, y float64, value string, size float64, font pdf.Font, color pdf.Color, align pdf.Align, width float64) {
	s.page.Text(s.doc, x, y, value, font, size, color, align, width)
}

// lines breaks a text into at most n lines of the width.
func (s *sheet) lines(value string, font pdf.Font, size, width float64, n int) []string {
	lines := s.wrap.Wrap(value, font, width*pdf.Size/size)
	if len(lines) > n {
		lines = lines[:n]
		lines[n-1] += " …"
	}
	return lines
}

func (s *sheet) newPage() error {
	if s.doc.Pages() >= maxPages {
		return fault.New(fault.Limit, "pdf", "the sheet would have more than %d pages; print one box at a time", maxPages)
	}
	s.page, s.y = s.doc.AddPage(), s.doc.Height-margin
	width := s.doc.Width - 2*margin
	s.text(margin, 30, Notice(s.lang), 8, pdf.Regular, pdf.Grey, pdf.Left, width)
	s.text(margin, 19, s.foot+" · "+i18n.T(s.lang, "page %d", s.doc.Pages()), 8, pdf.Regular, pdf.Grey, pdf.Left, width)
	return nil
}

func (s *sheet) room(height float64) error {
	if s.y-height >= 46 {
		return nil
	}
	if err := s.newPage(); err != nil {
		return err
	}
	if s.repeat != nil {
		s.repeat()
	}
	return nil
}

func (s *sheet) outline(x, y, w, h float64, color pdf.Color, width, dash float64) {
	corners := []pdf.Point{{X: x, Y: y}, {X: x + w, Y: y}, {X: x + w, Y: y + h}, {X: x, Y: y + h}}
	for i, a := range corners {
		s.page.Line(a, corners[(i+1)%4], color, width, dash)
	}
}

func (s *sheet) tint(x *Item) pdf.Color {
	if c, ok := s.colors[x.ResidualID]; ok {
		return c
	}
	return plain
}

// part is a piece of a row that is drawn as one strip: from module from up to, not including, module to.
type part struct {
	row      int
	from, to float64
	name     string
}

// parts splits the rows of a box into strips of at most most modules, without cutting a device in two.
func parts(box *Box, most int) []part {
	var result []part
	end := float64(box.Modules) + 1
	for row := 1; row <= box.Rows; row++ {
		var strips []part
		for from := 1.0; from < end; {
			to := min(from+float64(most), end)
			for _, x := range box.Items {
				if d := x.Device; d.Row == row && d.Slot < to && d.Slot+d.Width > to && d.Slot > from {
					to = d.Slot
				}
			}
			strips = append(strips, part{row: row, from: from, to: to})
			from = to
		}
		for i := range strips {
			strips[i].name = strconv.Itoa(row)
			if len(strips) > 1 {
				strips[i].name += string(rune('a' + i%26))
			}
		}
		result = append(result, strips...)
	}
	return result
}

// drawing shows the box as it looks: rows of modules with the devices on them.
func (s *sheet) drawing(box *Box) error {
	most := portraitModules
	if s.doc.Width > s.doc.Height {
		most = landscapeModules
	}
	module := min((s.doc.Width-2*margin-18)/float64(min(box.Modules, most)), 48)
	left := margin + 18
	rows := parts(box, most)
	s.rowHeight = 72
	if len(rows) > 3 {
		s.rowHeight = 65
	}
	for _, p := range rows {
		if err := s.room(s.rowHeight + 8); err != nil {
			return err
		}
		bottom, long := s.y-s.rowHeight, p.to-p.from
		s.page.Rect(left-3, bottom-3, module*long+6, s.rowHeight+6, pdf.Shaded)
		s.page.Rect(left, bottom+s.rowHeight/2-2, module*long, 4, rail)
		s.text(margin-4, bottom+s.rowHeight/2-4, p.name, 12, pdf.Bold, pdf.Grey, pdf.Left, 0)
		if p.from > 1 || p.to < float64(box.Modules)+1 {
			s.text(margin-4, bottom+s.rowHeight/2-14, fmt.Sprintf("%.0f–%.0f", p.from, p.to-1), 6, pdf.Regular, pdf.Grey, pdf.Left, 0)
		}
		for _, x := range box.Items {
			d := x.Device
			if d.Row != p.row || d.Slot < p.from || d.Slot >= p.to {
				continue
			}
			from := left + (d.Slot-p.from)*module
			wide := min(d.Width*module, left+module*long-from)
			s.device(x, from+0.6, bottom, wide-1.2)
		}
		s.y = bottom - 10
	}
	return nil
}

func (s *sheet) device(x *Item, left, bottom, width float64) {
	d := x.Device
	middle, inner := left+width/2, width-2
	switch d.Kind {
	case "free":
		s.page.Rect(left, bottom+6, width, s.rowHeight-12, white)
		s.outline(left, bottom+6, width, s.rowHeight-12, pdf.Grey, 0.6, 3)
		if s.doc.TextWidth(x.Kind, pdf.Regular, 7) <= inner {
			s.text(middle, bottom+s.rowHeight/2-3, x.Kind, 7, pdf.Regular, pdf.Grey, pdf.Center, inner)
		}
		return
	case "blank":
		s.page.Rect(left, bottom+3, width, s.rowHeight-6, white)
		s.outline(left, bottom+3, width, s.rowHeight-6, rail, 0.6, 0)
		return
	}
	s.page.Rect(left, bottom, width, s.rowHeight, s.tint(x))
	s.outline(left, bottom, width, s.rowHeight, pdf.Black, 0.7, 0)

	// the number first and large: people look for "F4" before anything else
	largest := func(text string) float64 {
		for size := 15.0; size >= 8; size -= 0.5 {
			if s.doc.TextWidth(text, pdf.Bold, size) <= inner {
				return size
			}
		}
		return 0
	}
	mark, label := Mark(d), Label(d)
	upright, below := largest(mark), 0.0
	if upright >= 11 || upright > 0 && mark == label {
		s.text(middle, bottom+s.rowHeight-15, mark, upright, pdf.Bold, pdf.Black, pdf.Center, inner)
	} else if size := largest(label); size > 0 {
		s.text(middle, bottom+s.rowHeight-15, label, size, pdf.Bold, pdf.Black, pdf.Center, inner)
		s.text(middle, bottom+s.rowHeight-26, "?", 10, pdf.Bold, pdf.Black, pdf.Center, inner)
		below = 9
	} else {
		size := min(12, inner/0.95)
		for size > 6 && s.doc.TextWidth(mark, pdf.Bold, size) > s.rowHeight-26 {
			size -= 0.5
		}
		s.page.TextUp(s.doc, middle+0.35*size, bottom+23, mark, pdf.Bold, size, pdf.Black)
		s.base(x, middle, bottom, width)
		return
	}
	if rating := Rating(d); rating != "" {
		if first, _, more := strings.Cut(rating, " "); more && s.doc.TextWidth(rating, pdf.Regular, 6.5) > inner {
			rating = first
		}
		if s.doc.TextWidth(rating, pdf.Regular, 6.5) <= inner {
			s.text(middle, bottom+s.rowHeight-25-below, rating, 8, pdf.Regular, pdf.Black, pdf.Center, inner)
		}
	}
	// words are never cut and never tiny here: where they do not fit, the table alone says what it is
	if size := s.fit(x.What, inner); size > 0 {
		lines := s.lines(x.What, pdf.Regular, size, inner, 2)
		if below > 0 {
			lines = lines[:min(len(lines), 1)]
			if len(s.wrap.Wrap(x.What, pdf.Regular, inner*pdf.Size/size)) > 1 {
				lines = nil
			}
		}
		for i, line := range lines {
			s.text(middle, bottom+32-below/2-float64(i)*8, line, size, pdf.Regular, pdf.Black, pdf.Center, inner)
		}
	}
	s.base(x, middle, bottom, width)
}

// base writes the residual current device in front and the phase at the foot of a device; both read in black and
// white too.
func (s *sheet) base(x *Item, middle, bottom, width float64) {
	inner := width - 2
	if x.Residual != "" && x.ResidualID != x.Device.ID {
		tag := x.Residual + s.elsewhere(x)
		if wide := s.doc.TextWidth(tag, pdf.Bold, 6.5); wide+2 <= inner {
			s.page.Rect(middle-wide/2-1.5, bottom+12.5, wide+3, 8.5, white)
			s.outline(middle-wide/2-1.5, bottom+12.5, wide+3, 8.5, pdf.Black, 0.3, 0)
			s.text(middle, bottom+14.5, tag, 6.5, pdf.Bold, pdf.Black, pdf.Center, inner)
		}
	}
	if len(x.Phases) > 0 {
		phases := strings.Join(x.Phases, " ")
		if len(x.Phases) == 3 {
			phases = "3~"
		}
		if s.doc.TextWidth(phases, pdf.Bold, 6) <= inner {
			s.text(middle, bottom+3.5, phases, 7, pdf.Bold, pdf.Black, pdf.Center, inner)
		}
	}
}

// elsewhere marks a residual current device that sits in another box.
func (s *sheet) elsewhere(x *Item) string {
	if r := s.view.items[x.ResidualID]; r != nil && r.Board != x.Board {
		return "*"
	}
	return ""
}

// fit is the largest size from 7.5 down to 6.5 at which the text takes at most two lines and no word is cut, or 0.
func (s *sheet) fit(text string, width float64) float64 {
	for size := 7.5; size >= 6.5; size -= 0.5 {
		cut := slices.ContainsFunc(strings.Fields(text), func(word string) bool { return s.doc.TextWidth(word, pdf.Regular, size) > width })
		if !cut && len(s.wrap.Wrap(text, pdf.Regular, width*pdf.Size/size)) <= 2 {
			return size
		}
	}
	return 0
}

// legend names the colours and says what is fed twice.
func (s *sheet) legend(box *Box) error {
	var ids, names []string
	unsure := false
	for _, x := range box.Items {
		unsure = unsure || x.Device.State != "known" && x.Device.Kind != "blank" && x.Device.Kind != "free"
		if _, ok := s.colors[x.ResidualID]; !ok || slices.Contains(ids, x.ResidualID) {
			continue
		}
		r := s.view.items[x.ResidualID]
		name := x.Residual + s.elsewhere(x)
		if r.Board != x.Board {
			name += " – " + s.view.Box(r.Board).Name
		}
		name = i18n.T(s.lang, "behind %s", name)
		if r.Device.Residual > 0 {
			name += " (" + strconv.FormatFloat(r.Device.Residual, 'f', -1, 64) + " mA)"
		}
		ids, names = append(ids, x.ResidualID), append(names, name)
	}
	if len(names) > 0 {
		ids, names = append(ids, ""), append(names, i18n.T(s.lang, "no residual current device recorded"))
	}
	if err := s.room(30); err != nil {
		return err
	}
	x := margin
	for i, name := range names {
		w := 28 + s.doc.TextWidth(name, pdf.Regular, 8)
		if x+w > s.doc.Width-margin && x > margin {
			x, s.y = margin, s.y-12
		}
		color, ok := s.colors[ids[i]]
		if !ok {
			color = plain
		}
		s.page.Rect(x, s.y-8, 10, 9, color)
		s.outline(x, s.y-8, 10, 9, pdf.Grey, 0.4, 0)
		s.text(x+14, s.y-7, name, 8, pdf.Regular, pdf.Black, pdf.Left, 0)
		x += w
	}
	if len(names) > 0 {
		s.y -= 12
	}
	var notes []string
	if unsure {
		notes = append(notes, i18n.T(s.lang, "? = assumed or not known; check before you rely on it"))
	}
	var twice []string
	for _, x := range box.Items {
		if len(x.AlsoFedBy) > 0 {
			twice = append(twice, Label(x.Device)+" + "+strings.Join(x.AlsoFedBy, " + "))
		}
	}
	if len(twice) > 0 {
		notes = append(notes, i18n.T(s.lang, "Fed from more than one device, switching one off may not be enough: %s", strings.Join(twice, "; ")))
	}
	for _, note := range notes {
		for _, line := range s.lines(note, pdf.Bold, 8, s.doc.Width-2*margin, 6) {
			if err := s.room(11); err != nil {
				return err
			}
			s.text(margin, s.y-7, line, 8, pdf.Bold, pdf.Black, pdf.Left, s.doc.Width-2*margin)
			s.y -= 11
		}
	}
	s.y -= 5
	return nil
}

// small are the devices people do not search for on the door; their lines are set smaller.
func small(kind string) bool {
	return slices.Contains([]string{"main_switch", "meter", "surge_protection", "terminals", "power_supply", "patch_panel"}, kind)
}

// table lists number, rooms, what, protection, residual current device and phase.
func (s *sheet) table(box *Box) error {
	full := s.doc.Width - 2*margin
	heads := [6]string{i18n.T(s.lang, "No."), i18n.T(s.lang, "Rooms"), i18n.T(s.lang, "What"), i18n.T(s.lang, "Protection"),
		i18n.T(s.lang, "RCD"), i18n.T(s.lang, "Phase")}
	widths := [6]float64{40, 0, 0, 84, 30, 44}
	rest := full - 40 - 84 - 30 - 44
	widths[1], widths[2] = rest*0.53, rest*0.47
	header := func() {
		s.page.Rect(margin, s.y-14, full, 14, pdf.Black)
		x := margin
		for i, h := range heads {
			s.text(x+3, s.y-10, h, 8, pdf.Bold, white, pdf.Left, widths[i]-5)
			x += widths[i]
		}
		s.y -= 14
	}
	if err := s.room(50); err != nil {
		return err
	}
	header()
	s.repeat = header
	defer func() { s.repeat = nil }()
	rule := func() {
		s.page.Line(pdf.Point{X: margin, Y: s.y}, pdf.Point{X: margin + full, Y: s.y}, rail, 0.5, 0)
	}
	line := func(tint pdf.Color, size float64, color pdf.Color, cells [6]string) error {
		var wrapped [6][]string
		n := 1
		font := func(i int) pdf.Font {
			if i == 0 {
				return pdf.Bold
			}
			return pdf.Regular
		}
		for i, cell := range cells {
			wrapped[i] = s.lines(cell, font(i), size, widths[i]-6, 6)
			n = max(n, len(wrapped[i]))
		}
		leading := size + 1.5
		height := float64(n)*leading + 2.5
		if err := s.room(height); err != nil {
			return err
		}
		s.page.Rect(margin, s.y-height, widths[0], height, tint)
		x := margin
		for i, lines := range wrapped {
			for k, text := range lines {
				s.text(x+3, s.y-size-0.5-float64(k)*leading, text, size, font(i), color, pdf.Left, widths[i]-5)
			}
			x += widths[i]
		}
		s.y -= height
		rule()
		return nil
	}
	// the outputs of an actuator or ports of a panel, two side by side
	channels := func(x *Item) error {
		half := full / 2
		for i := 0; i < len(x.Channels); i += 2 {
			var wrapped [2][]string
			n := 1
			for k := range wrapped {
				if i+k < len(x.Channels) {
					c := x.Channels[i+k]
					text := c.What
					if rooms := strings.Join(c.Rooms, ", "); rooms != "" && rooms != text {
						text += " · " + rooms
					}
					wrapped[k] = s.lines(text, pdf.Regular, 7.5, half-46, 3)
					n = max(n, len(wrapped[k]))
				}
			}
			height := float64(n)*9 + 2.5
			if err := s.room(height); err != nil {
				return err
			}
			for k, lines := range wrapped {
				if i+k >= len(x.Channels) {
					continue
				}
				left := margin + float64(k)*half
				s.text(left+3, s.y-8, Label(x.Device)+"."+x.Channels[i+k].Name, 7.5, pdf.Bold, pdf.Black, pdf.Left, 38)
				for j, text := range lines {
					s.text(left+43, s.y-8-float64(j)*9, text, 7.5, pdf.Regular, pdf.Black, pdf.Left, half-46)
				}
			}
			s.y -= height
			rule()
		}
		return nil
	}
	for _, x := range box.Items {
		d := x.Device
		if d.Kind == "blank" || d.Kind == "free" {
			continue
		}
		what := x.What
		if what != x.Kind && d.Kind != "breaker" {
			what += " (" + x.Kind + ")"
		}
		// the warning before the note: a long note is cut off at the end
		if len(x.AlsoFedBy) > 0 {
			what += " – " + i18n.T(s.lang, "also fed by %s", strings.Join(x.AlsoFedBy, ", "))
		}
		if d.Note != "" {
			what += " – " + d.Note
		}
		residual := x.Residual + s.elsewhere(x)
		if x.ResidualID == d.ID {
			residual = ""
		}
		phases := strings.Join(x.Phases, " ")
		if phases == "" && d.Kind != "terminals" && d.Kind != "patch_panel" {
			phases = "?"
		}
		rooms := strings.Join(x.Rooms, ", ")
		if len(x.Channels) > 0 {
			// the outputs below name theirs; here only those of circuits the device protects itself
			var own []string
			for _, c := range d.Circuits {
				own = append(own, s.view.nodes(c)...)
			}
			rooms = strings.Join(s.view.roomNames(own), ", ")
		}
		size, color := 9.0, pdf.Black
		if small(d.Kind) {
			size, color = 7.5, pdf.Grey
		}
		if err := line(s.tint(x), size, color, [6]string{Mark(d), rooms, what, Rating(d), residual, phases}); err != nil {
			return err
		}
		if err := channels(x); err != nil {
			return err
		}
	}
	// a line to note a change by hand
	s.repeat = nil
	if err := s.room(24); err != nil {
		return err
	}
	x := margin
	for _, head := range []string{i18n.T(s.lang, "Changed on"), i18n.T(s.lang, "by")} {
		s.text(x, s.y-18, head, 9, pdf.Regular, pdf.Black, pdf.Left, 0)
		from := x + s.doc.TextWidth(head, pdf.Regular, 9) + 5
		s.page.Line(pdf.Point{X: from, Y: s.y - 19}, pdf.Point{X: from + 150, Y: s.y - 19}, pdf.Grey, 0.5, 0)
		x = from + 170
	}
	s.y -= 24
	return nil
}

func (v *View) document(p Print) (*pdf.Document, error) {
	width, height := pdf.PaperWidth, pdf.PaperHeight
	if p.Landscape {
		width, height = height, width
	}
	doc, err := pdf.New(width, height)
	if err != nil {
		return nil, err
	}
	s := &sheet{doc: doc, wrap: &pdf.Flow{Doc: doc}, view: v, lang: v.lang}
	for _, box := range v.Boxes {
		if len(p.Boards) > 0 && !slices.Contains(p.Boards, box.Node) {
			continue
		}
		title := v.title(box, p)
		date := box.Date
		if date == "" {
			date = "–"
		}
		// colours tell the residual current devices of one box apart; the table names them too
		s.colors = map[string]pdf.Color{}
		for _, x := range box.Items {
			if _, ok := s.colors[x.ResidualID]; !ok && x.ResidualID != "" {
				s.colors[x.ResidualID] = tints[len(s.colors)%len(tints)]
			}
		}
		version := i18n.T(v.lang, "as of %s, version %s", date, box.Version)
		s.foot = title + " · " + version
		if err := s.newPage(); err != nil {
			return nil, err
		}
		full := width - 2*margin
		s.text(margin, s.y-20, title, 22, pdf.Bold, pdf.Black, pdf.Left, full)
		s.y -= 26
		var head []string
		if box.Where != "" {
			head = append(head, box.Where)
		}
		if box.FedBy != "" {
			head = append(head, i18n.T(v.lang, "fed by %s", box.FedBy))
		}
		s.text(margin, s.y-12, strings.Join(append(head, version), " · "), 11, pdf.Regular, pdf.Black, pdf.Left, full)
		s.y -= 20
		if box.Note != "" {
			for _, line := range s.lines(box.Note, pdf.Regular, 10, full, 4) {
				s.text(margin, s.y-10, line, 10, pdf.Regular, pdf.Black, pdf.Left, full)
				s.y -= 12
			}
		}
		s.y -= 6
		if err := s.drawing(box); err != nil {
			return nil, err
		}
		if err := s.legend(box); err != nil {
			return nil, err
		}
		if err := s.table(box); err != nil {
			return nil, err
		}
	}
	if doc.Pages() == 0 {
		return nil, fault.New(fault.Ref, "board", "no such box")
	}
	doc.Title = i18n.T(v.lang, "Distribution board")
	return doc, nil
}

// WritePDF prints the sheet for the door of each box.
func (v *View) WritePDF(w io.Writer, p Print) error {
	doc, err := v.document(p)
	if err != nil {
		return err
	}
	return doc.Write(w)
}
