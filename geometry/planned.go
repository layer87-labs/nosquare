package geometry

import (
	"context"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/observation"
)

// Undetermined lists the points of the plan that would still not be determined with these measurements taken as
// well. A room is determined, and a drawing no longer calls it partly measured, when none of its points is listed.
func Undetermined(ctx context.Context, b *building.Building, values []*observation.Observation) (map[string]bool, error) {
	with := *b
	with.Observations = slices.Concat(b.Observations, values)
	problem, _ := newModel(&with).planProblem()
	plan, err := Options{}.withDefaults().Solver.Solve(ctx, problem)
	if err != nil {
		return nil, err
	}
	// a point that had to be moved to keep the order along its wall is not determined either, as in Derive
	xy := make(map[string]Point2, len(plan.XY))
	for p, at := range plan.XY {
		xy[p] = Point2(at).Round()
	}
	for _, p := range putInOrder(problem.Sides, xy) {
		delete(plan.Determined, p)
	}
	found := map[string]bool{}
	for _, p := range problem.Points {
		if !plan.Determined[p] {
			found[p] = true
		}
	}
	// points of a room that are known in the plan only, beside others known only against the datum, still have to be tied
	for _, s := range b.Storeys {
		for _, r := range s.Rooms {
			var loose []string
			joined := false
			for _, p := range r.Boundary {
				inPlan, atDatum := plan.Known(p)
				if inPlan && !atDatum {
					loose = append(loose, p)
				}
				joined = joined || atDatum && !inPlan
			}
			if joined {
				for _, p := range loose {
					found[p] = true
				}
			}
		}
	}
	return found, nil
}
