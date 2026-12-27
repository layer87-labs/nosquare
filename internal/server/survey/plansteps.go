package survey

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/planning"
)

// PlanSteps are the arguments of ToolPlanning: several steps that take effect together, or one thing alone.
type PlanSteps struct {
	planning.Request
	Steps []PlanStep `json:"steps,omitempty"`
}

// PlanStep is one of them.
type PlanStep struct {
	planning.Request
	As string `json:"as,omitempty" jsonschema:"a name for what this step makes; later steps use it with a $ in front wherever an id goes, e.g. as: unit, then node: $unit"`

	id string // of what it is about, once it is done
}

const maxPlanSteps = 30

var (
	stepName  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)
	reference = regexp.MustCompile(`^\$[A-Za-z0-9_-]{1,40}$`)
)

// planSteps carries out the steps one after the other. Every step finds the building as the one before has left it, so the
// result is the same as that of single changes. Nothing is stored here: a step that fails takes all of them with it.
func (j *job) planSteps(ctx context.Context, now *state, steps []PlanStep) (map[string][]byte, planning.Done, map[string]string, error) {
	var all planning.Done
	fail := func(err error, i int) (map[string][]byte, planning.Done, map[string]string, error) {
		return nil, planning.Done{}, nil, inStep(err, i, len(steps))
	}
	if len(steps) > maxPlanSteps {
		return nil, all, nil, fault.New(fault.Limit, "steps", "%d steps; one call takes up to %d", len(steps), maxPlanSteps)
	}
	day, _, _ := strings.Cut(j.Input.Tool.Time, "T")
	if day == "" {
		day = time.Now().UTC().Format(time.DateOnly)
	}
	names := map[string]string{}
	files, b, g := now.files, now.b, now.result.Geometry
	var states []map[string][]byte // after each step
	var err error
	started := time.Now()
	stale := false // whether g is older than the files
	for i := range steps {
		s := &steps[i]
		if s.As != "" && (!stepName.MatchString(s.As) || names[s.As] != "") {
			return fail(fault.New(fault.Usage, "as", "a name has 1 to 40 letters without accents, digits, - or _, and is given once"), i)
		}
		if len(steps) > 1 {
			if err := s.resolve(names); err != nil {
				return fail(err, i)
			}
		}
		if i > 0 && !onlyAdds(s.Request) {
			began := time.Now()
			if b, err = j.load(ctx, files); err != nil {
				return nil, all, nil, j.blame(ctx, err, states)
			}
			// the steps that follow may each read the building again, and half of the time is for the end of the change
			if limit := j.Limits.Timeout; limit > 0 && time.Since(started)+time.Duration(len(steps)-i-1)*time.Since(began) > limit/2 {
				return nil, all, nil, tooLong(len(steps), i)
			}
			if stale && needsGeometry(s.Request) {
				// the next one takes the place of this one in memory
				now.letGo(ctx)
				g = nil
				runtime.GC()
				began := time.Now()
				derived, err := geometry.Derive(ctx, b, geometry.Options{MaxHeights: maxHeights, MaxSolids: maxSolids})
				if err != nil {
					return nil, all, nil, err
				}
				g, stale = derived.Geometry, false
				// one more such step and the end of the change take about as long again each
				if limit := j.Limits.Timeout; limit > 0 && i+1 < len(steps) && time.Since(started)+3*time.Since(began) > limit*3/4 {
					return nil, all, nil, tooLong(len(steps), i)
				}
			}
		}
		var next map[string][]byte
		var done planning.Done
		next, done, err = planning.Apply(b, g, files, s.Request, day)
		if err != nil {
			return fail(err, i)
		}
		if err = j.Limits.weigh(next); err != nil {
			return fail(err, i)
		}
		files, stale = next, true
		states = append(states, files)
		if len(done.Created) > 0 {
			s.id = done.Created[0]
		}
		if s.As != "" {
			if s.id == "" {
				return fail(fault.New(fault.Usage, "as", "this step makes nothing that could have a name"), i)
			}
			names[s.As] = s.id
		}
		all.Created, all.Removed, all.Built = append(all.Created, done.Created...), append(all.Removed, done.Removed...), append(all.Built, done.Built...)
	}
	if len(steps) > 1 { // so that the step is named that leaves something the building cannot have
		if _, err = j.load(ctx, files); err != nil {
			return nil, all, nil, j.blame(ctx, err, states)
		}
	}
	return files, all, names, nil
}

func tooLong(steps, fit int) error {
	return fault.New(fault.Limit, "steps", "%d steps take too long in one call for this building; %d or fewer fit. Steps with panels take longest", steps, fit)
}

// lasting leaves out what one step has made and a later one has dropped again: nobody has to hear of it.
func lasting(done planning.Done, before, after *building.Building) planning.Done {
	there := func(b *building.Building) map[string]bool {
		ids := map[string]bool{}
		for id := range objects(b) {
			ids[id] = true
		}
		for _, o := range b.Observations {
			ids[o.ID] = true
		}
		return ids
	}
	was, is := there(before), there(after)
	keep := func(ids []string, in map[string]bool) (kept []string) {
		for _, id := range ids {
			if in[id] && !slices.Contains(kept, id) {
				kept = append(kept, id)
			}
		}
		return kept
	}
	return planning.Done{Created: keep(done.Created, is), Removed: keep(done.Removed, was), Built: keep(done.Built, is)}
}

// blame finds the step after which the files are no building any more.
func (j *job) blame(ctx context.Context, err error, states []map[string][]byte) error {
	first := sort.Search(len(states)-1, func(i int) bool {
		_, broken := j.load(ctx, states[i])
		return broken != nil
	})
	return inStep(err, first, len(states)+1)
}

// onlyAdds says whether a step looks at nothing that earlier steps may have changed, but for the files. A new line finds its
// ends there, and rooms, walls and the outline of the house are not changed by any plan.
func onlyAdds(r planning.Request) bool {
	switch {
	case r.Line != nil:
		return r.Line.ID == "" && r.Line.From.Opening == "" && r.Line.To.Opening == ""
	case r.Device != nil:
		return r.Device.Opening == "" && r.Device.Same == ""
	}
	return false
}

// needsGeometry says whether a step looks at the panels and what stands on a roof, or at where a device hangs.
func needsGeometry(r planning.Request) bool {
	return r.Panels != nil || r.Radio != nil && (len(r.Radio.Measured) > 0 || r.Radio.Same != "") || r.Device != nil && r.Device.Same != ""
}

// inStep says which step a mistake is in.
func inStep(err error, i, of int) error {
	if of < 2 || err == nil {
		return err
	}
	return at(err, fmt.Sprintf("step %d", i+1))
}

// resolve puts the ids of what earlier steps have made in place of their names.
func (s *PlanStep) resolve(names map[string]string) error {
	data, err := json.Marshal(s.Request)
	if err != nil {
		return err
	}
	if !strings.Contains(string(data), `"$`) {
		return nil
	}
	var tree any
	if err := json.Unmarshal(data, &tree); err != nil {
		return err
	}
	var walk func(v any) (any, error)
	walk = func(v any) (any, error) {
		switch v := v.(type) {
		case string:
			if !reference.MatchString(v) {
				return v, nil
			}
			if id := names[v[1:]]; id != "" {
				return id, nil
			}
			if len(names) == 0 {
				return nil, fault.New(fault.Ref, v, "no step before this one has a name; as gives it one")
			}
			return nil, fault.New(fault.Ref, v, "no step before this one has this name; there are: %s", strings.Join(slices.Sorted(maps.Keys(names)), ", "))
		case []any:
			for i := range v {
				if v[i], err = walk(v[i]); err != nil {
					return nil, err
				}
			}
		case map[string]any:
			for _, key := range slices.Sorted(maps.Keys(v)) {
				if key == "name" || key == "radio_source" || key == "source" { // written by people
					continue
				}
				if v[key], err = walk(v[key]); err != nil {
					return nil, err
				}
			}
		}
		return v, nil
	}
	if tree, err = walk(tree); err != nil {
		return err
	}
	if data, err = json.Marshal(tree); err != nil {
		return err
	}
	s.Request = planning.Request{}
	return json.Unmarshal(data, &s.Request)
}
