package pdf

import (
	"strings"

	"github.com/layer87-labs/nosquare/fault"
)

// Paper for running text and tables: A4 portrait in points.
const (
	PaperWidth, PaperHeight = 595.28, 841.89
	Margin                  = 28.0
	bottom                  = 34.0
	// Size and Lead are the text size and line distance of the body.
	Size, Lead = 8.5, 11.0
	maxPages   = 200
)

// Colors of the body.
var (
	Black  = Color{}
	Grey   = Color{R: 0.42, G: 0.45, B: 0.5}
	Shaded = Color{R: 0.9, G: 0.91, B: 0.92}
)

// Flow writes from the top of a page down and starts the next page when one is full.
type Flow struct {
	Doc  *Document
	Page *Page
	Y    float64
	// Foot builds the line at the bottom of page n.
	Foot func(n int) string
	// Repeat draws what every new page starts with, e.g. the names of the columns; nil draws nothing.
	Repeat func()
}

// NewFlow starts an A4 document.
func NewFlow() (*Flow, error) {
	doc, err := New(PaperWidth, PaperHeight)
	if err != nil {
		return nil, err
	}
	return &Flow{Doc: doc, Page: doc.AddPage(), Y: PaperHeight - Margin}, nil
}

// Text draws one line of at most the width.
func (f *Flow) Text(x, y float64, value string, size float64, font Font, color Color, align Align, width float64) {
	f.Page.Text(f.Doc, x, y, value, font, size, color, align, width)
}

// Finish draws the foot of the last page.
func (f *Flow) Finish() {
	if f.Foot != nil {
		f.Text(Margin, 18, f.Foot(f.Doc.Pages()), 7, Regular, Grey, Left, PaperWidth-2*Margin)
	}
}

// Room is how much height is left on the page.
func (f *Flow) Room() float64 { return f.Y - bottom }

// Break starts a new page.
func (f *Flow) Break() error {
	if f.Doc.Pages() >= maxPages {
		return fault.New(fault.Limit, "pdf", "the list would have more than %d pages; select a storey, a room or a type", maxPages)
	}
	f.Finish()
	f.Page, f.Y = f.Doc.AddPage(), PaperHeight-Margin
	if f.Repeat != nil {
		f.Repeat()
	}
	return nil
}

// Need starts a new page unless there is room for the height.
func (f *Flow) Need(height float64) error {
	if f.Room() >= height {
		return nil
	}
	return f.Break()
}

// Wrap breaks text into lines of the width; a word longer than a line is cut.
func (f *Flow) Wrap(value string, font Font, width float64) []string {
	var lines []string
	line := ""
	for _, word := range strings.Fields(value) {
		next := strings.TrimPrefix(line+" "+word, " ")
		if f.Doc.TextWidth(next, font, Size) <= width {
			line = next
			continue
		}
		if line != "" {
			lines = append(lines, line)
		}
		// cut letter by letter, each measured once: a pasted word may have thousands
		letters := []rune(word)
		start, used := 0, 0.0
		measured := map[rune]float64{}
		for i, r := range letters {
			w, ok := measured[r]
			if !ok {
				w = f.Doc.TextWidth(string(r), font, Size)
				measured[r] = w
			}
			if used+w > width && i > start {
				lines = append(lines, string(letters[start:i]))
				start, used = i, 0
			}
			used += w
		}
		line = string(letters[start:])
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}

// Paragraph writes text over the whole width.
func (f *Flow) Paragraph(value string, font Font, color Color) error {
	for _, line := range f.Wrap(value, font, PaperWidth-2*Margin) {
		if err := f.Need(Lead); err != nil {
			return err
		}
		f.Y -= Lead
		f.Text(Margin, f.Y, line, Size, font, color, Left, PaperWidth-2*Margin)
	}
	return nil
}

// Heading writes a heading that does not stay alone at the end of a page; keep is what has to follow it.
func (f *Flow) Heading(value string, size, keep float64) error {
	if err := f.Need(size + 11 + keep); err != nil {
		return err
	}
	f.Y -= size + 11
	f.Text(Margin, f.Y, value, size, Bold, Black, Left, PaperWidth-2*Margin)
	return nil
}
