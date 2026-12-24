package board

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/pdf"
)

// Measures of the cover strips, which are printed at scale 1:1.
const (
	mm          = 72 / 25.4
	moduleWidth = 18 * mm
	controlLine = 100 * mm
	stripMargin = 10 * mm
	// DefaultStripHeight is the height of a cover strip in mm.
	DefaultStripHeight = 18
)

// WriteStrips prints strips to cut out, one per row of a box, for the cover of the row. They are only true to size
// when printed at 100 %; every page carries a line of 100 mm to check that. height is in mm, 0 for the usual one.
func (v *View) WriteStrips(w io.Writer, p Print, height float64) error {
	doc, err := v.strips(p, height)
	if err != nil {
		return err
	}
	return doc.Write(w)
}

func (v *View) strips(p Print, height float64) (*pdf.Document, error) {
	if height == 0 {
		height = DefaultStripHeight
	}
	if !(height >= 12 && height <= 45) {
		return nil, fault.New(fault.Usage, "--strip-height", "is between 12 and 45 mm")
	}
	h := height * mm
	// across, so that a row of 12 modules fits in one piece
	doc, err := pdf.New(pdf.PaperHeight, pdf.PaperWidth)
	if err != nil {
		return nil, err
	}
	s := &sheet{doc: doc, wrap: &pdf.Flow{Doc: doc}, view: v, lang: v.lang}
	most := int((doc.Width - 2*stripMargin) / moduleWidth)
	control := func() {
		from := pdf.Point{X: stripMargin, Y: s.y - 6}
		to := pdf.Point{X: stripMargin + controlLine, Y: from.Y}
		s.page.Line(from, to, pdf.Black, 0.8, 0)
		for _, x := range []float64{from.X, to.X} {
			s.page.Line(pdf.Point{X: x, Y: from.Y - 4}, pdf.Point{X: x, Y: from.Y + 4}, pdf.Black, 0.8, 0)
		}
		s.text(to.X+8, from.Y-3, i18n.T(v.lang, "This line has to be 100 mm long. If it is not, print at 100 % without fitting to the page."),
			9, pdf.Regular, pdf.Black, pdf.Left, doc.Width-to.X-8-stripMargin)
		s.y -= 26
	}
	for _, box := range v.Boxes {
		if len(p.Boards) > 0 && !slices.Contains(p.Boards, box.Node) {
			continue
		}
		title := v.title(box, p)
		s.foot = title + " · " + box.Version
		s.repeat = control
		if err := s.newPage(); err != nil {
			return nil, err
		}
		control()
		drawn := map[string]bool{}
		for _, piece := range parts(box, most) {
			if err := s.room(h + 24); err != nil {
				return nil, err
			}
			caption := title + " · " + i18n.T(v.lang, "row %s", piece.name) + " · " +
				fmt.Sprintf("%.0f–%.0f", piece.from, piece.to-1)
			s.text(stripMargin, s.y-10, caption, 8, pdf.Regular, pdf.Grey, pdf.Left, doc.Width-2*stripMargin)
			bottom := s.y - 14 - h
			s.outline(stripMargin, bottom, (piece.to-piece.from)*moduleWidth, h, pdf.Black, 0.5, 0)
			var key []string
			for _, x := range box.Items {
				if d := x.Device; d.Row == piece.row && d.Slot >= piece.from && d.Slot < piece.to {
					drawn[d.ID] = true
					left := stripMargin + (d.Slot-piece.from)*moduleWidth
					key = append(key, s.cover(x, left, bottom, min(d.Width, piece.to-d.Slot)*moduleWidth, h)...)
				}
			}
			s.y = bottom - 3
			// what a field had no room for, and every second supply, stands under its strip
			if err := s.under(key); err != nil {
				return nil, err
			}
			s.y -= 9
		}
		var missing []string
		for _, x := range box.Items {
			if d := x.Device; !drawn[d.ID] && d.Kind != "blank" && d.Kind != "free" {
				missing = append(missing, Label(d))
			}
		}
		var notes []string
		if len(missing) > 0 {
			notes = append(notes, i18n.T(v.lang, "Not on a strip, because it lies outside its row as recorded: %s", strings.Join(missing, ", ")))
		}
		notes = append(notes, i18n.T(v.lang, "? = assumed or not known · * = residual current device in another box · ! = also fed from elsewhere, switching off may not be enough"))
		if err := s.under(notes); err != nil {
			return nil, err
		}
	}
	if doc.Pages() == 0 {
		return nil, fault.New(fault.Ref, "board", "no such box")
	}
	doc.Title = i18n.T(v.lang, "Cover strips")
	return doc, nil
}

// under writes lines below the last strip.
func (s *sheet) under(texts []string) error {
	width := s.doc.Width - 2*stripMargin
	for _, text := range texts {
		for _, line := range s.lines(text, pdf.Regular, 7.5, width, 40) {
			if err := s.room(10); err != nil {
				return err
			}
			s.text(stripMargin, s.y-8, line, 7.5, pdf.Regular, pdf.Black, pdf.Left, width)
			s.y -= 10
		}
	}
	return nil
}

// cover is the field of one device on a strip. Nothing runs over into the next field and no word is cut: what does not
// fit is returned, to be written under the strip.
func (s *sheet) cover(x *Item, left, bottom, width, height float64) []string {
	d := x.Device
	s.outline(left, bottom, width, height, pdf.Black, 0.5, 0)
	if d.Kind == "blank" || d.Kind == "free" {
		return nil
	}
	middle, inner := left+width/2, width-4
	var under []string
	mark := Mark(d)
	largest := func(text string, room float64) float64 {
		for size := 12.0; size >= 6.5; size -= 0.5 {
			if s.doc.TextWidth(text, pdf.Bold, size) <= room {
				return size
			}
		}
		return 0
	}
	// the number: level, else upright, else only the module position with the number under the strip
	upright := false
	if size := largest(mark, inner); size > 0 {
		s.text(middle, bottom+height-13, mark, size, pdf.Bold, pdf.Black, pdf.Center, inner)
	} else if size := min(largest(mark, height-12), inner); size > 0 {
		upright = true
		s.page.TextUp(s.doc, middle+0.35*size, bottom+9, mark, pdf.Bold, size, pdf.Black)
	} else {
		at := "[" + strconv.FormatFloat(d.Slot, 'f', -1, 64) + "]"
		s.text(middle, bottom+height-13, at, 7, pdf.Bold, pdf.Black, pdf.Center, inner)
		under = append(under, at+" = "+mark+": "+x.What)
	}
	if !upright {
		lines := min(int((height-24)/7.5), 3)
		if size := s.fit(x.What, inner); size > 0 && lines > 0 && len(s.wrap.Wrap(x.What, pdf.Regular, inner*pdf.Size/size)) <= lines {
			for i, line := range s.lines(x.What, pdf.Regular, size, inner, lines) {
				s.text(middle, bottom+height-23-float64(i)*7.5, line, size, pdf.Regular, pdf.Black, pdf.Center, inner)
			}
		} else if len(under) == 0 {
			under = append(under, Label(d)+": "+x.What)
		}
	} else {
		under = append(under, Label(d)+": "+x.What)
	}
	var foot []string
	if len(x.AlsoFedBy) > 0 {
		foot = append(foot, "!")
		under = append(under, "! "+Label(d)+": "+i18n.T(s.lang, "also fed by %s", strings.Join(x.AlsoFedBy, ", ")))
	}
	if x.Residual != "" && x.ResidualID != d.ID {
		foot = append(foot, x.Residual+s.elsewhere(x))
	}
	if len(x.Phases) == 1 {
		foot = append(foot, x.Phases[0])
	}
	text := strings.Join(foot, " · ")
	if len(foot) > 0 && s.doc.TextWidth(text, pdf.Regular, 6) > inner {
		text = foot[0] // the warning, if there is one, goes first
	}
	if upright {
		text = ""
		if len(x.AlsoFedBy) > 0 {
			text = "!"
		}
	}
	if s.doc.TextWidth(text, pdf.Regular, 6) <= inner {
		s.text(middle, bottom+2.5, text, 6, pdf.Regular, pdf.Black, pdf.Center, inner)
	}
	return under
}

// title is the heading of a box: its name, or the given title, which keeps the name when there are several boxes.
func (v *View) title(box *Box, p Print) string {
	switch {
	case p.Title == "":
		return box.Name
	case len(v.Boxes) > 1 && len(p.Boards) != 1:
		return p.Title + " · " + box.Name
	}
	return p.Title
}

// Table is the circuit list of the boxes as rows of texts, the first one the headings.
func (v *View) Table(p Print) [][]string {
	t := func(text string) string { return i18n.T(v.lang, text) }
	rows := [][]string{{t("Box"), t("No."), t("Row"), t("Module"), t("Device"), t("What"), t("Rooms"), t("Protection"),
		t("RCD"), t("Phase"), t("State"), t("Also fed by")}}
	for _, box := range v.Boxes {
		if len(p.Boards) > 0 && !slices.Contains(p.Boards, box.Node) {
			continue
		}
		for _, x := range box.Items {
			d := x.Device
			if d.Kind == "blank" || d.Kind == "free" {
				continue
			}
			residual := x.Residual
			if r := v.items[x.ResidualID]; r != nil && r.Board != x.Board {
				residual += " (" + v.Box(r.Board).Name + ")"
			}
			if x.ResidualID == d.ID {
				residual = ""
			}
			place := []string{strconv.Itoa(d.Row), strconv.FormatFloat(d.Slot, 'f', -1, 64)}
			rows = append(rows, []string{box.Name, Label(d), place[0], place[1], x.Kind, x.What, strings.Join(x.Rooms, ", "),
				Rating(d), residual, strings.Join(x.Phases, " "), t(d.State), strings.Join(x.AlsoFedBy, ", ")})
			for _, c := range x.Channels {
				rows = append(rows, []string{box.Name, Label(d) + "." + c.Name, place[0], place[1], x.Kind, c.What,
					strings.Join(c.Rooms, ", "), "", "", "", t(d.State), ""})
			}
		}
		// the list is read away from the box, so it says what it is and of which record
		rows = append(rows, []string{box.Name, t("Note"), "", "", "", Notice(v.lang) + " " +
			i18n.T(v.lang, "as of %s, version %s", cmp.Or(box.Date, "–"), box.Version), "", "", "", "", "", ""})
	}
	return rows
}
