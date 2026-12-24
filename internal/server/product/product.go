// Package product holds every name of the product that others store or depend on: operators in their configuration and
// dashboards, browsers in their cookies, AI clients in their registration. Changing one of them later breaks something for
// somebody, so they are all here.
package product

const (
	Name         = "nosquare"  // name of an instance that has no other one, of its cookies and its database connections
	EnvPrefix    = "NOSQUARE_" // of the settings
	MetricPrefix = "nosquare."
)

// What AI clients store. None of it names the product, so that a new name does not break their connections.
const (
	MCPPath      = "/mcp"
	ScopeRead    = "buildings:read"
	ScopeWrite   = "buildings:write"
	AccessToken  = "at_" // beginning of the tokens, for people and scanners that find one
	RefreshToken = "rt_"
)
