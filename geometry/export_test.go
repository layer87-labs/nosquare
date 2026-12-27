package geometry

import "github.com/layer87-labs/nosquare/internal/plane"

// Spoiled are options with which parts of a building can fail after they were built, see broken.go.
func Spoiled(spoil func(k *plane.Kit, rule, id string)) Options { return Options{spoil: spoil} }

// Probed are options with which every operation of the Kit can fail.
func Probed(probe func(k *plane.Kit)) Options { return Options{probe: probe} }
