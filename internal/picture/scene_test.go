package picture

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"testing"

	"github.com/layer87-labs/nosquare/internal/plane"
)

func cube(at plane.P3, size float64, p Part) Part {
	var bottom, top []plane.P3
	for _, k := range [][2]float64{{0, 0}, {1, 0}, {1, 1}, {0, 1}} {
		bottom = append(bottom, plane.P3{at[0] + k[0]*size, at[1] + k[1]*size, at[2]})
		top = append(top, plane.P3{at[0] + k[0]*size, at[1] + k[1]*size, at[2] + size})
	}
	p.Add(bottom, top)
	return p
}

var (
	white = color.RGBA{255, 255, 255, 255}
	red   = color.RGBA{220, 30, 30, 255}
	ink   = color.RGBA{0, 0, 0, 255}
	blue  = color.RGBA{30, 30, 220, 255}
	front = Camera{From: plane.P3{500, -5000, 800}, At: plane.P3{500, 500, 500}, Angle: 30}
)

func drawn(t *testing.T, strip int, parts ...Part) *image.RGBA {
	t.Helper()
	img, err := scene(t.Context(), parts, front, 240, 180, strip, white)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// Whoever looks at a picture must not see in how many strips it was drawn.
func TestStripsMakeTheSamePicture(t *testing.T) {
	parts := []Part{
		cube(plane.P3{0, 0, 0}, 1000, Part{Color: red}),
		cube(plane.P3{300, -900, 100}, 500, Part{Color: blue, Clear: 0.5, Dashed: true}),
		cube(plane.P3{100, 400, 500}, 200, Part{Color: blue, Shines: true, Smooth: true}),
	}
	want := drawn(t, 180, parts...)
	for _, strip := range []int{1, 7, 96} {
		if got := drawn(t, strip, parts...); !bytes.Equal(got.Pix, want.Pix) {
			t.Errorf("strips of %d rows make another picture", strip)
		}
	}
}

func TestLooksOfParts(t *testing.T) {
	middle := func(parts ...Part) color.RGBA { return drawn(t, 96, parts...).RGBAAt(120, 90) }
	behind, before := plane.P3{0, 1500, 0}, plane.P3{0, 0, 0}
	is := func(c color.RGBA) (r, b bool) { return c.R > c.B+40, c.B > c.R+40 }

	if r, _ := is(middle(cube(behind, 1000, Part{Color: blue}), cube(before, 1000, Part{Color: red}))); !r {
		t.Error("what is nearer does not hide what is behind it")
	}
	hidden := middle(cube(before, 1000, Part{Color: red}))
	if got := middle(cube(before, 1000, Part{Color: red}), cube(behind, 1000, Part{Color: blue, Shines: true})); got == hidden || got.B <= hidden.B {
		t.Errorf("a pipe in a wall is not seen: %v", got)
	}
	through := middle(cube(before, 1000, Part{Color: red, Clear: 0.5}), cube(behind, 1000, Part{Color: blue}))
	if through.B <= hidden.B+30 || through.R <= 80 {
		t.Errorf("a clear part shows one of both alone: %v", through)
	}
	if a, b := middle(cube(before, 1000, Part{Color: red, Clear: 0.5}), cube(behind, 1000, Part{Color: blue})), middle(cube(behind, 1000, Part{Color: blue}), cube(before, 1000, Part{Color: red, Clear: 0.5})); a != b {
		t.Error("the order of the parts matters")
	}

	dark := func(p Part) (n int) {
		img := drawn(t, 96, cube(before, 1000, p))
		for i := 0; i < len(img.Pix); i += 4 {
			if int(img.Pix[i])+int(img.Pix[i+1])+int(img.Pix[i+2]) < 480 {
				n++
			}
		}
		return n
	}
	if solid, dashed := dark(Part{Color: white, Edge: ink}), dark(Part{Color: white, Edge: ink, Dashed: true}); dashed == 0 || dashed > solid*3/4 {
		t.Errorf("dashed edges have %d dark pixels, closed ones %d", dashed, solid)
	}
}

// Threat: faces that cover the whole picture, one behind the other, take time for every pixel although nobody sees them.
func TestFacesBehindEachOtherAreLimited(t *testing.T) {
	stack := func(n int) error {
		var p Part
		for i := range n {
			z := float64(i)
			p.Faces = append(p.Faces, []plane.P3{{-1e5, -1e5, z}, {1e5, -1e5, z}, {1e5, 1e5, z}, {-1e5, 1e5, z}})
		}
		_, err := Scene(t.Context(), []Part{p}, Camera{From: plane.P3{0, -10, 20_000}, At: plane.P3{}, Angle: 26}, 960, 720, color.RGBA{A: 255})
		return err
	}
	if err := stack(20); err != nil {
		t.Errorf("20 faces: %v", err)
	}
	if err := stack(400); !errors.Is(err, ErrTooMuch) {
		t.Errorf("400 faces: %v", err)
	}
	over, stop := context.WithCancel(t.Context())
	stop()
	if _, err := Scene(over, []Part{{Faces: [][]plane.P3{{{0, 0, 0}, {1, 0, 0}, {0, 1, 0}}}}}, Camera{From: plane.P3{0, -10, 20}, Angle: 26}, 96, 72, color.RGBA{}); !errors.Is(err, context.Canceled) {
		t.Errorf("after the end of the time: %v", err)
	}
}
