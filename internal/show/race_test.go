//go:build race

package show

// The race detector takes about ten times as long, and whether everything is named has nothing to do with it.
func init() { everyHouse = false }
