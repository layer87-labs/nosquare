package quantity

import (
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/pdf"
)

// Letter is what only the person adds to an enquiry; nothing of it is taken from the building.
type Letter struct {
	Title   string // default: Bill of quantities
	Project string // e.g. the name of the building; empty leaves it out
	Address string // lines of the sender or the site
	Date    string
}

// x and width of the columns: number, item, quantity, rooms
var columns = [4][2]float64{{pdf.Margin, 22}, {pdf.Margin + 26, 300}, {pdf.Margin + 332, 58}, {pdf.Margin + 396, pdf.PaperWidth - 2*pdf.Margin - 396}}

type page struct {
	*pdf.Flow
	lang string
}

func (p *page) names() {
	p.Y -= 14
	p.Page.Rect(pdf.Margin, p.Y-3, pdf.PaperWidth-2*pdf.Margin, 14, pdf.Shaded)
	for i, name := range []string{"No.", "Item", "Count", "Rooms"} {
		x, align := columns[i][0], pdf.Left
		if i == 2 {
			x, align = x+columns[i][1], pdf.Right
		}
		p.Text(x+2, p.Y, i18n.T(p.lang, name), pdf.Size, pdf.Bold, pdf.Black, align, columns[i][1])
	}
	p.Y -= 5
}

type row struct {
	text string
	font pdf.Font
	grey bool
}

// entry draws one line of the list; its columns may have several lines of text.
func (p *page) entry(l Line) error {
	var item []row
	add := func(text string, f pdf.Font, pale bool) {
		for _, part := range p.Wrap(text, f, columns[1][1]) {
			item = append(item, row{part, f, pale})
		}
	}
	add(l.Name, pdf.Bold, false)
	add(l.SizeText(p.lang), pdf.Regular, false)
	add(strings.Join(l.Details, "; "), pdf.Regular, false)
	add(l.From(p.lang), pdf.Regular, true)
	where := p.Wrap(l.Where(p.lang), pdf.Regular, columns[3][1])
	// a line with very many rooms goes on over the next page
	first := true
	for len(item) > 0 || len(where) > 0 {
		n := max(len(item), len(where))
		fits := int((p.Room() - 8) / pdf.Lead)
		if fits < min(n, 4) {
			if err := p.Break(); err != nil {
				return err
			}
			continue
		}
		take := min(n, fits)
		y := p.Y - pdf.Lead
		if first {
			p.Text(columns[0][0]+2, y, strconv.Itoa(l.Number), pdf.Size, pdf.Regular, pdf.Black, pdf.Left, columns[0][1])
			p.Text(columns[2][0]+columns[2][1], y, l.Amount(p.lang), pdf.Size, pdf.Bold, pdf.Black, pdf.Right, columns[2][1])
			first = false
		}
		for i := range take {
			at := y - float64(i)*pdf.Lead
			if i < len(item) {
				color := pdf.Black
				if item[i].grey {
					color = pdf.Grey
				}
				p.Text(columns[1][0], at, item[i].text, pdf.Size, item[i].font, color, pdf.Left, columns[1][1])
			}
			if i < len(where) {
				p.Text(columns[3][0], at, where[i], pdf.Size, pdf.Regular, pdf.Black, pdf.Left, columns[3][1])
			}
		}
		p.Y -= float64(take)*pdf.Lead + 5
		p.Page.Line(pdf.Point{X: pdf.Margin, Y: p.Y}, pdf.Point{X: pdf.PaperWidth - pdf.Margin, Y: p.Y}, pdf.Shaded, 0.8, 0)
		item, where = item[min(take, len(item)):], where[min(take, len(where)):]
	}
	return nil
}

// WritePDF writes the list to print or to send with an enquiry.
func (l *List) WritePDF(w io.Writer, letter Letter) error {
	doc, err := l.document(letter)
	if err != nil {
		return err
	}
	return doc.Write(w)
}

func (l *List) document(letter Letter) (*pdf.Document, error) {
	flow, err := pdf.NewFlow()
	if err != nil {
		return nil, err
	}
	p := &page{Flow: flow, lang: l.Lang}
	title := letter.Title
	if title == "" {
		title = i18n.T(l.Lang, "Bill of quantities")
	}
	p.Doc.Title = strings.TrimSpace(title + " " + letter.Project)
	var foot []string
	for _, part := range []string{letter.Project, letter.Date} {
		if part != "" {
			foot = append(foot, part)
		}
	}
	p.Foot = func(n int) string {
		return strings.Join(append(slices.Clone(foot), i18n.T(l.Lang, "page %d", n)), " · ")
	}
	p.Y -= 18
	p.Text(pdf.Margin, p.Y, title, 16, pdf.Bold, pdf.Black, pdf.Left, pdf.PaperWidth-2*pdf.Margin)
	p.Y -= 4
	for _, text := range slices.Concat([]string{strings.Join(foot, " · ")}, strings.Split(letter.Address, "\n")) {
		if err := p.Paragraph(text, pdf.Regular, pdf.Grey); err != nil {
			return nil, err
		}
	}
	var group Group
	for _, line := range l.Lines {
		if line.Group != group {
			group = line.Group
			p.Repeat = nil
			if err := p.Heading(GroupName(group, l.Lang), 11, 58); err != nil {
				return nil, err
			}
			p.names()
			p.Repeat = p.names
		}
		if err := p.entry(line); err != nil {
			return nil, err
		}
	}
	p.Repeat = nil
	for _, block := range []struct {
		heading string
		texts   []string
	}{{"Not recorded", gapTexts(l.Gaps)}, {"Notes", l.Notes}} {
		if len(block.texts) == 0 {
			continue
		}
		if err := p.Heading(i18n.T(l.Lang, block.heading), 11, 18); err != nil {
			return nil, err
		}
		p.Y -= 3
		for _, text := range block.texts {
			if err := p.Paragraph(text, pdf.Regular, pdf.Black); err != nil {
				return nil, err
			}
		}
	}
	p.Finish()
	return p.Doc, nil
}

func gapTexts(gaps []Gap) []string {
	result := make([]string, len(gaps))
	for i, g := range gaps {
		result[i] = g.Text
	}
	return result
}
