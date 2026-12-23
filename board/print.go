package board

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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
	margin     = 30.0
	rowHeight  = 62.0
	textSize   = 10.0
	lineHeight = 12.5
	maxPages   = 100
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

// Version identifies the content of a box as printed.
func Version(x *building.Board) string {
	data, _ := json.Marshal(x) // a loaded board holds nothing that JSON cannot
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:3])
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
	colors map[string]pdf.Color // by id of a residual current device
	foot   string
	repeat func()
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

// drawing shows the box as it looks: rows of modules with the devices on them.
func (s *sheet) drawing(box *Box) error {
	module := min((s.doc.Width-2*margin-16)/float64(box.Modules), 64)
	left := margin + 16
	for row := 1; row <= box.Rows; row++ {
		if err := s.room(rowHeight + 8); err != nil {
			return err
		}
		bottom := s.y - rowHeight
		s.page.Rect(left-3, bottom-3, module*float64(box.Modules)+6, rowHeight+6, pdf.Shaded)
		s.page.Rect(left, bottom+rowHeight/2-2, module*float64(box.Modules), 4, rail)
		s.text(margin, bottom+rowHeight/2-4, strconv.Itoa(row), 12, pdf.Bold, pdf.Grey, pdf.Left, 0)
		for _, x := range box.Items {
			d := x.Device
			if d.Row != row || d.Slot-1 >= float64(box.Modules) {
				continue
			}
			from := left + (d.Slot-1)*module
			wide := min(d.Width*module, left+module*float64(box.Modules)-from)
			s.device(x, from+0.8, bottom, wide-1.6)
		}
		s.y = bottom - 12
	}
	return nil
}

func (s *sheet) device(x *Item, left, bottom, width float64) {
	d := x.Device
	middle, inner := left+width/2, width-3
	switch d.Kind {
	case "free":
		s.page.Rect(left, bottom+6, width, rowHeight-12, white)
		s.outline(left, bottom+6, width, rowHeight-12, pdf.Grey, 0.6, 3)
		if width > 40 {
			s.text(middle, bottom+rowHeight/2-3, x.Kind, 7.5, pdf.Regular, pdf.Grey, pdf.Center, inner)
		}
		return
	case "blank":
		s.page.Rect(left, bottom+3, width, rowHeight-6, white)
		s.outline(left, bottom+3, width, rowHeight-6, rail, 0.6, 0)
		return
	}
	s.page.Rect(left, bottom, width, rowHeight, s.tint(x))
	s.outline(left, bottom, width, rowHeight, pdf.Black, 0.7, 0)
	s.text(middle, bottom+rowHeight-14, Mark(d), 12, pdf.Bold, pdf.Black, pdf.Center, inner)
	if rating := Rating(d); rating != "" {
		if first, _, more := strings.Cut(rating, " "); more && s.doc.TextWidth(rating, pdf.Regular, 6) > inner {
			rating = first
		}
		s.text(middle, bottom+rowHeight-24, rating, 8, pdf.Regular, pdf.Black, pdf.Center, inner)
	}
	// words are never cut here: a smaller size, else the table alone says what it is
	if size := s.fit(x.What, inner); size > 0 {
		y := bottom + 22.0
		for _, line := range s.lines(x.What, pdf.Regular, size, inner, 2) {
			s.text(middle, y, line, size, pdf.Regular, pdf.Black, pdf.Center, inner)
			y -= 8
		}
	}
	if len(x.Phases) > 0 {
		phases := strings.Join(x.Phases, " ")
		if len(x.Phases) == 3 {
			phases = "3~"
		}
		s.text(middle, bottom+4, phases, 7, pdf.Bold, pdf.Black, pdf.Center, inner)
	}
}

// fit is the largest size from 7 down to 5 at which the text takes at most two lines and no word is cut, or 0.
func (s *sheet) fit(text string, width float64) float64 {
	for size := 7.0; size >= 5; size -= 0.5 {
		cut := slices.ContainsFunc(strings.Fields(text), func(word string) bool { return s.doc.TextWidth(word, pdf.Regular, size) > width })
		if !cut && len(s.wrap.Wrap(text, pdf.Regular, width*pdf.Size/size)) <= 2 {
			return size
		}
	}
	return 0
}

// legend names the colours.
func (s *sheet) legend(box *Box, v *View) error {
	var names []string
	var colors []pdf.Color
	unsure := false
	for _, x := range box.Items {
		unsure = unsure || x.Device.State != "known" && x.Device.Kind != "blank" && x.Device.Kind != "free"
		c, ok := s.colors[x.ResidualID]
		if !ok {
			continue
		}
		name := i18n.T(s.lang, "behind %s", x.Residual)
		if r := v.items[x.ResidualID]; r != nil && r.Device.Residual > 0 {
			name += " (" + strconv.FormatFloat(r.Device.Residual, 'f', -1, 64) + " mA)"
		}
		if !slices.Contains(names, name) {
			names, colors = append(names, name), append(colors, c)
		}
	}
	if len(names) > 0 {
		names, colors = append(names, i18n.T(s.lang, "no residual current device recorded")), append(colors, plain)
	}
	if err := s.room(44); err != nil {
		return err
	}
	x := margin
	if len(names) == 0 {
		s.y += 13
	}
	for i, name := range names {
		w := 28 + s.doc.TextWidth(name, pdf.Regular, 8.5)
		if x+w > s.doc.Width-margin && x > margin {
			x, s.y = margin, s.y-13
		}
		s.page.Rect(x, s.y-8, 10, 9, colors[i])
		s.outline(x, s.y-8, 10, 9, pdf.Grey, 0.4, 0)
		s.text(x+14, s.y-7, name, 8.5, pdf.Regular, pdf.Black, pdf.Left, 0)
		x += w
	}
	s.y -= 13
	if unsure {
		s.text(margin, s.y-7, i18n.T(s.lang, "? = assumed or not known; check before you rely on it"), 8.5, pdf.Regular, pdf.Black, pdf.Left, 0)
		s.y -= 13
	}
	s.y -= 8
	return nil
}

// table lists number, rooms, what, protection, residual current device and phase.
func (s *sheet) table(box *Box) error {
	full := s.doc.Width - 2*margin
	heads := [6]string{i18n.T(s.lang, "No."), i18n.T(s.lang, "Rooms"), i18n.T(s.lang, "What"), i18n.T(s.lang, "Protection"),
		i18n.T(s.lang, "RCD"), i18n.T(s.lang, "Phase")}
	widths := [6]float64{52, 0, 0, 74, 36, 52}
	rest := full - 52 - 74 - 36 - 52
	widths[1], widths[2] = rest*0.5, rest*0.5
	header := func() {
		s.page.Rect(margin, s.y-16, full, 16, pdf.Black)
		x := margin
		for i, h := range heads {
			s.text(x+4, s.y-11.5, h, 9, pdf.Bold, white, pdf.Left, widths[i]-6)
			x += widths[i]
		}
		s.y -= 16
	}
	if err := s.room(70); err != nil {
		return err
	}
	header()
	s.repeat = header
	defer func() { s.repeat = nil }()
	line := func(tint *pdf.Color, cells [6]string) error {
		var wrapped [6][]string
		n := 1
		font := func(i int) pdf.Font {
			if i == 0 {
				return pdf.Bold
			}
			return pdf.Regular
		}
		for i, cell := range cells {
			wrapped[i] = s.lines(cell, font(i), textSize, widths[i]-8, 8)
			n = max(n, len(wrapped[i]))
		}
		height := float64(n)*lineHeight + 5
		if err := s.room(height); err != nil {
			return err
		}
		if tint != nil {
			s.page.Rect(margin, s.y-height, widths[0], height, *tint)
		}
		x := margin
		for i, lines := range wrapped {
			for k, text := range lines {
				s.text(x+4, s.y-textSize-1-float64(k)*lineHeight, text, textSize, font(i), pdf.Black, pdf.Left, widths[i]-6)
			}
			x += widths[i]
		}
		s.y -= height
		s.page.Line(pdf.Point{X: margin, Y: s.y}, pdf.Point{X: margin + full, Y: s.y}, rail, 0.5, 0)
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
		if d.Note != "" {
			what += " – " + d.Note
		}
		residual := x.Residual
		if x.ResidualID == d.ID {
			residual = ""
		}
		phases := strings.Join(x.Phases, " ")
		if phases == "" && d.Kind != "terminals" && d.Kind != "patch_panel" {
			phases = "?"
		}
		tint := s.tint(x)
		if err := line(&tint, [6]string{Mark(d), strings.Join(x.Rooms, ", "), what, Rating(d), residual, phases}); err != nil {
			return err
		}
		for _, c := range x.Channels {
			if err := line(nil, [6]string{Label(d) + "." + c.Name, strings.Join(c.Rooms, ", "), c.What, "", "", ""}); err != nil {
				return err
			}
		}
	}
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
	s := &sheet{doc: doc, wrap: &pdf.Flow{Doc: doc}, lang: v.lang, colors: map[string]pdf.Color{}}
	for _, box := range v.Boxes {
		for _, x := range box.Items {
			if _, ok := s.colors[x.ResidualID]; !ok && x.ResidualID != "" {
				s.colors[x.ResidualID] = tints[len(s.colors)%len(tints)]
			}
		}
	}
	for _, box := range v.Boxes {
		if len(p.Boards) > 0 && !slices.Contains(p.Boards, box.Node) {
			continue
		}
		title := box.Name
		if p.Title != "" {
			title = p.Title
		}
		date := box.Date
		if date == "" {
			date = "–"
		}
		version := i18n.T(v.lang, "as of %s, version %s", date, Version(v.b.Board(box.Node)))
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
		if err := s.legend(box, v); err != nil {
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
