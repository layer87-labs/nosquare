// Package picture draws solids as a small picture, so that a person or an AI can compare a modelled object with a
// photo without a browser.
package picture

import (
	"image"
	"image/color"
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/internal/plane"
)

// Face is a flat polygon of one colour. Seen from outside its corners run counter-clockwise.
type Face struct {
	Corners  []plane.P3
	Color    color.RGBA
	OneSided bool // not drawn when it is seen from behind: walls that would hide the room
	Surface  int  // faces with the same number, not 0, have no line between them
}

// Camera looks from one point at another.
type Camera struct {
	From, At plane.P3
	Angle    float64  // of view across the picture, degrees
	Light    plane.P3 // direction to the light; zero: above and behind the eye
}

type vector [3]float64

func (a vector) minus(b vector) vector { return vector{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func (a vector) dot(b vector) float64  { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func (a vector) cross(b vector) vector {
	return vector{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}

func (a vector) unit() vector {
	length := math.Sqrt(a.dot(a))
	if length == 0 {
		return vector{0, 0, 1}
	}
	return vector{a[0] / length, a[1] / length, a[2] / length}
}

const near = 50.0 // mm in front of the camera where faces are cut off

// Prism returns the faces of a solid between two rings that run counter-clockwise seen from above.
func Prism(bottom, top []plane.P3, c color.RGBA) []Face {
	n := len(bottom)
	under := make([]plane.P3, n)
	for i, p := range bottom {
		under[n-1-i] = p
	}
	faces := []Face{{Corners: under, Color: c}, {Corners: top, Color: c}}
	for i := range bottom {
		j := (i + 1) % n
		faces = append(faces, Face{Corners: []plane.P3{bottom[i], bottom[j], top[j], top[i]}, Color: c})
	}
	return faces
}

// Draw returns a picture of the faces with dark lines along their edges.
func Draw(faces []Face, camera Camera, width, height int) *image.RGBA {
	const over = 2 // drawn larger, then averaged
	w, h := width*over, height*over
	depth, shade, surface := make([]float64, w*h), make([]color.RGBA, w*h), make([]int32, w*h)
	for i := range shade {
		shade[i] = color.RGBA{250, 250, 248, 255}
	}
	from := vector(camera.From)
	ahead := vector(camera.At).minus(from).unit()
	right := ahead.cross(vector{0, 0, 1}).unit()
	up := right.cross(ahead)
	scale := float64(w) / 2 / math.Tan(camera.Angle*math.Pi/360)
	var light vector // from above and a little from the left of the eye
	for i := range light {
		light[i] = 0.75*up[i] - 0.55*ahead[i] - 0.35*right[i]
	}
	if camera.Light != (plane.P3{}) {
		light = vector(camera.Light)
	}
	light = light.unit()
	seen := map[[4]int]int32{} // plane -> number, so that parts of one plane have no line between them
	for _, f := range faces {
		if len(f.Corners) < 3 {
			continue
		}
		normal := newell(f.Corners)
		outside := normal.dot(from.minus(vector(f.Corners[0]))) > 0
		if !outside {
			if f.OneSided {
				continue
			}
			normal = vector{-normal[0], -normal[1], -normal[2]}
		}
		key := [4]int{int(math.Round(normal[0] * 50)), int(math.Round(normal[1] * 50)), int(math.Round(normal[2] * 50)),
			int(math.Round(normal.dot(vector(f.Corners[0])) / 4))}
		if f.Surface != 0 {
			key = [4]int{math.MaxInt, f.Surface}
		}
		if seen[key] == 0 {
			seen[key] = int32(len(seen) + 1)
		}
		bright := 0.55 + 0.5*max(normal.dot(light), 0)
		paint := color.RGBA{tone(f.Color.R, bright), tone(f.Color.G, bright), tone(f.Color.B, bright), 255}

		points := make([]vector, len(f.Corners)) // right, up, ahead of the camera
		for i, p := range f.Corners {
			d := vector(p).minus(from)
			points[i] = vector{d.dot(right), d.dot(up), d.dot(ahead)}
		}
		points = cut(points)
		screen := make([]plane.P2, len(points))
		for i, p := range points {
			screen[i] = plane.P2{float64(w)/2 + p[0]/p[2]*scale, float64(h)/2 - p[1]/p[2]*scale}
		}
		// 1/distance is linear on the screen
		n := vector{normal.dot(right), normal.dot(up), normal.dot(ahead)}
		if len(points) < 3 {
			continue
		}
		offset := n.dot(points[0])
		if math.Abs(offset) < 1e-9 {
			continue
		}
		fill(screen, w, h, func(x, y int) {
			ray := vector{(float64(x) + 0.5 - float64(w)/2) / scale, (float64(h)/2 - float64(y) - 0.5) / scale, 1}
			if closer := n.dot(ray) / offset; closer > depth[y*w+x]*(1+1e-9) {
				depth[y*w+x], shade[y*w+x], surface[y*w+x] = closer, paint, seen[key]
			}
		})
	}
	result := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			var sum [3]int
			for k := range over * over {
				i := (y*over+k/over)*w + x*over + k%over
				c := shade[i]
				if line(depth, surface, i, w) {
					c = color.RGBA{c.R / 3, c.G / 3, c.B / 3, 255}
				}
				sum[0], sum[1], sum[2] = sum[0]+int(c.R), sum[1]+int(c.G), sum[2]+int(c.B)
			}
			result.SetRGBA(x, y, color.RGBA{uint8(sum[0] / 4), uint8(sum[1] / 4), uint8(sum[2] / 4), 255})
		}
	}
	return result
}

// line reports whether another surface, or the same one at another distance, begins next to a pixel.
func line(depth []float64, surface []int32, i, w int) bool {
	for _, j := range []int{i + 1, i + w} {
		if j < len(depth) && (surface[i] != surface[j] || math.Abs(depth[i]-depth[j]) > 0.03*max(depth[i], depth[j])) {
			return true
		}
	}
	return false
}

func tone(c uint8, bright float64) uint8 { return uint8(min(max(float64(c)*bright, 0), 255)) }

func newell(corners []plane.P3) vector {
	var n vector
	for i, p := range corners {
		q := corners[(i+1)%len(corners)]
		n[0] += (p[1] - q[1]) * (p[2] + q[2])
		n[1] += (p[2] - q[2]) * (p[0] + q[0])
		n[2] += (p[0] - q[0]) * (p[1] + q[1])
	}
	return n.unit()
}

// cut removes what is behind the camera.
func cut(points []vector) []vector {
	var result []vector
	for i, p := range points {
		q := points[(i+1)%len(points)]
		if p[2] >= near {
			result = append(result, p)
		}
		if (p[2] >= near) != (q[2] >= near) {
			t := (near - p[2]) / (q[2] - p[2])
			result = append(result, vector{p[0] + t*(q[0]-p[0]), p[1] + t*(q[1]-p[1]), near})
		}
	}
	return result
}

// fill visits the pixels inside a polygon, by crossings of their rows.
func fill(ring []plane.P2, w, h int, visit func(x, y int)) (effort int) {
	low, high := math.Inf(1), math.Inf(-1)
	for _, p := range ring {
		low, high = min(low, p[1]), max(high, p[1])
	}
	for y := max(0, int(min(low, float64(h)))); y < h && float64(y) <= high; y++ {
		middle := float64(y) + 0.5
		var crossings []float64
		for i, p := range ring {
			q := ring[(i+1)%len(ring)]
			if (p[1] <= middle) != (q[1] <= middle) {
				crossings = append(crossings, p[0]+(middle-p[1])/(q[1]-p[1])*(q[0]-p[0]))
			}
		}
		slices.Sort(crossings)
		effort += 8 + len(ring)
		for i := 0; i+1 < len(crossings); i += 2 {
			start, end := max(crossings[i]-0.5, 0), min(crossings[i+1]-0.5, float64(w-1))
			effort += max(int(end-start), 0)
			for x := int(math.Ceil(start)); float64(x) <= end; x++ {
				visit(x, y)
			}
		}
	}
	return effort
}
