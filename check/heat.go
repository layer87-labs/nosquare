package check

import "github.com/layer87-labs/nosquare/heat"

// typicalValues finds U-values that name a place in the list of typical ones and are not the value there. Somebody would
// take them for published ones.
func (c *checker) typicalValues() {
	if c.b.Heat == nil {
		return
	}
	for i := range c.b.Heat.Values {
		if x := &c.b.Heat.Values[i]; x.Typical != "" && !heat.TypicalValues().Holds(x) {
			text := number(x.U)
			if x.To > x.U {
				text += "–" + number(x.To)
			}
			c.add(newFinding("typical_value_mismatch", x.Objects, text, x.Typical).with(x.U, "W/(m²K)"))
		}
	}
}
