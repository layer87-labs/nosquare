package draw

import (
	"cmp"
	"context"
	"errors"
	"math"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// Types of drawings in the order in which they are numbered.
func Types() []string {
	return []string{"plan", "section", "elevation", "site", "outdoor", "room", "systems", "structure", "panels"}
}

// Scales are the usual ones, as the number after 1:.
func Scales() []float64 { return []float64{10, 20, 25, 50, 100, 200, 500} }

// House and Plot are how much a drawing shows.
const (
	House = "house"
	Plot  = "plot"
)

// Request says what to draw.
type Request struct {
	Types     []string
	Scale     float64        // 0: the usual one for the size of the building
	Storey    string         // only this one
	Room      string         // only this one
	Section   *[2][2]float64 // where section A runs instead of the places chosen for the building
	Furniture bool           // plans of storeys and rooms show free objects
	Show      string         // House or Plot; empty: a site plan shows the plot, everything else the house alone
	Planned   bool           // planned lines and devices are drawn too, dash-dotted
	Battens   bool           // the recorded counter battens and battens are drawn below solar panels
	Field     string         // only this field of solar panels
}

type job func(*Model) (*drawing, error)

// jobs lists one function per drawing.
func (m *Model) jobs(r Request) ([]job, error) {
	if r.Storey != "" && m.storey[r.Storey] == nil {
		return nil, fault.New(fault.Ref, r.Storey, "no such storey; known: %s", strings.Join(m.storeyIDs(), ", "))
	}
	if r.Room != "" && !slices.ContainsFunc(m.rooms, func(x *geometry.Room) bool { return x.ID == r.Room }) {
		var ids []string
		for _, x := range m.rooms {
			ids = append(ids, x.ID)
		}
		return nil, fault.New(fault.Ref, r.Room, "no such room; known: %s", strings.Join(ids, ", "))
	}
	if r.Field != "" && !slices.ContainsFunc(m.g.Solar, func(f *geometry.SolarField) bool { return f.ID == r.Field }) {
		return nil, fault.New(fault.Ref, r.Field, "no such field of solar panels")
	}
	corners := m.extent()
	size := max(plane.Dist(corners[0], corners[1]), plane.Dist(corners[0], corners[3]))
	scale, site := r.Scale, r.Scale
	if scale == 0 {
		scale, site = 50, 100
		if size > 20_000 {
			scale = 100
		}
		if size > 12_000 {
			site = 200
		}
	}
	whole := m.g.Site != nil && r.Show != House // for the drawings that are about the plot
	if r.Show == Plot {
		if m.g.Site == nil {
			return nil, fault.New(fault.Ref, "plot", "this building has no plot yet; see docs/data-model.md, section 13")
		}
		size = max(size, m.plotSize())
	}
	outside := 100.0
	if whole {
		if size := m.plotSize(); size > 100_000 {
			outside = 500
		} else if size > 50_000 {
			outside = 200
		}
		site = cmp.Or(r.Scale, outside)
	}
	outside = cmp.Or(r.Scale, outside)
	if r.Show == Plot && r.Scale == 0 && size > 20_000 {
		scale = max(100, outside)
	}
	marks := m.markers()
	if r.Section != nil {
		marks = []Marker{marker("A", r.Section[0], r.Section[1])}
	}
	storeys := m.storeyIDs()
	if r.Storey != "" {
		storeys = []string{r.Storey}
	}
	var result []job
	add := func(draw func(*Model) *drawing) {
		result = append(result, func(m *Model) (*drawing, error) {
			m.around, m.planned = r.Show == Plot, r.Planned
			return draw(m), nil
		})
	}
	for _, kind := range r.Types {
		switch kind {
		case "plan":
			for _, s := range storeys {
				add(func(m *Model) *drawing { return m.planDrawing(s, scale, marks) })
			}
		case "section":
			for _, x := range marks {
				add(func(m *Model) *drawing { return m.sectionDrawing(x, scale) })
			}
		case "elevation":
			if m.nothingStands() {
				continue
			}
			for _, v := range m.views() {
				add(func(m *Model) *drawing { return m.elevationDrawing(v, scale) })
			}
		case "site":
			if !m.hasOutline() && (!whole || m.emptyPlot()) {
				continue // nothing measured so far says where the house or its garden ends
			}
			add(func(m *Model) *drawing {
				m.around = whole
				return m.siteDrawing(site)
			})
		case "outdoor":
			if m.g.Site == nil {
				continue
			}
			for _, d := range m.disciplines() {
				if len(m.outdoors(d)) > 0 {
					add(func(m *Model) *drawing { return m.outdoorDrawing(d, outside) })
				}
			}
			if len(m.trenchCuts()) > 0 {
				add(func(m *Model) *drawing { return m.trenchDrawing(cmp.Or(r.Scale, 10)) })
			}
		case "room":
			for _, x := range m.rooms {
				wanted := x.ID == r.Room || r.Room == "" && slices.Contains(storeys, x.Storey) && x.Floor.Kind != "none"
				if wanted && m.knows(x) != unmeasured {
					result = append(result, func(m *Model) (*drawing, error) {
						m.planned = r.Planned
						return m.roomDrawing(x.ID, r.Scale)
					})
				}
			}
		case "systems":
			for _, d := range m.disciplines() {
				for _, s := range storeys {
					if len(m.systemsOn(s, d)) > 0 {
						add(func(m *Model) *drawing { return m.servicesDrawing(s, d, scale) })
					}
				}
			}
		case "structure":
			members := m.structure()
			for _, roof := range []bool{false, true} {
				for _, s := range storeys {
					if len(members.on(s, roof)) > 0 {
						add(func(m *Model) *drawing { return m.structureDrawing(s, scale, roof) })
					}
				}
			}
		case "panels":
			for _, f := range m.g.Solar {
				if (r.Field == "" || r.Field == f.ID) && (shown(f.State) || r.Planned && f.State == building.Planned) {
					if below := geometry.RaftersUnder(m.g, f.ID); below != nil {
						add(func(m *Model) *drawing { return m.panelsDrawing(f, below, cmp.Or(r.Scale, 50), r.Battens) })
					}
				}
			}
		default:
			return nil, fault.New(fault.Usage, kind, "no such type of drawing; known: %s", strings.Join(Types(), ", "))
		}
	}
	if len(result) == 0 {
		return nil, fault.New(fault.Empty, "", "nothing to draw for %s", strings.Join(r.Types, ", "))
	}
	return result, m.kit.Err()
}

// Draw makes the sheets of a request and hands each one over with its place in the set. Several are made at once and
// handed over in any order: do has to be safe for concurrent use. The first error ends the work.
func (m *Model) Draw(ctx context.Context, r Request, meta Meta, do func(i int, s *Sheet) error) error {
	own := *m
	m, own.furniture = &own, r.Furniture
	work, err := m.jobs(r)
	if err != nil {
		return err
	}
	working, cancel := context.WithCancel(ctx)
	defer cancel()
	next := make(chan int)
	errs := make([]error, len(work))
	var group sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), len(work)) {
		group.Go(func() {
			for i := range next {
				if errs[i] = m.one(working, work[i], i, len(work), meta, do); errs[i] != nil {
					cancel()
				}
			}
		})
	}
	for i := range work {
		if working.Err() != nil {
			break
		}
		next <- i
	}
	close(next)
	group.Wait()
	for _, err := range errs {
		if err != nil && !errors.Is(err, context.Canceled) {
			return err
		}
	}
	return ctx.Err()
}

func (m *Model) one(ctx context.Context, draw job, i, total int, meta Meta, do func(int, *Sheet) error) error {
	fork := m.fork(ctx)
	d, err := draw(fork)
	if broken := fork.kit.Err(); broken != nil {
		return broken // whatever follows from it says less
	}
	if err != nil {
		return err
	}
	if low, _ := d.canvas.bounds(); math.IsInf(low[0], 0) {
		return fault.New(fault.Empty, d.name, "nothing to draw")
	}
	d.canvas.interrupt()
	s, err := fork.compose(d, i+1, total, meta)
	if err != nil {
		return err
	}
	return do(i, s)
}

// Count is the number of sheets of a request.
func (m *Model) Count(r Request) (int, error) {
	work, err := m.jobs(r)
	return len(work), err
}
