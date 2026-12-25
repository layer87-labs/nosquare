// Package pdf writes the few things a measuring sheet needs (text, shapes, text fields with their own appearance)
// and reads the values of a returned file. Writing and reading are independent of each other.
package pdf

import (
	"bytes"
	"compress/zlib"
	"crypto/sha256"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
	"golang.org/x/text/encoding/charmap"

	"github.com/layer87-labs/nosquare/internal/visible"
)

// Font selects one of the two embedded faces.
type Font int

const (
	Regular Font = iota
	Bold
)

// Color is an RGB colour with components from 0 to 1.
type Color struct{ R, G, B float64 }

// Align says where x of a text is.
type Align int

const (
	Left Align = iota
	Right
	Center
)

// Point is a position on a page in points, origin bottom left.
type Point struct{ X, Y float64 }

// Field is a text field.
type Field struct {
	Name, Tooltip string
	X, Y, W, H    float64
	MaxLen        int
	Multiline     bool
}

// Page collects the drawing operations and fields of one page.
type Page struct {
	ops    bytes.Buffer
	fields []Field
	boxes  []box
}

// box is where a text ended up, to find texts on top of each other.
type box struct {
	x0, y0, x1, y1, room float64
	text                 string
}

// Document is a PDF being written. The zero value is not usable; call New.
type Document struct {
	Width, Height   float64
	Title, Keywords string
	pages           []*Page
	faces           [2]*face
}

type face struct {
	name   string
	data   []byte
	widths [256]int // per WinAnsi code, in 1/1000 em
}

func loadFace(name string, data []byte) (*face, error) {
	parsed, err := sfnt.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("font %s: %w", name, err)
	}
	var buffer sfnt.Buffer
	f := &face{name: name, data: data}
	for code := 32; code < 256; code++ {
		index, err := parsed.GlyphIndex(&buffer, charmap.Windows1252.DecodeByte(byte(code)))
		if err != nil {
			return nil, fmt.Errorf("font %s: %w", name, err)
		}
		advance, err := parsed.GlyphAdvance(&buffer, index, fixed.I(1000), font.HintingNone)
		if err != nil {
			return nil, fmt.Errorf("font %s: %w", name, err)
		}
		f.widths[code] = advance.Round()
	}
	return f, nil
}

// New returns an empty document with pages of the given size in points.
func New(width, height float64) (*Document, error) {
	d := &Document{Width: width, Height: height}
	for i, source := range [][]byte{goregular.TTF, gobold.TTF} {
		f, err := loadFace([]string{"GoRegular", "GoBold"}[i], source)
		if err != nil {
			return nil, err
		}
		d.faces[i] = f
	}
	return d, nil
}

// AddPage appends a page.
func (d *Document) AddPage() *Page {
	p := &Page{}
	d.pages = append(d.pages, p)
	return p
}

// Pages is the number of pages.
func (d *Document) Pages() int { return len(d.pages) }

// encode turns text into WinAnsi; what has no code there is replaced by something readable, and what
// nobody sees is left out: a joiner in a name is no character that is missing.
func encode(text string) []byte {
	text = strings.NewReplacer("→", ">", "≈", "~", "↑", "^", "−", "-", "≥", ">=", "\t", " ").Replace(text)
	out := make([]byte, 0, len(text))
	for _, r := range text {
		if r != '\n' && visible.Hidden(r) {
			continue
		}
		b, ok := charmap.Windows1252.EncodeRune(r)
		if !ok || (b < 32 && b != '\n') {
			b = '?'
		}
		out = append(out, b)
	}
	return out
}

// TextWidth returns the width of text in points.
func (d *Document) TextWidth(text string, f Font, size float64) float64 {
	total := 0
	for _, c := range encode(text) {
		total += d.faces[f].widths[c]
	}
	return float64(total) * size / 1000
}

func num(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		v = 0
	}
	return strconv.FormatFloat(math.Round(v*1000)/1000, 'f', -1, 64)
}

func literal(data []byte) string {
	var b strings.Builder
	b.WriteByte('(')
	for _, c := range data {
		switch {
		case c == '(' || c == ')' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c < 32 || c > 126:
			fmt.Fprintf(&b, "\\%03o", c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte(')')
	return b.String()
}

// textString is a string of a dictionary: plain when ASCII, else UTF-16BE.
func textString(s string) string {
	for _, r := range s {
		if r > 126 || r < 32 {
			var b strings.Builder
			b.WriteString("<FEFF")
			for _, u := range utf16.Encode([]rune(s)) {
				fmt.Fprintf(&b, "%04X", u)
			}
			b.WriteByte('>')
			return b.String()
		}
	}
	return literal([]byte(s))
}

// Text draws one line. Width 0 means unlimited; otherwise the text shrinks down to 6 points to fit.
func (p *Page) Text(d *Document, x, y float64, text string, f Font, size float64, color Color, align Align, width float64) {
	if width > 0 {
		for size > 6 && d.TextWidth(text, f, size) > width {
			size -= 0.5
		}
	}
	switch align {
	case Right:
		x -= d.TextWidth(text, f, size)
	case Center:
		x -= d.TextWidth(text, f, size) / 2
	}
	wide := d.TextWidth(text, f, size)
	room := math.Inf(1)
	if width > 0 {
		room = width
	}
	if text != "" {
		p.boxes = append(p.boxes, box{x, y - 0.2*size, x + wide, y + 0.72*size, room, text})
	}
	fmt.Fprintf(&p.ops, "BT /F%d %s Tf %s %s %s rg %s %s Td %s Tj ET\n", f, num(size),
		num(color.R), num(color.G), num(color.B), num(x), num(y), literal(encode(text)))
}

// TextUp writes a text turned by a quarter, read from bottom to top. x is its base line, y where it begins.
func (p *Page) TextUp(d *Document, x, y float64, text string, f Font, size float64, color Color) {
	if text == "" {
		return
	}
	p.boxes = append(p.boxes, box{x - 0.72*size, y, x + 0.2*size, y + d.TextWidth(text, f, size), math.Inf(1), text})
	fmt.Fprintf(&p.ops, "BT /F%d %s Tf %s %s %s rg 0 1 -1 0 %s %s Tm %s Tj ET\n", f, num(size),
		num(color.R), num(color.G), num(color.B), num(x), num(y), literal(encode(text)))
}

// Rect fills a rectangle.
func (p *Page) Rect(x, y, w, h float64, fill Color) {
	fmt.Fprintf(&p.ops, "%s %s %s rg %s %s %s %s re f\n", num(fill.R), num(fill.G), num(fill.B), num(x), num(y), num(w), num(h))
}

// Polygon fills a closed ring, with an outline when stroke is not nil.
func (p *Page) Polygon(points []Point, fill Color, stroke *Color) {
	if len(points) < 2 {
		return
	}
	fmt.Fprintf(&p.ops, "%s %s %s rg ", num(fill.R), num(fill.G), num(fill.B))
	if stroke != nil {
		fmt.Fprintf(&p.ops, "%s %s %s RG 0.8 w ", num(stroke.R), num(stroke.G), num(stroke.B))
	}
	for i, q := range points {
		op := "l"
		if i == 0 {
			op = "m"
		}
		fmt.Fprintf(&p.ops, "%s %s %s ", num(q.X), num(q.Y), op)
	}
	if stroke != nil {
		p.ops.WriteString("h B\n")
	} else {
		p.ops.WriteString("h f\n")
	}
}

// Line draws a straight line, dashed when dash is positive.
func (p *Page) Line(a, b Point, color Color, width, dash float64) {
	pattern := "[]"
	if dash > 0 {
		pattern = fmt.Sprintf("[%s %s]", num(dash), num(dash/2))
	}
	fmt.Fprintf(&p.ops, "q %s 0 d %s w %s %s %s RG %s %s m %s %s l S Q\n", pattern, num(width),
		num(color.R), num(color.G), num(color.B), num(a.X), num(a.Y), num(b.X), num(b.Y))
}

// Circle fills a disc.
func (p *Page) Circle(x, y, r float64, fill Color) {
	k := 0.5523 * r
	fmt.Fprintf(&p.ops, "%s %s %s rg %s %s m ", num(fill.R), num(fill.G), num(fill.B), num(x+r), num(y))
	for _, c := range [][6]float64{
		{x + r, y + k, x + k, y + r, x, y + r}, {x - k, y + r, x - r, y + k, x - r, y},
		{x - r, y - k, x - k, y - r, x, y - r}, {x + k, y - r, x + r, y - k, x + r, y},
	} {
		for _, v := range c {
			p.ops.WriteString(num(v) + " ")
		}
		p.ops.WriteString("c ")
	}
	p.ops.WriteString("f\n")
}

// TextField places a form field.
func (p *Page) TextField(f Field) { p.fields = append(p.fields, f) }

// Free reports whether a text placed there would touch none of the texts already on the page.
func (p *Page) Free(d *Document, x, y float64, text string, f Font, size float64, align Align) bool {
	wide := d.TextWidth(text, f, size)
	switch align {
	case Right:
		x -= wide
	case Center:
		x -= wide / 2
	}
	next := box{x0: x, y0: y - 0.2*size, x1: x + wide, y1: y + 0.72*size}
	return !slices.ContainsFunc(p.boxes, next.touches)
}

func (a box) touches(b box) bool {
	const slack = 0.5
	return min(a.x1, b.x1)-max(a.x0, b.x0) > slack && min(a.y1, b.y1)-max(a.y0, b.y0) > slack
}

// Clashes lists texts that lie on each other or did not fit the width given for them.
func (d *Document) Clashes() []string {
	const slack = 0.5
	var found []string
	for n, page := range d.pages {
		for i, a := range page.boxes {
			if a.x1-a.x0 > a.room+slack {
				found = append(found, fmt.Sprintf("page %d: %q is too wide", n+1, a.text))
			}
			for _, b := range page.boxes[i+1:] {
				if a.touches(b) {
					found = append(found, fmt.Sprintf("page %d: %q lies on %q", n+1, a.text, b.text))
				}
			}
		}
	}
	return found
}

type writer struct {
	objects [][]byte // index 0 is object 1
}

func (w *writer) reserve() int {
	w.objects = append(w.objects, nil)
	return len(w.objects)
}

func (w *writer) add(format string, args ...any) int {
	n := w.reserve()
	w.set(n, format, args...)
	return n
}

func (w *writer) set(n int, format string, args ...any) {
	w.objects[n-1] = fmt.Appendf(nil, format, args...)
}

func (w *writer) stream(dict string, data []byte) (int, error) {
	var packed bytes.Buffer
	z := zlib.NewWriter(&packed)
	if _, err := z.Write(data); err != nil {
		return 0, err
	}
	if err := z.Close(); err != nil {
		return 0, err
	}
	n := w.reserve()
	object := fmt.Appendf(nil, "<<%s /Filter /FlateDecode /Length %d>>\nstream\n", dict, packed.Len())
	object = append(object, packed.Bytes()...)
	w.objects[n-1] = append(object, "\nendstream"...)
	return n, nil
}

func (w *writer) font(f *face) (int, error) {
	file, err := w.stream(fmt.Sprintf("/Length1 %d", len(f.data)), f.data)
	if err != nil {
		return 0, err
	}
	descriptor := w.add("<</Type /FontDescriptor /FontName /%s /Flags 32 /FontBBox [-500 -300 1300 1100] /ItalicAngle 0 "+
		"/Ascent 945 /Descent -211 /CapHeight 729 /StemV 80 /FontFile2 %d 0 R>>", f.name, file)
	widths := make([]string, 0, 224)
	for code := 32; code < 256; code++ {
		widths = append(widths, strconv.Itoa(f.widths[code]))
	}
	return w.add("<</Type /Font /Subtype /TrueType /BaseFont /%s /FirstChar 32 /LastChar 255 /Widths [%s] "+
		"/Encoding /WinAnsiEncoding /FontDescriptor %d 0 R>>", f.name, strings.Join(widths, " "), descriptor), nil
}

// Write serialises the document. The same content gives the same bytes.
func (d *Document) Write(out io.Writer) error {
	w := &writer{}
	catalog, pages, form := w.reserve(), w.reserve(), w.reserve()
	var fonts [2]int
	for i, f := range d.faces {
		n, err := w.font(f)
		if err != nil {
			return err
		}
		fonts[i] = n
	}
	resources := fmt.Sprintf("<</Font <</F0 %d 0 R /F1 %d 0 R>>>>", fonts[0], fonts[1])
	appearances := map[[2]float64]int{}
	var kids, fields []string
	for _, p := range d.pages {
		content, err := w.stream("", p.ops.Bytes())
		if err != nil {
			return err
		}
		page := w.reserve()
		var annots []string
		for _, f := range p.fields {
			size := [2]float64{f.W, f.H}
			if appearances[size] == 0 {
				box := fmt.Sprintf("1 0.992 0.949 rg 0 0 %s %s re f 0.541 0.561 0.596 RG 0.6 w 0.3 0.3 %s %s re S /Tx BMC EMC",
					num(f.W), num(f.H), num(f.W-0.6), num(f.H-0.6))
				n, err := w.stream(fmt.Sprintf("/Type /XObject /Subtype /Form /BBox [0 0 %s %s] /Resources <<>>", num(f.W), num(f.H)), []byte(box))
				if err != nil {
					return err
				}
				appearances[size] = n
			}
			flags := 0
			if f.Multiline {
				flags = 1 << 12
			}
			n := w.add("<</Type /Annot /Subtype /Widget /FT /Tx /F 4 /Ff %d /MaxLen %d /T %s /TU %s /Rect [%s %s %s %s] /P %d 0 R "+
				"/DA (/Helv %d Tf 0 g) /MK <</BC [0.541 0.561 0.596] /BG [1 0.992 0.949]>> /AP <</N %d 0 R>>>>",
				flags, f.MaxLen, textString(f.Name), textString(f.Tooltip), num(f.X), num(f.Y), num(f.X+f.W), num(f.Y+f.H), page,
				12, appearances[size])
			annots = append(annots, fmt.Sprintf("%d 0 R", n))
		}
		w.set(page, "<</Type /Page /Parent %d 0 R /MediaBox [0 0 %s %s] /Resources %s /Contents %d 0 R /Annots [%s]>>",
			pages, num(d.Width), num(d.Height), resources, content, strings.Join(annots, " "))
		kids = append(kids, fmt.Sprintf("%d 0 R", page))
		fields = append(fields, annots...)
	}
	w.set(pages, "<</Type /Pages /Count %d /Kids [%s]>>", len(kids), strings.Join(kids, " "))
	w.set(form, "<</Fields [%s] /DA (/Helv 12 Tf 0 g) /DR <</Font <</Helv %d 0 R>>>>>>", strings.Join(fields, " "), fonts[0])
	w.set(catalog, "<</Type /Catalog /Pages %d 0 R /AcroForm %d 0 R>>", pages, form)
	info := w.add("<</Title %s /Keywords %s>>", textString(d.Title), textString(d.Keywords))
	return w.finish(out, catalog, info)
}

// finish writes the objects with the table of their places.
func (w *writer) finish(out io.Writer, catalog, info int) error {
	var file bytes.Buffer
	file.WriteString("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n")
	offsets := make([]int, len(w.objects))
	for i, object := range w.objects {
		offsets[i] = file.Len()
		fmt.Fprintf(&file, "%d 0 obj\n", i+1)
		file.Write(object)
		file.WriteString("\nendobj\n")
	}
	xref := file.Len()
	fmt.Fprintf(&file, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&file, "%010d 00000 n \n", offset)
	}
	id := sha256.Sum256(file.Bytes())
	fmt.Fprintf(&file, "trailer\n<</Size %d /Root %d 0 R /Info %d 0 R /ID [<%x> <%x>]>>\nstartxref\n%d\n%%%%EOF\n",
		len(offsets)+1, catalog, info, id[:16], id[:16], xref)
	_, err := out.Write(file.Bytes())
	return err
}
