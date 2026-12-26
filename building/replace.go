package building

import (
	"slices"

	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/observation"
)

// Values are all rows about one dimension that nothing has replaced yet, oldest first. A value that only a later drawing
// hides is among them: it would come back when that one goes.
func (b *Building) Values(target, param string) []*observation.Observation {
	var all []*observation.Observation
	for _, s := range b.Sessions {
		all = append(all, s.Rows...)
	}
	return slices.DeleteFunc(observation.NotSuperseded(all), func(o *observation.Observation) bool {
		return o.Kind != observation.Dimension || o.Target.ID != target || o.Param != param
	})
}

// Replace puts one new row in the place of several old ones and returns what to add. A row names only one row that it
// replaces, and older versions of the program refuse a list there. So the new one names the last of them, and a note
// takes each of the others out. Without a new row the old ones are taken back: then nobody knows the value.
func Replace(row *canon.Node, old []*observation.Observation, why string) []*canon.Node {
	var rows []*canon.Node
	if row != nil {
		if len(old) > 0 {
			row.Set("supersedes", canon.NewString(old[len(old)-1].ID))
			old = old[:len(old)-1]
		}
		rows = append(rows, row)
	}
	for _, o := range old {
		note := &canon.Node{Kind: canon.Map}
		for _, field := range [][2]string{{"kind", string(observation.Note)}, {"target", o.Target.ID}, {"param", o.Param}, {"note", why}, {"source", "statement"}, {"supersedes", o.ID}} {
			if field[1] != "" {
				note.Set(field[0], canon.NewString(field[1]))
			}
		}
		rows = append(rows, note)
	}
	return rows
}
