package geometry

import "github.com/layer87-labs/nosquare/internal/plane"

// Spoiled are options with which parts of a building can fail after they were built, see broken.go.
func Spoiled(spoil func(k *plane.Kit, rule, id string)) Options { return Options{spoil: spoil} }

// PrismOf is what goes wrong when a solid with this corner is made.
func PrismOf(k *plane.Kit, corner Point3) error {
	w := &work{Kit: k, options: Options{}.withDefaults()}
	return w.Try(func() { w.prism("body", []Point3{corner}, []Point3{corner}) })
}

// Probed are options with which every operation of the Kit can fail.
func Probed(probe func(k *plane.Kit)) Options { return Options{probe: probe} }
