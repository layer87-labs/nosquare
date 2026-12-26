package building

import (
	"cmp"
	"slices"
	"strings"
)

const shownIDs = 10

// Nearest lists up to ten of the ids there are, for a message about one that is not there: first those that begin like it.
func Nearest(wanted string, ids []string) string {
	alike := func(id string) int {
		n := 0
		for n < min(len(id), len(wanted)) && id[n] == wanted[n] {
			n++
		}
		return n
	}
	ids = slices.Compact(slices.Sorted(slices.Values(ids)))
	slices.SortStableFunc(ids, func(a, b string) int { return cmp.Compare(alike(b), alike(a)) })
	more := ""
	if len(ids) > shownIDs {
		ids, more = ids[:shownIDs], ", …"
	}
	return strings.Join(ids, ", ") + more
}

// IDs are all ids of some kinds of objects, such as room or element.
func (b *Building) IDs(categories ...string) []string {
	var ids []string
	for id, x := range b.index {
		if slices.Contains(categories, x.category) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}
