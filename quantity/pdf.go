package quantity

import (
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/fault"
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

const (
	pageWidth, pageHeight = 595.28, 841.89
	margin, bottom        = 28.0, 34.0
	size, lead            = 8.5, 11.0
	maxPages              = 200
)

var (
	black, white = pdf.Color{}, pdf.Color{R: 1, G: 1, B: 1}
	grey         = pdf.Color{R: 0.42, G: 0.45, B: 0.5}
	headerBG     = pdf.Color{R: 0.9, G: 0.91, B: 0.92}
)

// x and width of the columns: number, item, quantity, rooms
var columns = [4][2]float64{{margin, 22}, {margin + 26, 300}, {margin + 332, 58}, {margin + 396, pageWidth - 2*margin - 396}}

type page struct {
	doc  *pdf.Document
	page *pdf.Page
	y    float64
	lang string
	foot string
	head bool // repeat the column names on a new page
}

func (p *page) text(x, y float64, value string, s float64, f pdf.Font, color pdf.Color, align pdf.Align, width float64) {
	p.page.Text(p.doc, x, y, value, f, s, color, align, width)
}

func (p *page) footer() {
	line := p.foot + i18n.T(p.lang, "page %d", p.doc.Pages())
	p.text(margin, 18, line, 7, pdf.Regular, grey, pdf.Left, pageWidth-2*margin)
}

// need starts a new page unless there is room for the height.
func (p *page) need(height float64) error {
	if p.y-height >= bottom {
		return nil
	}
	if p.doc.Pages() >= maxPages {
		return fault.New(fault.Limit, "pdf", "the list would have more than %d pages; select a storey, a room or a type", maxPages)
	}
	p.footer()
	p.page, p.y = p.doc.AddPage(), pageHeight-margin
	if p.head {
		p.names()
	}
	return nil
}

func (p *page) names() {
	p.y -= 14
	p.page.Rect(margin, p.y-3, pageWidth-2*margin, 14, headerBG)
	for i, name := range []string{"No.", "Item", "Count", "Rooms"} {
		x, align := columns[i][0], pdf.Left
		if i == 2 {
			x, align = x+columns[i][1], pdf.Right
		}
		p.text(x+2, p.y, i18n.T(p.lang, name), size, pdf.Bold, black, align, columns[i][1])
	}
	p.y -= 5
}

// wrap breaks text into lines of the width; a word longer than a line is cut.
func (p *page) wrap(value string, f pdf.Font, width float64) []string {
	var lines []string
	line := ""
	for _, word := range strings.Fields(value) {
		next := strings.TrimPrefix(line+" "+word, " ")
		if p.doc.TextWidth(next, f, size) <= width {
			line = next
			continue
		}
		if line != "" {
			lines = append(lines, line)
		}
		letters := []rune(word)
		for p.doc.TextWidth(string(letters), f, size) > width && len(letters) > 1 {
			n := len(letters) - 1
			for n > 1 && p.doc.TextWidth(string(letters[:n]), f, size) > width {
				n--
			}
			lines, letters = append(lines, string(letters[:n])), letters[n:]
		}
		line = string(letters)
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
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
		for _, part := range p.wrap(text, f, columns[1][1]) {
			item = append(item, row{part, f, pale})
		}
	}
	add(l.Name, pdf.Bold, false)
	add(l.SizeText(p.lang), pdf.Regular, false)
	add(strings.Join(l.Details, "; "), pdf.Regular, false)
	add(l.From(p.lang), pdf.Regular, true)
	where := p.wrap(l.Where(p.lang), pdf.Regular, columns[3][1])
	// a line with very many rooms goes on over the next page
	first := true
	for len(item) > 0 || len(where) > 0 {
		n := max(len(item), len(where))
		fits := int((p.y - bottom - 8) / lead)
		if fits < min(n, 4) {
			if err := p.need(p.y); err != nil {
				return err
			}
			continue
		}
		take := min(n, fits)
		y := p.y - lead
		if first {
			p.text(columns[0][0]+2, y, strconv.Itoa(l.Number), size, pdf.Regular, black, pdf.Left, columns[0][1])
			p.text(columns[2][0]+columns[2][1], y, l.Amount(p.lang), size, pdf.Bold, black, pdf.Right, columns[2][1])
			first = false
		}
		for i := range take {
			at := y - float64(i)*lead
			if i < len(item) {
				color := black
				if item[i].grey {
					color = grey
				}
				p.text(columns[1][0], at, item[i].text, size, item[i].font, color, pdf.Left, columns[1][1])
			}
			if i < len(where) {
				p.text(columns[3][0], at, where[i], size, pdf.Regular, black, pdf.Left, columns[3][1])
			}
		}
		p.y -= float64(take)*lead + 5
		p.page.Line(pdf.Point{X: margin, Y: p.y}, pdf.Point{X: pageWidth - margin, Y: p.y}, headerBG, 0.8, 0)
		item, where = item[min(take, len(item)):], where[min(take, len(where)):]
	}
	return nil
}

func (p *page) paragraph(value string, f pdf.Font, color pdf.Color) error {
	for _, line := range p.wrap(value, f, pageWidth-2*margin) {
		if err := p.need(lead); err != nil {
			return err
		}
		p.y -= lead
		p.text(margin, p.y, line, size, f, color, pdf.Left, pageWidth-2*margin)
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
	doc, err := pdf.New(pageWidth, pageHeight)
	if err != nil {
		return nil, err
	}
	title := letter.Title
	if title == "" {
		title = i18n.T(l.Lang, "Bill of quantities")
	}
	doc.Title = strings.TrimSpace(title + " " + letter.Project)
	var foot []string
	for _, part := range []string{letter.Project, letter.Date} {
		if part != "" {
			foot = append(foot, part)
		}
	}
	p := &page{doc: doc, page: doc.AddPage(), y: pageHeight - margin, lang: l.Lang}
	if len(foot) > 0 {
		p.foot = strings.Join(foot, " · ") + " · "
	}
	p.y -= 18
	p.text(margin, p.y, title, 16, pdf.Bold, black, pdf.Left, pageWidth-2*margin)
	p.y -= 4
	head := letter.Project
	if letter.Date != "" {
		head = strings.TrimPrefix(head+" · "+letter.Date, " · ")
	}
	for _, text := range slices.Concat([]string{head}, strings.Split(letter.Address, "\n")) {
		if err := p.paragraph(text, pdf.Regular, grey); err != nil {
			return nil, err
		}
	}
	var group Group
	for _, line := range l.Lines {
		if line.Group != group {
			group = line.Group
			p.head = false
			if err := p.need(80); err != nil {
				return nil, err
			}
			p.y -= 22
			p.text(margin, p.y, GroupName(group, l.Lang), 11, pdf.Bold, black, pdf.Left, pageWidth-2*margin)
			p.names()
			p.head = true
		}
		if err := p.entry(line); err != nil {
			return nil, err
		}
	}
	p.head = false
	for _, block := range []struct {
		heading string
		texts   []string
	}{{"Not recorded", gapTexts(l.Gaps)}, {"Notes", l.Notes}} {
		if len(block.texts) == 0 {
			continue
		}
		if err := p.need(40); err != nil {
			return nil, err
		}
		p.y -= 20
		p.text(margin, p.y, i18n.T(l.Lang, block.heading), 11, pdf.Bold, black, pdf.Left, pageWidth-2*margin)
		p.y -= 3
		for _, text := range block.texts {
			if err := p.paragraph(text, pdf.Regular, black); err != nil {
				return nil, err
			}
		}
	}
	p.footer()
	return doc, nil
}

func gapTexts(gaps []Gap) []string {
	result := make([]string, len(gaps))
	for i, g := range gaps {
		result[i] = g.Text
	}
	return result
}
