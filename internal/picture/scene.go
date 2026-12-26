package picture

import (
	"context"
	"errors"
	"image"
	"image/color"
	"math"

	"github.com/layer87-labs/nosquare/internal/plane"
)

// Part is some faces that look the same.
type Part struct {
	Faces [][]plane.P3 // seen from outside their corners run counter-clockwise
	Color color.RGBA
	Edge  color.RGBA // of the lines along the edges; zero: a dark shade of the faces
	// Clear is how much of what lies behind is seen, from 0 to 1. Of several clear parts behind each other the first counts.
	Clear  float64
	Dashed bool // the lines have gaps
	Smooth bool // no lines inside it, only around it
	// Shines through what hides it, faintly: a pipe in a wall.
	Shines bool
}

// Add puts a solid between two rings into the part.
func (p *Part) Add(bottom, top []plane.P3) {
	for _, f := range Prism(bottom, top, color.RGBA{}) {
		p.Faces = append(p.Faces, f.Corners)
	}
}

const (
	stripRows = 48 // of the picture, computed at once: the memory for a pixel is needed only for so many rows
	dashCells = 7  // pixels of the fine grid
	faintly   = 0.42
	// maxEffort is how many pixels may be worked on, also those that something nearer hides, and what comes with every face.
	// It is counted and not timed, so the same scene is always drawn or always refused.
	maxEffort = 100_000_000
)

// ErrTooMuch says that a scene would take too long: many large faces lie behind each other.
var ErrTooMuch = errors.New("too much lies behind each other in this picture")

type layer struct {
	depth   []float64 // 1/distance; 0: nothing
	color   []color.RGBA
	surface []int32
}

func newLayer(n int) layer { return layer{make([]float64, n), make([]color.RGBA, n), make([]int32, n)} }

func (l layer) empty() {
	clear(l.depth)
	clear(l.surface)
}

// eye is a camera with the numbers that follow from it.
type eye struct {
	from, ahead, right, up, light vector
	scale                         float64
	w, h                          int
}

func (c Camera) eye(w, h int) eye {
	e := eye{from: vector(c.From), w: w, h: h, scale: float64(w) / 2 / math.Tan(c.Angle*math.Pi/360)}
	e.ahead = vector(c.At).minus(e.from).unit()
	e.right = e.ahead.cross(vector{0, 0, 1}).unit()
	e.up = e.right.cross(e.ahead)
	if c.Light != (plane.P3{}) {
		e.light = vector(c.Light).unit()
		return e
	}
	for i := range e.light { // from above and a little from the left
		e.light[i] = 0.75*e.up[i] - 0.55*e.ahead[i] - 0.35*e.right[i]
	}
	e.light = e.light.unit()
	return e
}

// Scene draws parts before a background, with lines along their edges. It needs memory for some rows of pixels at a time,
// whatever the size of the picture.
func Scene(ctx context.Context, parts []Part, camera Camera, width, height int, background color.RGBA) (*image.RGBA, error) {
	return scene(ctx, parts, camera, width, height, stripRows, background)
}

func scene(ctx context.Context, parts []Part, camera Camera, width, height, strip int, background color.RGBA) (*image.RGBA, error) {
	const over = 2 // drawn larger, then averaged
	w, h := width*over, height*over
	e := camera.eye(w, h)
	rows := strip*over + 1 // one more to find the lines at the lower end
	solid, veil, hidden := newLayer(w*rows), newLayer(w*rows), newLayer(w*rows)
	type key struct {
		part int // of smooth ones, or their looks
		at   [4]int32
	}
	numbers := map[key]int32{}
	knownLooks := map[looks]int{}
	lookOf := make([]int, len(parts))
	for i := range parts {
		p := &parts[i]
		k := looks{p.Color, p.Edge, p.Clear, p.Dashed}
		if _, known := knownLooks[k]; !known {
			knownLooks[k] = len(knownLooks)
		}
		lookOf[i] = knownLooks[k]
	}
	partOf := []int32{0} // by the number of a surface
	result := image.NewRGBA(image.Rect(0, 0, width, height))
	var points []vector
	var screen []plane.P2
	effort := 0
	for top := 0; top < h; top += strip * over {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		solid.empty()
		veil.empty()
		hidden.empty()
		for i := range parts {
			p := &parts[i]
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			for _, corners := range p.Faces {
				if effort += len(corners); effort > maxEffort {
					return nil, ErrTooMuch
				}
				if len(corners) < 3 {
					continue
				}
				points = points[:0]
				low, high := math.Inf(1), math.Inf(-1)
				behind := false
				for _, c := range corners {
					d := vector(c).minus(e.from)
					v := vector{d.dot(e.right), d.dot(e.up), d.dot(e.ahead)}
					if v[2] < near {
						behind = true
					} else {
						y := float64(h)/2 - v[1]/v[2]*e.scale
						low, high = min(low, y), max(high, y)
					}
					points = append(points, v)
				}
				if !behind && (high < float64(top) || low > float64(top+rows)) {
					continue
				}
				if behind {
					points = append(points[:0], cut(points)...)
				}
				if len(points) < 3 {
					continue
				}
				normal := newell(corners)
				if normal.dot(e.from.minus(vector(corners[0]))) <= 0 {
					normal = vector{-normal[0], -normal[1], -normal[2]}
				}
				k := key{part: -1 - lookOf[i], at: [4]int32{int32(math.Round(normal[0] * 50)), int32(math.Round(normal[1] * 50)), int32(math.Round(normal[2] * 50)),
					int32(math.Round(normal.dot(vector(corners[0])) / 4))}}
				if p.Smooth {
					k = key{part: i}
				}
				number := numbers[k]
				if number == 0 {
					number = int32(len(partOf))
					numbers[k], partOf = number, append(partOf, int32(i))
				}
				screen = screen[:0]
				for _, q := range points {
					screen = append(screen, plane.P2{float64(w)/2 + q[0]/q[2]*e.scale, float64(h)/2 - q[1]/q[2]*e.scale - float64(top)})
				}
				n := vector{normal.dot(e.right), normal.dot(e.up), normal.dot(e.ahead)}
				offset := n.dot(points[0])
				if math.Abs(offset) < 1e-9 {
					continue
				}
				bright := 0.62 + 0.42*max(normal.dot(e.light), 0)
				paint := color.RGBA{tone(p.Color.R, bright), tone(p.Color.G, bright), tone(p.Color.B, bright), 255}
				put := func(l layer) {
					effort += fill(screen, w, rows, func(x, y int) {
						ray := vector{(float64(x) + 0.5 - float64(w)/2) / e.scale, (float64(h)/2 - float64(y+top) - 0.5) / e.scale, 1}
						if closer := n.dot(ray) / offset; closer > l.depth[y*w+x]*(1+1e-9) { // 1/distance is linear on the screen
							l.depth[y*w+x], l.color[y*w+x], l.surface[y*w+x] = closer, paint, number
						}
					})
				}
				if p.Clear > 0 {
					put(veil)
				} else {
					put(solid)
				}
				if p.Shines {
					put(hidden)
				}
			}
		}
		for y := top / over; y < min(height, top/over+strip); y++ {
			for x := range width {
				var sum [3]float64
				for k := range over * over {
					fx, fy := x*over+k%over, y*over+k/over
					i := (fy-top)*w + fx
					c := background
					if solid.depth[i] > 0 {
						c = solid.color[i]
					}
					c = edged(solid, i, w, fx, fy, c, parts, partOf)
					if l := hidden; l.depth[i] > 0 && l.depth[i] < solid.depth[i]*(1-1e-6) {
						c = mix(c, l.color[i], faintly)
					}
					if l := veil; l.depth[i] > solid.depth[i] {
						p := &parts[partOf[l.surface[i]]]
						c = mix(c, l.color[i], 1-p.Clear)
						c = edged(l, i, w, fx, fy, c, parts, partOf)
					}
					sum[0], sum[1], sum[2] = sum[0]+float64(c.R), sum[1]+float64(c.G), sum[2]+float64(c.B)
				}
				const n = over * over
				result.SetRGBA(x, y, color.RGBA{uint8(sum[0]/n + 0.5), uint8(sum[1]/n + 0.5), uint8(sum[2]/n + 0.5), 255})
			}
		}
	}
	return result, nil
}

// looks are how a part looks: only parts that look the same have no line between them where they lie in one plane.
type looks struct {
	color, edge color.RGBA
	clear       float64
	dashed      bool
}

// edged is the colour of a pixel with the line that runs there, if one does.
func edged(l layer, i, w, x, y int, c color.RGBA, parts []Part, partOf []int32) color.RGBA {
	if !line(l.depth, l.surface, i, w) {
		return c
	}
	n := l.surface[i]
	if n == 0 || l.depth[i+1] > l.depth[i] && l.surface[i+1] != 0 { // the line belongs to what is nearer
		n = max(l.surface[i+1], n)
	}
	if n == 0 {
		n = l.surface[i+w]
	}
	p := &parts[partOf[n]]
	if p.Dashed && (x/dashCells+y/dashCells)%2 == 0 {
		return c
	}
	edge := p.Edge
	if edge.A == 0 {
		edge = color.RGBA{uint8(int(p.Color.R) * 2 / 7), uint8(int(p.Color.G) * 2 / 7), uint8(int(p.Color.B) * 2 / 7), 255}
	}
	return edge
}

func mix(a, b color.RGBA, part float64) color.RGBA {
	of := func(a, b uint8) uint8 { return uint8(float64(a)*(1-part) + float64(b)*part + 0.5) }
	return color.RGBA{of(a.R, b.R), of(a.G, b.G), of(a.B, b.B), 255}
}
