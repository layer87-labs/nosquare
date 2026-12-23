package board

import (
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
		title := box.Name
		if p.Title != "" {
			title = p.Title
		}
		s.foot = title + " · " + box.Version
		s.repeat = control
		if err := s.newPage(); err != nil {
			return nil, err
		}
		control()
		for _, piece := range parts(box, most) {
			if err := s.room(h + 24); err != nil {
				return nil, err
			}
			caption := title + " · " + i18n.T(v.lang, "row %s", piece.name) + " · " +
				fmt.Sprintf("%.0f–%.0f", piece.from, piece.to-1)
			s.text(stripMargin, s.y-10, caption, 8, pdf.Regular, pdf.Grey, pdf.Left, doc.Width-2*stripMargin)
			bottom := s.y - 14 - h
			s.outline(stripMargin, bottom, (piece.to-piece.from)*moduleWidth, h, pdf.Black, 0.5, 0)
			for _, x := range box.Items {
				if d := x.Device; d.Row == piece.row && d.Slot >= piece.from && d.Slot < piece.to {
					left := stripMargin + (d.Slot-piece.from)*moduleWidth
					s.cover(x, left, bottom, min(d.Width, piece.to-d.Slot)*moduleWidth, h)
				}
			}
			s.y = bottom - 12
		}
	}
	if doc.Pages() == 0 {
		return nil, fault.New(fault.Ref, "board", "no such box")
	}
	doc.Title = i18n.T(v.lang, "Cover strips")
	return doc, nil
}

// cover is the field of one device on a strip.
func (s *sheet) cover(x *Item, left, bottom, width, height float64) {
	d := x.Device
	s.outline(left, bottom, width, height, pdf.Black, 0.5, 0)
	if d.Kind == "blank" || d.Kind == "free" {
		return
	}
	middle, inner := left+width/2, width-4
	s.text(middle, bottom+height-13, Mark(d), 12, pdf.Bold, pdf.Black, pdf.Center, inner)
	what, room := x.What, int((height-24)/7.5)
	if size := s.fit(what, inner); size > 0 && room > 0 {
		lines := s.lines(what, pdf.Regular, size, inner, min(room, 2))
		for i, line := range lines {
			s.text(middle, bottom+height-23-float64(i)*7.5, line, size, pdf.Regular, pdf.Black, pdf.Center, inner)
		}
	} else if room > 0 {
		lines := s.lines(what, pdf.Regular, 6, inner, room)
		for i, line := range lines {
			s.text(middle, bottom+height-23-float64(i)*7.5, line, 6, pdf.Regular, pdf.Black, pdf.Center, inner)
		}
	}
	var foot []string
	if x.Residual != "" && x.ResidualID != d.ID {
		foot = append(foot, x.Residual+s.elsewhere(x))
	}
	if len(x.Phases) == 1 {
		foot = append(foot, x.Phases[0])
	}
	s.text(middle, bottom+3, strings.Join(foot, " · "), 6, pdf.Regular, pdf.Black, pdf.Center, inner)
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
	}
	return rows
}
