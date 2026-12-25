// Package nosquare is the root of the as-built survey tool: from simple measurements to the geometry of a crooked
// building. The work is done in the packages below it, see docs/architecture.md.
package nosquare

const (
	Version         = "0.8.0"
	SchemaVersion   = 1
	GeometryVersion = "1.8" // a building without anything new in it is written as 1.7, see newestFormat in geometry
)
