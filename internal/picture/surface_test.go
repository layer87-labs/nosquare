package picture_test

import (
	"image/color"
	"testing"

	"github.com/layer87-labs/nosquare/internal/picture"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// An old floor is a little uneven. Its triangles are one floor all the same.
func TestOneSurfaceHasNoLinesInside(t *testing.T) {
	dark := func(surface int) (n int) {
		paint := color.RGBA{228, 216, 198, 255}
		img := picture.Draw([]picture.Face{
			{Corners: []plane.P3{{0, 0, 0}, {4000, 0, 0}, {4000, 4000, 200}}, Color: paint, Surface: surface},
			{Corners: []plane.P3{{0, 0, 0}, {4000, 4000, 200}, {0, 4000, 0}}, Color: paint, Surface: surface},
		}, picture.Camera{From: plane.P3{2000, 1900, 3000}, At: plane.P3{2000, 2000, 100}, Angle: 40}, 100, 100)
		for i := 0; i < len(img.Pix); i += 4 {
			if img.Pix[i] < 120 {
				n++
			}
		}
		return n
	}
	if with, without := dark(0), dark(1); with == 0 || without != 0 {
		t.Errorf("%d dark pixels between two surfaces, %d within one", with, without)
	}
}
