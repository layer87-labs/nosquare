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
	"github.com/layer87-labs/nosquare/internal/i18n"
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

// job makes one drawing. The blank one has its title and name, for a sheet that says that the drawing could not be made.
type job struct {
	blank drawing
	draw  func(*Model) (*drawing, error)
	lost  error // why nobody knows whether there is such a drawing; nothing is drawn then
}

// jobs lists one function per drawing. What fails while it looks which ones there are costs those alone; the panics are in the
// Kit of m.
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
	size := 0.0
	if m.kit.Try(func() {
		corners := m.extent()
		size = max(plane.Dist(corners[0], corners[1]), plane.Dist(corners[0], corners[3]))
	}) != nil { // it only chooses a scale: the box around everything does as well
		box := m.g.Building.Box
		size = max(box[1][0]-box[0][0], box[1][1]-box[0][1])
	}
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
	var marks []Marker
	var unmarked error // why nobody knows where the sections run
	if r.Section != nil {
		marks = []Marker{marker("A", r.Section[0], r.Section[1])}
	} else {
		unmarked = m.kit.Try(func() { marks = m.markers() })
	}
	storeys := m.storeyIDs()
	if r.Storey != "" {
		storeys = []string{r.Storey}
	}
	var result []job
	blankOf := func(title, name, storey string) drawing {
		if storey == "" {
			return drawing{title: title, name: name, storeys: storeys}
		}
		return drawing{title: title, name: name, storeys: []string{storey}, subtitle: m.name(m.storey[storey].Named)}
	}
	add := func(title, name, storey string, draw func(*Model) *drawing) {
		result = append(result, job{blank: blankOf(title, name, storey), draw: func(m *Model) (*drawing, error) {
			m.around, m.planned = r.Show == Plot, r.Planned
			return draw(m), nil
		}})
	}
	// find does what decides whether there are such drawings. When that cannot be computed nobody knows, and a sheet with this
	// title says so.
	find := func(title, name, storey string, do func()) {
		before := len(result)
		if err := m.kit.Try(do); err != nil {
			result = append(result[:before], job{blank: blankOf(title, name, storey), lost: err})
		}
	}
	word := m.t.word
	for _, kind := range r.Types {
		switch kind {
		case "plan":
			for _, s := range storeys {
				add(word["plan"]+" "+m.name(m.storey[s].Named), "plan-"+shortID(s, "s-"), "", func(m *Model) *drawing {
					if unmarked != nil {
						m.rough = append(slices.Clone(m.rough), word["section"])
					}
					return m.planDrawing(s, scale, marks)
				})
			}
		case "section":
			if unmarked != nil {
				result = append(result, job{blank: blankOf(word["section"], "section", ""), lost: unmarked})
			}
			for _, x := range marks {
				add(word["section"]+" "+x.Letter+"–"+x.Letter, "section-"+strings.ToLower(x.Letter), "", func(m *Model) *drawing { return m.sectionDrawing(x, scale) })
			}
		case "elevation":
			if m.nothingStands() {
				continue
			}
			find(word["elevation"], "elevation", "", func() {
				for _, v := range m.views() {
					add(v.name, "elevation-"+v.key, "", func(m *Model) *drawing { return m.elevationDrawing(v, scale) })
				}
			})
		case "site":
			title := word["site"]
			if whole {
				title = word["site_plan"]
			}
			find(title, "site", "", func() {
				if !m.hasOutline() && (!whole || m.emptyPlot()) {
					return // nothing measured so far says where the house or its garden ends
				}
				add(title, "site", "", func(m *Model) *drawing {
					m.around = whole
					return m.siteDrawing(site)
				})
			})
		case "outdoor":
			if m.g.Site == nil {
				continue
			}
			for _, d := range m.disciplines() {
				title, name := word["outdoor"]+" "+cmp.Or(m.t.disciplines[d], d), "outdoor-"+d
				find(title, name, "", func() {
					if len(m.outdoors(d)) > 0 {
						add(title, name, "", func(m *Model) *drawing { return m.outdoorDrawing(d, outside) })
					}
				})
			}
			find(word["trenches"], "outdoor-trenches", "", func() {
				if len(m.trenchCuts()) > 0 {
					add(word["trenches"], "outdoor-trenches", "", func(m *Model) *drawing { return m.trenchDrawing(cmp.Or(r.Scale, 10)) })
				}
			})
		case "room":
			for _, x := range m.rooms {
				if x.ID != r.Room && (r.Room != "" || !slices.Contains(storeys, x.Storey) || x.Floor.Kind == "none") {
					continue
				}
				blank := drawing{title: word["room"] + " " + m.name(x.Named), name: "room-" + shortID(x.ID, "r-"), storeys: []string{x.Storey}}
				if m.knows(x) != unmeasured {
					result = append(result, job{blank: blank, draw: func(m *Model) (*drawing, error) {
						m.planned = r.Planned
						return m.roomDrawing(x.ID, r.Scale)
					}})
				}
			}
		case "systems":
			for _, d := range m.disciplines() {
				for _, s := range storeys {
					title, name := word["systems"]+" "+cmp.Or(m.t.disciplines[d], d), "services-"+d+"-"+shortID(s, "s-")
					find(title, name, s, func() {
						if len(m.systemsOn(s, d)) > 0 {
							add(title, name, s, func(m *Model) *drawing { return m.servicesDrawing(s, d, scale) })
						}
					})
				}
			}
		case "structure":
			find(word["structure"], "structure", "", func() {
				members := m.structure()
				for _, roof := range []bool{false, true} {
					title, name := word["structure"], "structure-"
					if roof {
						title, name = word["roof_framing"], "structure-roof-"
					}
					for _, s := range storeys {
						if len(members.on(s, roof)) > 0 {
							add(title, name+shortID(s, "s-"), s, func(m *Model) *drawing { return m.structureDrawing(s, scale, roof) })
						}
					}
				}
			})
		case "panels":
			for _, f := range m.g.Solar {
				if r.Field != "" && r.Field != f.ID || !shown(f.State) && !(r.Planned && f.State == building.Planned) {
					continue
				}
				find(word["panels"], "panels-"+shortID(f.ID, "e-"), "", func() {
					if below := geometry.RaftersUnder(m.g, f.ID); below != nil {
						add(word["panels"], "panels-"+shortID(f.ID, "e-"), "", func(m *Model) *drawing { return m.panelsDrawing(f, below, cmp.Or(r.Scale, 50), r.Battens) })
					}
				})
			}
		default:
			return nil, fault.New(fault.Usage, kind, "no such type of drawing; known: %s", strings.Join(Types(), ", "))
		}
	}
	if err := m.kit.Err(); err != nil {
		return nil, err
	}
	if len(result) == 0 {
		return nil, fault.New(fault.Empty, "", "nothing to draw for %s", strings.Join(r.Types, ", "))
	}
	return result, nil
}

// Draw makes the sheets of a request and hands each one over with its place in the set. Several are made at once and
// handed over in any order: do has to be safe for concurrent use. The first error ends the work. A drawing that cannot be
// computed is none: a sheet with its title says so in its place, unless not a single one can be made. Draw returns the
// panics among the reasons, for the log.
func (m *Model) Draw(ctx context.Context, r Request, meta Meta, do func(i int, s *Sheet) error) (defects []*fault.Panic, err error) {
	defer fault.Recover(&err)
	own := *m
	m, own.furniture = &own, r.Furniture
	list := m.fork(ctx)
	work, err := list.jobs(r)
	if err != nil {
		return nil, err
	}
	working, cancel := context.WithCancel(ctx)
	defer cancel()
	next := make(chan int)
	errs, failed := make([]error, len(work)), make([]error, len(work))
	defects = slices.Concat(m.Defects(), list.Defects())
	defects = defects[:min(len(defects), plane.MostDefects)]
	var group sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), len(work)) {
		group.Go(func() {
			for i := range next {
				var s *Sheet
				if s, failed[i], errs[i] = m.one(working, work[i], i, len(work), meta); s != nil {
					errs[i] = do(i, s)
				}
				if errs[i] != nil {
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
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !slices.Contains(failed, nil) {
		return nil, failed[0]
	}
	for i, reason := range failed {
		if reason == nil {
			continue
		}
		if defect := new(fault.Panic); errors.As(reason, &defect) && !slices.Contains(defects, defect) && len(defects) < plane.MostDefects {
			defects = append(defects, defect)
		}
		s, err := m.fork(ctx).notMade(work[i].blank, reason, i+1, len(work), meta)
		if err == nil {
			err = do(i, s)
		}
		if err != nil {
			return nil, err
		}
	}
	return defects, nil
}

// one makes a sheet. Failed is why the drawing cannot be computed; err is something that ends all of them.
func (m *Model) one(ctx context.Context, work job, i, total int, meta Meta) (s *Sheet, failed, err error) {
	if work.lost != nil {
		return nil, work.lost, nil
	}
	fork := m.fork(ctx)
	failed = fork.kit.Try(func() {
		var d *drawing
		if d, err = work.draw(fork); err != nil || fork.kit.Err() != nil {
			return
		}
		if low, _ := d.canvas.bounds(); math.IsInf(low[0], 0) {
			err = fault.New(fault.Empty, d.name, "nothing to draw")
			return
		}
		d.canvas.interrupt()
		s, err = fork.compose(d, i+1, total, meta)
	})
	switch {
	case fork.kit.Err() != nil: // the end, or wrong input
		return nil, nil, fork.kit.Err()
	case failed != nil: // whatever follows from it says less
		return nil, failed, nil
	}
	return s, nil, err
}

// notMade is the sheet in the place of a drawing that could not be computed.
func (m *Model) notMade(d drawing, reason error, number, total int, meta Meta) (*Sheet, error) {
	const size = 3.5
	said := i18n.M("%s", reason.Error())
	if known := new(fault.Error); errors.As(reason, &known) {
		said = known.Text()
	}
	d.canvas, d.notMade = newCanvas(1, m.numbers), true
	for i, line := range wrap(m.t.fill("not_made", "reason", said.In(m.language)), 120, size) {
		d.canvas.write(0, -float64(i)*6, line, size)
	}
	s, err := m.compose(&d, number, total, meta)
	if err == nil {
		s.NotMade = said.In(m.language)
	}
	return s, err
}

// Count is the number of sheets of a request.
func (m *Model) Count(r Request) (n int, err error) {
	defer fault.Recover(&err)
	own, kit := *m, *m.kit // Draw reports the panics
	own.kit, kit.Defects = &kit, nil
	kit.At("")
	work, err := own.jobs(r)
	return len(work), err
}
