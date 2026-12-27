//go:build race

package geometry_test

// The race detector takes about ten times as long, and the places differ in nothing that matters to it.
func init() { everyPlace = 10 }
