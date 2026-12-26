package solve

import "context"

// LikeReference is the solver without the deliberate change that treats the errors of a drawing as related.
var LikeReference = Robust{drawnAlone: true}

// HeldInPlan is the rule of 0.14 by itself: a point is determined when its place in the frame it was solved in is known
// well enough without the defaults. It is computed from the whole inverse.
func HeldInPlan(ctx context.Context, problem *Problem) (map[string]bool, error) {
	n, err := newNetwork(problem)
	if err != nil {
		return nil, err
	}
	equations := n.equations
	if n.holdsFrame() {
		equations = equations[len(n.datum()):]
	}
	start, held := n.start(equations, nil), map[string]bool{}
	for _, c := range n.components(equations, start.has) {
		if err := c.solve(ctx, start, NewSolution()); err != nil {
			return nil, err
		}
		inverse, err := c.observed.inverse(ctx)
		if err != nil {
			return nil, err
		}
		for i, p := range c.points {
			held[n.names[p]] = inverse.At(2*i, 2*i)+inverse.At(2*i+1, 2*i+1) < heldTo*heldTo
		}
	}
	return held, nil
}
