package pdf

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"unicode/utf16"

	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"

	"github.com/layer87-labs/nosquare/internal/visible"
)

// Face is a TrueType font for plots. Unlike the two faces of a Document it writes every character it has a glyph
// for. A Face is read-only after LoadFace.
type Face struct {
	name   string
	data   []byte
	widths []float64 // per glyph, in em
	glyphs map[rune]sfnt.GlyphIndex
}

// LoadFace reads a font. The characters it will write are those of the Latin, punctuation and technical blocks.
func LoadFace(name string, data []byte) (*Face, error) {
	parsed, err := sfnt.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("font %s: %w", name, err)
	}
	f := &Face{name: name, data: data, glyphs: map[rune]sfnt.GlyphIndex{}}
	var buffer sfnt.Buffer
	em := fixed.I(int(parsed.UnitsPerEm()))
	for i := range parsed.NumGlyphs() {
		advance, err := parsed.GlyphAdvance(&buffer, sfnt.GlyphIndex(i), em, font.HintingNone)
		if err != nil {
			return nil, fmt.Errorf("font %s: %w", name, err)
		}
		f.widths = append(f.widths, float64(advance)/float64(em))
	}
	for r := rune(32); r < 0x2600; r++ {
		index, err := parsed.GlyphIndex(&buffer, r)
		if err != nil {
			return nil, fmt.Errorf("font %s: %w", name, err)
		}
		if index != 0 {
			f.glyphs[r] = index
		}
	}
	return f, nil
}

// Width of a text for a font size of 1. Characters that nobody sees are not written and take no room.
func (f *Face) Width(text string) float64 {
	total := 0.0
	for _, r := range text {
		if visible.Hidden(r) {
			continue
		}
		total += f.widths[f.glyphs[r]]
	}
	return total
}

// Data is the font file.
func (f *Face) Data() []byte { return f.data }

// Pen is how lines are drawn; lengths in points.
type Pen struct {
	Width float64
	Dash  []float64
	Color Color
}

// Sheet is one page of a plot. Its size may differ from that of the others.
type Sheet struct {
	Width, Height float64
	ops           bytes.Buffer
	pen           *Pen
}

// Path is a line, closed or open.
type Path struct {
	Points []Point
	Closed bool
}

func (s *Sheet) use(p Pen) {
	if s.pen != nil && s.pen.Width == p.Width && s.pen.Color == p.Color && slices.Equal(s.pen.Dash, p.Dash) {
		return
	}
	s.pen = &p
	dash := make([]string, len(p.Dash))
	for i, d := range p.Dash {
		dash[i] = num(d)
	}
	fmt.Fprintf(&s.ops, "%s w [%s] 0 d %s RG\n", num(p.Width), strings.Join(dash, " "), rgb(p.Color))
}

func rgb(c Color) string { return num(c.R) + " " + num(c.G) + " " + num(c.B) }

// Draw strokes paths with a pen, fills them with a colour, or both. Inside of an inner path nothing is filled.
func (s *Sheet) Draw(paths []Path, pen *Pen, fill *Color) {
	if pen == nil && fill == nil {
		return
	}
	if pen != nil {
		s.use(*pen)
	}
	if fill != nil {
		s.ops.WriteString(rgb(*fill) + " rg\n")
	}
	for _, path := range paths {
		for i, p := range path.Points {
			op := " l "
			if i == 0 {
				op = " m "
			}
			s.ops.WriteString(num(p.X) + " " + num(p.Y) + op)
		}
		if path.Closed {
			s.ops.WriteString("h ")
		}
	}
	switch {
	case pen == nil:
		s.ops.WriteString("f*\n")
	case fill == nil:
		s.ops.WriteString("S\n")
	default:
		s.ops.WriteString("B*\n")
	}
}

// Plot is a PDF of drawings: exact lines and turned texts on pages of any size.
type Plot struct {
	Title, Creator string
	faces          []*Face
	sheets         []*Sheet
}

// NewPlot returns an empty plot that writes with these faces.
func NewPlot(faces ...*Face) *Plot { return &Plot{faces: faces} }

// AddSheet appends a page; its size is in points.
func (p *Plot) AddSheet(width, height float64) *Sheet {
	s := &Sheet{Width: width, Height: height}
	s.ops.WriteString("1 J 1 j\n") // round caps and joins
	p.sheets = append(p.sheets, s)
	return s
}

// Text writes a line from the left end of its base line; angle in degrees, face is an index into those of the plot.
func (p *Plot) Text(s *Sheet, at Point, angle float64, text string, face int, size float64, color Color) {
	f := p.faces[face]
	var glyphs strings.Builder
	for _, r := range text {
		if visible.Hidden(r) {
			continue
		}
		fmt.Fprintf(&glyphs, "%04X", int(f.glyphs[r]))
	}
	sin, cos := math.Sincos(angle * math.Pi / 180)
	turn := func(v float64) string { return trimmed(fmt.Sprintf("%.6f", v)) }
	fmt.Fprintf(&s.ops, "BT /P%d %s Tf %s rg %s %s %s %s %s %s Tm <%s> Tj ET\n", face, num(size), rgb(color),
		turn(cos), turn(sin), turn(-sin), turn(cos), num(at.X), num(at.Y), glyphs.String())
}

func trimmed(number string) string {
	number = strings.TrimSuffix(strings.TrimRight(number, "0"), ".")
	if number == "-0" {
		return "0"
	}
	return number
}

// face writes a font that is addressed by glyph numbers.
func (w *writer) face(f *Face) (int, error) {
	file, err := w.stream(fmt.Sprintf("/Length1 %d", len(f.data)), f.data)
	if err != nil {
		return 0, err
	}
	descriptor := w.add("<</Type /FontDescriptor /FontName /%s /Flags 4 /FontBBox [-500 -300 1300 1100] /ItalicAngle 0 "+
		"/Ascent 1000 /Descent -200 /CapHeight 700 /StemV 80 /FontFile2 %d 0 R>>", f.name, file)
	widths := make([]string, len(f.widths))
	for i, width := range f.widths {
		widths[i] = num(width * 1000)
	}
	inner := w.add("<</Type /Font /Subtype /CIDFontType2 /BaseFont /%s /CIDSystemInfo <</Registry (Adobe) /Ordering (Identity) "+
		"/Supplement 0>> /FontDescriptor %d 0 R /CIDToGIDMap /Identity /W [0 [%s]]>>", f.name, descriptor, strings.Join(widths, " "))

	runes := make([]rune, 0, len(f.glyphs))
	for r := range f.glyphs {
		runes = append(runes, r)
	}
	slices.Sort(runes)
	var cmap strings.Builder
	cmap.WriteString("/CIDInit /ProcSet findresource begin 12 dict begin begincmap /CMapName /Adobe-Identity-UCS def " +
		"/CMapType 2 def 1 begincodespacerange <0000> <FFFF> endcodespacerange\n")
	named := map[sfnt.GlyphIndex]bool{}
	for block := range slices.Chunk(runes, 100) {
		var lines []string
		for _, r := range block {
			if g := f.glyphs[r]; !named[g] {
				named[g] = true
				code := ""
				for _, u := range utf16.Encode([]rune{r}) {
					code += fmt.Sprintf("%04X", u)
				}
				lines = append(lines, fmt.Sprintf("<%04X> <%s>", int(g), code))
			}
		}
		if len(lines) > 0 {
			fmt.Fprintf(&cmap, "%d beginbfchar\n%s\nendbfchar\n", len(lines), strings.Join(lines, "\n"))
		}
	}
	cmap.WriteString("endcmap CMapName currentdict /CMap defineresource pop end end\n")
	unicode, err := w.stream("", []byte(cmap.String()))
	if err != nil {
		return 0, err
	}
	return w.add("<</Type /Font /Subtype /Type0 /BaseFont /%s /Encoding /Identity-H /DescendantFonts [%d 0 R] /ToUnicode %d 0 R>>",
		f.name, inner, unicode), nil
}

// Write serialises the plot. The same content gives the same bytes.
func (p *Plot) Write(out io.Writer) error {
	w := &writer{}
	catalog, pages := w.reserve(), w.reserve()
	fonts := make([]string, len(p.faces))
	for i, f := range p.faces {
		n, err := w.face(f)
		if err != nil {
			return err
		}
		fonts[i] = fmt.Sprintf("/P%d %d 0 R", i, n)
	}
	kids := make([]string, len(p.sheets))
	for i, s := range p.sheets {
		content, err := w.stream("", s.ops.Bytes())
		if err != nil {
			return err
		}
		kids[i] = fmt.Sprintf("%d 0 R", w.add("<</Type /Page /Parent %d 0 R /MediaBox [0 0 %s %s] /Resources <</Font <<%s>>>> "+
			"/Contents %d 0 R>>", pages, num(s.Width), num(s.Height), strings.Join(fonts, " "), content))
	}
	w.set(pages, "<</Type /Pages /Count %d /Kids [%s]>>", len(kids), strings.Join(kids, " "))
	w.set(catalog, "<</Type /Catalog /Pages %d 0 R>>", pages)
	return w.finish(out, catalog, w.add("<</Title %s /Creator %s>>", textString(p.Title), textString(p.Creator)))
}
