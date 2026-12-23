package todo

import (
	"bytes"
	"encoding/csv"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/pdf"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/property"
)

// WriteCSV writes the items as a table; German with semicolons and a byte order mark, as spreadsheets there expect.
func WriteCSV(w io.Writer, items []Item, lang string) error {
	var out bytes.Buffer
	c := csv.NewWriter(&out)
	if lang == "de" {
		out.WriteString("\uFEFF")
		c.Comma = ';'
	}
	head := []string{"No.", "Kind", "Place", "Text", "Who", "Due", "State", "Answer", "Date"}
	for i, h := range head {
		head[i] = i18n.T(lang, h)
	}
	rows := [][]string{head}
	for _, x := range items {
		rows = append(rows, []string{strconv.Itoa(x.Number), KindName(x.Kind, lang), x.Where, x.Text, x.Who, x.Due,
			StateName(x.Now, lang), strings.TrimSpace(x.Answer + " " + x.Note), x.Date})
	}
	for _, row := range rows {
		for i := range row {
			row[i] = property.Harmless(row[i])
		}
		if err := c.Write(row); err != nil {
			return err
		}
	}
	c.Flush()
	if err := c.Error(); err != nil {
		return err
	}
	_, err := w.Write(out.Bytes())
	return err
}

// Letter is what only the person adds to the printed list.
type Letter struct {
	Title   string // default: To-do list, with For the list of that person
	For     string // the person the items were filtered by
	Project string
	Date    string
}

const (
	planWidth, planHeight = 250.0, 190.0
	answerLines           = 3
	// maxPrinted keeps a printed list to what somebody can work through; it is checked before anything is drawn.
	maxPrinted = 2000
)

// WritePDF prints the list: a small plan per storey with the numbers, then every entry with room for the answer.
func WritePDF(out io.Writer, g *geometry.Result, b *building.Building, items []Item, letter Letter, lang string) error {
	doc, err := document(g, b, items, letter, lang)
	if err != nil {
		return err
	}
	return doc.Write(out)
}

func document(g *geometry.Result, b *building.Building, items []Item, letter Letter, lang string) (*pdf.Document, error) {
	if len(items) > maxPrinted {
		return nil, fault.New(fault.Limit, "pdf", "more than %d entries do not fit on paper; filter by state, room, kind or person", maxPrinted)
	}
	f, err := pdf.NewFlow()
	if err != nil {
		return nil, err
	}
	title := letter.Title
	switch {
	case title != "":
	case letter.For != "":
		title = i18n.T(lang, "To-do list for %s", letter.For)
	default:
		title = i18n.T(lang, "To-do list")
	}
	f.Doc.Title = strings.TrimSpace(title + " " + letter.Project)
	var foot []string
	for _, part := range []string{letter.Project, letter.Date} {
		if part != "" {
			foot = append(foot, part)
		}
	}
	f.Foot = func(n int) string {
		return strings.Join(append(slices.Clone(foot), i18n.T(lang, "page %d", n)), " · ")
	}
	f.Y -= 18
	f.Text(pdf.Margin, f.Y, title, 16, pdf.Bold, pdf.Black, pdf.Left, pdf.PaperWidth-2*pdf.Margin)
	f.Y -= 4
	if err := f.Paragraph(strings.Join(foot, " · "), pdf.Regular, pdf.Grey); err != nil {
		return nil, err
	}
	if len(items) == 0 {
		if err := f.Paragraph(i18n.T(lang, "nothing on the list"), pdf.Regular, pdf.Black); err != nil {
			return nil, err
		}
	}
	if err := plans(f, g, b, items, lang); err != nil {
		return nil, err
	}
	for _, x := range items {
		if err := entry(f, x, lang); err != nil {
			return nil, err
		}
	}
	f.Finish()
	return f.Doc, nil
}

// plans draws the storeys that have an entry with a place, two beside each other.
func plans(f *pdf.Flow, g *geometry.Result, b *building.Building, items []Item, lang string) error {
	p := places(g)
	column := 0
	for _, s := range g.Geometry.Storeys {
		var rooms []*geometry.Room
		var all []plane.P2
		for _, r := range g.Geometry.Rooms {
			if r.Storey == s.ID && len(r.Polygon) > 2 {
				rooms = append(rooms, r)
				all = append(all, r.Polygon...)
			}
		}
		var marks []Item
		for _, x := range items {
			if _, placed := p.at[x.Place]; placed && x.Storey == s.ID {
				marks = append(marks, x)
			}
		}
		if len(marks) == 0 || len(all) == 0 {
			continue
		}
		if column == 0 {
			if err := f.Need(planHeight + 30); err != nil {
				return err
			}
			f.Y -= planHeight + 30
		}
		x0 := pdf.Margin + float64(column)*(planWidth+30)
		f.Text(x0, f.Y+planHeight+10, nameOf(s.Named, lang, s.ID), 11, pdf.Bold, pdf.Black, pdf.Left, planWidth)
		low, high := all[0], all[0]
		for _, q := range all {
			low = plane.P2{min(low[0], q[0]), min(low[1], q[1])}
			high = plane.P2{max(high[0], q[0]), max(high[1], q[1])}
		}
		scale := min((planWidth-20)/max(high[0]-low[0], 1), (planHeight-20)/max(high[1]-low[1], 1))
		at := func(q plane.P2) pdf.Point {
			return pdf.Point{X: x0 + 10 + (q[0]-low[0])*scale, Y: f.Y + 10 + (q[1]-low[1])*scale}
		}
		for _, r := range rooms {
			ring := make([]pdf.Point, len(r.Polygon))
			for i, q := range r.Polygon {
				ring[i] = at(q)
			}
			stroke := pdf.Grey
			f.Page.Polygon(ring, pdf.Shaded, &stroke)
		}
		// entries at one place share a mark
		var spots []string
		numbers := map[string][]int{}
		for _, m := range marks {
			if numbers[m.Place] == nil {
				spots = append(spots, m.Place)
			}
			numbers[m.Place] = append(numbers[m.Place], m.Number)
		}
		var used []pdf.Point
		for _, place := range spots {
			label := strconv.Itoa(numbers[place][0])
			switch n := len(numbers[place]); {
			case n == 2:
				label += ", " + strconv.Itoa(numbers[place][1])
			case n > 2:
				label += " +" + strconv.Itoa(n-1)
			}
			half := max(f.Doc.TextWidth(label, pdf.Bold, 7)/2+3, 6.5)
			spot := at(p.at[place])
			// places close to each other stand beside each other, a few times over
			for range 8 {
				if !slices.ContainsFunc(used, func(u pdf.Point) bool { return abs(u.X-spot.X) < 2*half && abs(u.Y-spot.Y) < 13 }) {
					break
				}
				spot.Y -= 13
			}
			used = append(used, spot)
			f.Page.Circle(spot.X-half+6.5, spot.Y, 6.5, pdf.Black)
			f.Page.Circle(spot.X+half-6.5, spot.Y, 6.5, pdf.Black)
			f.Page.Rect(spot.X-half+6.5, spot.Y-6.5, 2*half-13, 13, pdf.Black)
			f.Text(spot.X, spot.Y-2.5, label, 7, pdf.Bold, pdf.Color{R: 1, G: 1, B: 1}, pdf.Center, 0)
		}
		column = 1 - column
	}
	return nil
}

func abs(v float64) float64 { return max(v, -v) }

func entry(f *pdf.Flow, x Item, lang string) error {
	width := pdf.PaperWidth - 2*pdf.Margin - 30
	head := []string{KindName(x.Kind, lang), x.Where, StateName(x.Now, lang)}
	if x.Who != "" {
		head = append(head, i18n.T(lang, "for %s", x.Who))
	}
	if x.Due != "" {
		head = append(head, i18n.T(lang, "until %s", x.Due))
	}
	f.Y -= 8
	if err := f.Need(pdf.Lead * (4 + answerLines)); err != nil {
		return err
	}
	f.Page.Line(pdf.Point{X: pdf.Margin, Y: f.Y}, pdf.Point{X: pdf.PaperWidth - pdf.Margin, Y: f.Y}, pdf.Shaded, 0.8, 0)
	number := strconv.Itoa(x.Number)
	first := true
	line := func(text string, font pdf.Font, color pdf.Color) error {
		for _, part := range f.Wrap(text, font, width) {
			if err := f.Need(pdf.Lead); err != nil {
				return err
			}
			f.Y -= pdf.Lead
			if first {
				f.Text(pdf.Margin, f.Y, number, 11, pdf.Bold, pdf.Black, pdf.Left, 26)
				first = false
			}
			f.Text(pdf.Margin+30, f.Y, part, pdf.Size, font, color, pdf.Left, width)
		}
		return nil
	}
	if err := line(strings.Join(head, " · "), pdf.Bold, pdf.Black); err != nil {
		return err
	}
	if err := line(x.Text, pdf.Regular, pdf.Black); err != nil {
		return err
	}
	if x.Note != "" {
		if err := line(x.Note, pdf.Regular, pdf.Grey); err != nil {
			return err
		}
	}
	if err := line(i18n.T(lang, "Answer")+": "+x.Answer, pdf.Regular, pdf.Grey); err != nil {
		return err
	}
	if x.Answer != "" || x.Now != "open" {
		return nil
	}
	// lines to write the answer on
	for range answerLines {
		if err := f.Need(16); err != nil {
			return err
		}
		f.Y -= 16
		f.Page.Line(pdf.Point{X: pdf.Margin + 30, Y: f.Y}, pdf.Point{X: pdf.PaperWidth - pdf.Margin, Y: f.Y}, pdf.Grey, 0.4, 2)
	}
	return nil
}
