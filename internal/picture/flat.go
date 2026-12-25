package picture

import (
	"image"
	"image/color"
	"math"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/internal/visible"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gomedium"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// Point says where Draw puts a point of the building, in pixels from the top left. It is false for one behind the camera.
func (c Camera) Point(p plane.P3, width, height int) (at plane.P2, ahead bool) {
	forward := vector(c.At).minus(vector(c.From)).unit()
	right := forward.cross(vector{0, 0, 1}).unit()
	up := right.cross(forward)
	d := vector(p).minus(vector(c.From))
	depth := d.dot(forward)
	if depth < near {
		return at, false
	}
	scale := float64(width) / 2 / math.Tan(c.Angle*math.Pi/360) / depth
	return plane.P2{float64(width)/2 + d.dot(right)*scale, float64(height)/2 - d.dot(up)*scale}, true
}

const (
	rowsPerPixel = 4
	mostEdges    = 200_000 // of one call of Fill
)

// Fill paints the inside of closed lines with smooth edges. A line inside another one that runs the other way round is a
// hole. Coordinates are pixels from the top left; what lies outside the picture is cut off.
func Fill(img *image.RGBA, rings [][]plane.P2, c color.RGBA) {
	low, high, edges := math.Inf(1), math.Inf(-1), 0
	for _, ring := range rings {
		edges += len(ring)
		for _, p := range ring {
			if math.IsNaN(p[0]+p[1]) || math.IsInf(p[0]+p[1], 0) {
				return
			}
			low, high = min(low, p[1]), max(high, p[1])
		}
	}
	size := img.Bounds()
	if edges > mostEdges || high <= 0 || low >= float64(size.Dy()) {
		return
	}
	type crossing struct {
		x   float64
		way int
	}
	width := size.Dx()
	cover := make([]float64, width)
	var crossings []crossing
	for y := max(0, int(low)); y < size.Dy() && float64(y) < high; y++ {
		clear(cover)
		for k := range rowsPerPixel {
			at := float64(y) + (float64(k)+0.5)/rowsPerPixel
			crossings = crossings[:0]
			for _, ring := range rings {
				for i, p := range ring {
					q := ring[(i+1)%len(ring)]
					if (p[1] <= at) == (q[1] <= at) {
						continue
					}
					way := 1
					if p[1] > q[1] {
						way = -1
					}
					crossings = append(crossings, crossing{p[0] + (at-p[1])/(q[1]-p[1])*(q[0]-p[0]), way})
				}
			}
			slices.SortFunc(crossings, func(a, b crossing) int {
				if a.x < b.x {
					return -1
				} else if a.x > b.x {
					return 1
				}
				return a.way - b.way
			})
			inside := 0
			for i, a := range crossings {
				if inside += a.way; inside != 0 && i+1 < len(crossings) {
					from, to := max(a.x, 0), min(crossings[i+1].x, float64(width))
					for x := int(from); float64(x) < to; x++ {
						cover[x] += (min(to, float64(x+1)) - max(from, float64(x))) / rowsPerPixel
					}
				}
			}
		}
		for x, part := range cover {
			if part > 0 {
				blend(img, x, y, c, min(part, 1))
			}
		}
	}
}

func blend(img *image.RGBA, x, y int, c color.RGBA, part float64) {
	part *= float64(c.A) / 255
	under := img.RGBAAt(x, y)
	mix := func(a, b uint8) uint8 { return uint8(math.Round(float64(a)*(1-part) + float64(b)*part)) }
	img.SetRGBA(x, y, color.RGBA{mix(under.R, c.R), mix(under.G, c.G), mix(under.B, c.B), 255})
}

// Line draws a line of a width in pixels; dash is the length of its dashes, 0: none.
func Line(img *image.RGBA, points []plane.P2, width, dash float64, c color.RGBA) {
	for i := 0; i+1 < len(points); i++ {
		a, b := points[i], points[i+1]
		length := plane.Dist(a, b)
		if !(length > 0) || length > 1e5 {
			continue
		}
		u := plane.Unit(a, b)
		step := length
		if dash > 0 {
			step = dash
		}
		for from := 0.0; from < length; from += 2 * step {
			reach := width / 2 // so that corners are closed
			if dash > 0 {
				reach = 0
			}
			Fill(img, [][]plane.P2{plane.Rectangle(a, u, plane.Left(u), [2]float64{from - reach, min(from+step, length) + reach}, [2]float64{-width / 2, width / 2})}, c)
		}
	}
}

// Circle fills a circle.
func Circle(img *image.RGBA, at plane.P2, radius float64, c color.RGBA) {
	ring := make([]plane.P2, 24)
	for i := range ring {
		sin, cos := math.Sincos(float64(i) * math.Pi / 12)
		ring[i] = plane.P2{at[0] + radius*cos, at[1] + radius*sin}
	}
	Fill(img, [][]plane.P2{ring}, c)
}

type typeface struct {
	mu     sync.Mutex // the buffer is not to be shared
	font   *sfnt.Font
	buffer sfnt.Buffer
}

var letters = sync.OnceValue(func() *typeface {
	parsed, err := sfnt.Parse(gomedium.TTF)
	if err != nil {
		panic(err) // part of the program
	}
	return &typeface{font: parsed}
})

const unitsPerEm = 1000

// Readable is a text of strangers as a picture can show it: one line of at most so many characters, without those that
// nobody sees or the font does not have.
func Readable(text string, most int) string {
	f := letters()
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []rune
	for _, r := range strings.Join(strings.Fields(text), " ") {
		if visible.Hidden(r) || unicode.Is(unicode.M, r) {
			continue
		}
		if i, err := f.font.GlyphIndex(&f.buffer, r); err != nil || i == 0 {
			r = '?'
		}
		if len(out) == most {
			out[most-1] = '…'
			break
		}
		out = append(out, r)
	}
	return string(out)
}

// TextWidth is the width of a line of text for a size in pixels.
func TextWidth(text string, size float64) float64 {
	return write(nil, plane.P2{}, text, size, color.RGBA{})
}

// Text writes a line; at is the left end of its base line.
func Text(img *image.RGBA, at plane.P2, text string, size float64, c color.RGBA) {
	write(img, at, text, size, c)
}

func write(img *image.RGBA, at plane.P2, text string, size float64, c color.RGBA) float64 {
	f := letters()
	f.mu.Lock()
	defer f.mu.Unlock()
	em, scale, x := fixed.I(unitsPerEm), size/unitsPerEm/64, 0.0
	for _, r := range text {
		glyph, err := f.font.GlyphIndex(&f.buffer, r)
		if err != nil {
			continue
		}
		if img != nil {
			if segments, err := f.font.LoadGlyph(&f.buffer, glyph, em, nil); err == nil {
				Fill(img, outlines(segments, plane.P2{at[0] + x, at[1]}, scale), c)
			}
		}
		if advance, err := f.font.GlyphAdvance(&f.buffer, glyph, em, font.HintingNone); err == nil {
			x += float64(advance) * scale
		}
	}
	return x
}

// outlines turns the curves of a letter into short lines.
func outlines(segments sfnt.Segments, at plane.P2, scale float64) (rings [][]plane.P2) {
	place := func(p fixed.Point26_6) plane.P2 {
		return plane.P2{at[0] + float64(p.X)*scale, at[1] + float64(p.Y)*scale}
	}
	const steps = 6
	for _, s := range segments {
		if s.Op == sfnt.SegmentOpMoveTo {
			rings = append(rings, []plane.P2{place(s.Args[0])})
			continue
		}
		last := &rings[len(rings)-1]
		p := (*last)[len(*last)-1]
		a, b, d := place(s.Args[0]), place(s.Args[1]), place(s.Args[2])
		switch s.Op {
		case sfnt.SegmentOpLineTo:
			*last = append(*last, a)
		case sfnt.SegmentOpQuadTo:
			for i := 1; i <= steps; i++ {
				t := float64(i) / steps
				*last = append(*last, p.Add(2*t*(1-t), a.Sub(p)).Add(t*t, b.Sub(p)))
			}
		case sfnt.SegmentOpCubeTo:
			for i := 1; i <= steps; i++ {
				t := float64(i) / steps
				*last = append(*last, p.Add(3*t*(1-t)*(1-t), a.Sub(p)).Add(3*t*t*(1-t), b.Sub(p)).Add(t*t*t, d.Sub(p)))
			}
		}
	}
	return rings
}
