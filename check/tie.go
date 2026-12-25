package check

import (
	"cmp"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/observation"
)

// about is what a finding is about, whatever the order of its objects.
func about(rule string, objects []string) string {
	return rule + " " + strings.Join(slices.Compact(slices.Sorted(slices.Values(objects))), " ")
}

// Ties finds the finding that an id names, also an id from another state of the building; -1 when there is none.
//
// The id of a contradiction between measurements holds their ids, in an order that any new measurement can change. So the
// rule and the set of measurements count. A value that was measured again with the same result counts as the one it replaces.
// When a value is added to the set or leaves it, the id still names the open contradiction with at least two values in
// common, as long as one set holds the other and there is only one such contradiction. A corrected value is another
// measurement: when it is still part of a contradiction, an id with the old one does not name that. With the same set it does
// not matter whether chance can explain the contradiction by now or no longer can.
func Ties(b *building.Building, found []Finding) func(id string) int {
	ids := map[string]int{}
	for i := range found {
		ids[found[i].ID] = i
	}
	var rows map[string]string // every measurement, and the first one with its result
	objects := map[int][]string{}
	return func(id string) int {
		if i, ok := ids[id]; ok {
			return i
		}
		rule, rest := "", ""
		for _, r := range []string{"measurement_conflict", "measurement_doubtful"} {
			if after, ok := strings.CutPrefix(id, "f-"+strings.ReplaceAll(r, "_", "-")+"-"); ok {
				rule, rest = r, after
			}
		}
		if rule == "" {
			return -1
		}
		if rows == nil {
			var all []*observation.Observation // also those that others have replaced
			for _, s := range b.Sessions {
				all = append(all, s.Rows...)
			}
			rows, _ = firsts(all)
			for i := range found {
				if f := &found[i]; f.Rule == "measurement_conflict" || f.Rule == "measurement_doubtful" {
					objects[i] = distinct(f.Objects, rows)
				}
			}
		}
		named := distinct(split(rest, rows), rows)
		tied := -1
		for i := range found {
			if objects[i] != nil && found[i].Status == Open && slices.Equal(objects[i], named) {
				if tied = i; found[i].Rule == rule {
					break
				}
			}
		}
		if tied >= 0 {
			return tied
		}
		for i := range found {
			f := &found[i]
			if f.Rule != rule || f.Status != Open {
				continue
			}
			shared := 0
			for _, o := range objects[i] {
				if slices.Contains(named, o) {
					shared++
				}
			}
			if shared < 2 || shared != min(len(named), len(objects[i])) {
				continue
			}
			if tied >= 0 {
				return -1
			}
			tied = i
		}
		return tied
	}
}

// firsts leads from every row to the one it repeats with the same result, or to itself. It looks at every row once, however
// long the chain of repetitions is and even if it leads back to itself; steps says how often it went from one to the next.
func firsts(rows []*observation.Observation) (first map[string]string, steps int) {
	repeated, before := observation.Repeated(rows), map[string]string{}
	for _, o := range rows {
		if repeated[o.ID] {
			before[o.ID] = o.Supersedes
		}
	}
	first = map[string]string{}
	for _, o := range rows {
		id := o.ID
		var way []string
		for first[id] == "" {
			first[id] = id // for now: a chain that comes back here ends
			way = append(way, id)
			old, ok := before[id]
			if !ok {
				break
			}
			id = old
			steps++
		}
		for _, x := range way {
			first[x] = first[id]
		}
	}
	return first, steps
}

// distinct are the first rows of measurements, in order.
func distinct(ids []string, first map[string]string) []string {
	result := make([]string, 0, len(ids))
	for _, id := range ids {
		result = append(result, cmp.Or(first[id], id))
	}
	slices.Sort(result)
	return slices.Compact(result)
}

// split takes ids apart that were joined with hyphens, which they have themselves; nil when one is not known.
func split(joined string, known map[string]string) []string {
	const longest = 1000 // bytes; an entry holds at most 300 characters
	if len(joined) > longest {
		return nil
	}
	dead := map[int]bool{} // from here on it does not work out
	var from func(start int) []string
	from = func(start int) []string {
		if dead[start] {
			return nil
		}
		for end := len(joined); end > start; end-- { // the longest first
			if end < len(joined) && joined[end] != '-' || known[joined[start:end]] == "" {
				continue
			}
			if end == len(joined) {
				return []string{joined[start:end]}
			}
			if rest := from(end + 1); rest != nil {
				return append(rest, joined[start:end])
			}
		}
		dead[start] = true
		return nil
	}
	return from(0)
}
