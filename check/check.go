// Package check finds what contradicts, what is unusual and what is missing. It never changes anything.
package check

import (
	"cmp"
	"context"
	"errors"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/solve"
	"github.com/layer87-labs/nosquare/survey"
)

// Class says what a finding means and what has to be done about it.
type Class string

const (
	Contradiction Class = "contradiction"  // two statements cannot both be true
	Anomaly       Class = "anomaly"        // possible but unusual; can be confirmed in findings.yaml
	Recheck       Class = "recheck"        // probably wrong, but chance can still explain it
	Undetermined  Class = "undetermined"   // a measurement is missing
	PlanDeviation Class = "plan_deviation" // the building differs from its drawings
	Question      Class = "question"       // still to be answered
	Info          Class = "info"
)

// Severity is error, warning or info.
type Severity string

const (
	Error   Severity = "error"
	Warning Severity = "warning"
	Notice  Severity = "info"
)

func (c Class) severity() Severity {
	switch c {
	case Contradiction:
		return Error
	case Anomaly, Recheck, Undetermined:
		return Warning
	default:
		return Notice
	}
}

// Status of a finding.
type Status string

const (
	Open      Status = "open"
	Confirmed Status = "confirmed"
)

// Finding is one result of a check. Its id is built from the rule and the objects and therefore stable.
type Finding struct {
	ID       string   `json:"id"`
	Rule     string   `json:"rule"`
	Class    Class    `json:"class"`
	Severity Severity `json:"severity"`
	Status   Status   `json:"status"`
	Objects  []string `json:"objects"`
	Value    *float64 `json:"value"`
	Unit     string   `json:"unit"`
	Message  string   `json:"message"`
	Place    *Place   `json:"-"` // where a planned line meets another one

	// Defect is the panic that stopped a part of the check, for the log and for tests: what it was about can be content
	// of the building.
	Defect *fault.Panic `json:"-"`

	text i18n.Text
}

// Place is where two lines come closest. When nobody knows how high that is, only the plan of it counts. Storey is "" when
// that is not known, or outside.
type Place struct {
	Storey string          `json:"storey"`
	At     geometry.Point3 `json:"at"`
	High   bool            `json:"high"` // the height is known
}

// In returns the finding with its message in a language.
func (f Finding) In(lang string) Finding {
	if f.text.Format != "" {
		f.Message = f.text.In(lang)
	}
	return f
}

// say changes the message, keeping it translatable.
func (f *Finding) say(text i18n.Text) { f.text, f.Message = text, text.In("en") }

// StaleGeometry is the rule for a stored geometry that does not belong to the input.
const StaleGeometry = "stale_geometry"

// rules maps every rule to its class and its message.
var rules = map[string]struct {
	class Class
	text  string
}{
	StaleGeometry:                {Contradiction, "derived/geometry.json does not match the input; run derive"},
	"measurement_conflict":       {Contradiction, "cannot be true together with the others, %s %s off%s"},
	"measurement_doubtful":       {Recheck, "please measure again: %s %s off the others%s; chance can still explain it"},
	"room_impossible":            {Contradiction, "the measurements give no possible room: one of them is far off"},
	"outline_impossible":         {Contradiction, "the outside walls cross each other: a measurement is far off"},
	"wall_impossible":            {Contradiction, "the two faces of the wall do not lie opposite each other"},
	"layers_thickness_mismatch":  {Contradiction, "layers add up to %s mm, the wall is %s to %s mm thick"},
	"roof_thickness_missing":     {Undetermined, "was given from inside and nobody knows how thick it is, so the heights of ridge and eaves are not known either"},
	"roof_layers_mismatch":       {Contradiction, "layers add up to %s mm, the roof is recorded as %s mm thick"},
	"roof_box_no_wall":           {Anomaly, "the level box below the eaves is missing at %s eaves: no wall stands close enough behind all of it; the underside follows the slope there"},
	"roof_box_opening":           {Anomaly, "the level box below the eaves is missing at %s eaves: it would cover a window or door; the underside follows the slope there"},
	"typical_value_mismatch":     {Recheck, "the typical values do not have the U-value %s at the place it names (%s): choose it again, or enter it as your own value"},
	"network_disconnected":       {Contradiction, "%s node(s) are not connected to the source"},
	"niche_too_deep":             {Recheck, "the niche is as deep as the wall or deeper"},
	"niche_overlaps":             {Recheck, "the niche shares its place with an opening or another niche"},
	"opening_outside_wall":       {Contradiction, "opening reaches beyond its wall"},
	"opening_goes_on":            {Undetermined, "it goes on in the wall above, but nobody knows how far, because the height of a storey is missing: that wall is shown closed. Measure how high the storeys lie above each other"},
	"outside_building":           {Contradiction, "lies outside the outline of the building"},
	"point_not_on_wall":          {Contradiction, "thickness was measured at a point that is not on the wall"},
	"constraint_malformed":       {Contradiction, "constraint has the wrong number of points"},
	"ring_clockwise":             {Contradiction, "boundary is listed clockwise; it has to run counter-clockwise"},
	"fixture_through_surface":    {Anomaly, "reaches %s mm beyond the %s"},
	"object_blocks_door":         {Anomaly, "stands in the way of %s: %s mm"},
	"objects_overlap":            {Anomaly, "is %s mm inside of %s"},
	"object_impossible":          {Contradiction, "cannot be built with these sizes"},
	"count_not_whole":            {Contradiction, "%s: %s is no whole number"},
	"not_in_roof":                {Undetermined, "does not lie in a slope of the roof with these measurements"},
	"panels_collide":             {Anomaly, "solar panels that are there lie on something else that is recorded on the roof; one of the two is not where it is said to be"},
	"panels_beyond_roof":         {Anomaly, "solar panels that are there reach beyond their side of the roof as it is recorded"},
	"planned_panels_no_room":     {Anomaly, "moved solar panels lie on something else on the roof or beyond its edge, or nearer than they may; move them again or lay them in rows"},
	"panels_left_out_unmet":      {Anomaly, "%s place(s) left out by hand meet no panel any more"},
	"roof_through_storey":        {Recheck, "a roof goes on through a storey whose walls end at the roof above it: cut it out there, or let the walls end below it"},
	"roof_windows_overlap":       {Contradiction, "lies in the same place of the roof as another window"},
	"solar_too_many":             {Undetermined, "these are more solar panels than can be shown; take larger ones or a smaller roof"},
	geometry.NotComputed:         {Undetermined, "could not be computed. It is missing in the 3D view and the drawings, and the quantities do not count it, only others of its kind. The rest is as it should be. Look at its points and dimensions; if they are right, report this: %s"},
	geometry.RoomIncomplete:      {Undetermined, "the floor, the ceiling, the slab or the exact area of this room could not be computed and is missing. The rest is as it should be. Look at the heights and the openings in floor and ceiling; if they are right, report this: %s"},
	geometry.ClosingsMissing:     {Undetermined, "what closes the gaps below this roof could not be computed: there may be holes between the roof and the walls. The rest is as it should be. Look at the corners of the roof; if they are right, report this: %s"},
	geometry.EavesNotCut:         {Undetermined, "how the eaves are cut could not be computed, so a side of this roof is drawn without the cut. The rest is as it should be. Look at the eaves and the corners of the roof; if they are right, report this: %s"},
	geometry.JunctionsMissing:    {Undetermined, "what fills the places where walls and slabs of this storey meet could not be computed: there may be gaps, or a wall may come out of a floor that sags. The rest is as it should be. Look at the ends of the walls; if they are right, report this: %s"},
	geometry.WholeIncomplete:     {Undetermined, "something that follows from the whole building could not be computed: its extent, which ground it stands on, where lines cross outside, or what has no place yet. Everything else is as it should be. Report this: %s"},
	geometry.StepLost:            {Undetermined, "a step could not be computed. All or a part of this is missing in the 3D view, the drawings and the quantities: %s. Report this: %s"},
	geometry.GoneWith:            {Undetermined, "belongs to %s, which could not be computed. So it is missing too in the 3D view and the drawings, and the quantities do not count it"},
	geometry.DetailMissing:       {Undetermined, "a detail of it could not be computed and is not shown: the glass of a door, or what is said about steps and the measures nobody entered. The rest is as it should be. Look at its dimensions; if they are right, report this: %s"},
	geometry.LookMissing:         {Undetermined, "its look is not complete: the level box below an eaves could not be computed, so the underside follows the slope there. Only the 3D view is concerned. Look at the points of the roof; if they are right, report this: %s"},
	geometry.ShapeSimplified:     {Undetermined, "its shape could not be taken apart, so solar panels keep clear of more than it takes up. The rest is as it should be. Look at its points and dimensions; if they are right, report this: %s"},
	"not_checked":                {Undetermined, "the check of the %s stopped here, so something may be overlooked. All other findings stand. Look at the points and dimensions of this object; if they are right, report this: %s"},
	"wall_gap":                   {Anomaly, "part of the storey belongs to no room and no wall"},
	"opening_above_ceiling":      {Anomaly, "reaches %s mm above the ceiling and is not said to go on in the storey above"},
	"level_change_between_rooms": {Anomaly, "floor changes by %s mm at this opening"},
	"surface_not_level":          {Anomaly, "surface slopes by %s mm per m"},
	"wall_out_of_plumb":          {Anomaly, "wall leans by %s mm per m"},
	"angle_not_right":            {Anomaly, "corners are up to %s degrees off a right angle"},
	"undetermined":               {Undetermined, "measurements are missing"},
	"position_missing":           {Undetermined, "position is not known"},
	"only_devices_on_points":     {Undetermined, "is placed on a point of the plot, where only devices can be, so it is not shown: put it on the plot itself, or into a room"},
	"plot_point_unplaced":        {Undetermined, "has no place yet: measure it from two or more known points"},
	"plot_point_ambiguous":       {Undetermined, "two places fit the measurements; a third distance tells which"},
	"plot_height_loose":          {Undetermined, "its height is not connected to the house"},
	"step_height_missing":        {Undetermined, "has no step in the ground yet: measure the height at both ends of its top and of its foot"},
	"step_foot_missing":          {Undetermined, "nobody can tell where the ground steps here, so the depth of lines beside it is not known: enter its foot and measure the height at both ends of its top and of its foot"},
	"wall_ground_missing":        {Undetermined, "a line passes this wall, and nobody has said whether the ground is as high on one side as on the other, so its depth there is not known: measure the ground at the points of the line on both sides, or say that it is level on both sides; if the wall separates two levels, enter its foot"},
	"step_unsettled":             {Undetermined, "is being built or was removed, and nobody can tell how the ground runs there now, so the depth of lines beside it is not known. That stays so until a finished one is entered as existing, or the ground is measured and the entry of a removed one is taken out"},
	"ground_day_unreadable":      {Undetermined, "nobody can tell since when it is there: site.since has to be a day like 2027-05-31, or a year or month. Until then the depth of lines below it is not known"},
	"ground_undated":             {Undetermined, "the ground was changed here, and nobody can tell whether a height or depth was measured before or after that, so it is left out: enter the day of both like 2027-05-31, or measure again"},
	"ground_missing":             {Undetermined, "the ground was measured at a corner of the house but not at all of them: measure the others too, or enter one height for the house"},
	"level_contradicted":         {Contradiction, "is said to have the same ground on both sides, but measured heights on the two sides differ, so the depth of lines beside it is not known: take the statement back and enter the foot of the wall, or correct the heights. On ground that falls evenly, add points of the line close to the wall on both sides"},
	"level_unmeasured":           {Undetermined, "is said to have the same ground on both sides, but the ground was not measured at both points of a line that passes it, and between the known heights it is not level. So the depth of the line there is not known: measure the ground at both points, or add points of the line close to the wall on both sides"},
	"step_impossible":            {Contradiction, "gives no step in the ground: its foot has to lie beside its top and below it, and walls and banks must not cross; a garden wall with the same ground on both sides has no foot"},
	"terrain_too_detailed":       {Undetermined, "has too many points for a surface; the terrain is left out"},
	"spaces_impossible":          {Undetermined, "has no parking spaces: a row needs an outline of four points and a whole number of spaces from 1 to 200"},
	"steps_impossible":           {Undetermined, "has no steps: they need an outline of four points that begins with the lower edge, and a whole number from 1 to 100"},
	"roof_side_without_area":     {Contradiction, "a side of this roof has no area seen from above, because its corners lie on one line. It is not shown: a corner is wrong, or one is missing"},
	"area_impossible":            {Contradiction, "its outline crosses itself: a measurement or the order of the points is wrong"},
	"boundary_impossible":        {Contradiction, "the boundary crosses itself: a measurement or the order of the points is wrong"},
	"reference_not_convertible":  {Undetermined, "raw dimension cannot be converted: plaster thickness is unknown"},
	"wall_thickness_deviation":   {Undetermined, "was measured %s mm thick at one place, at the other only the drawing says something: %s mm. Measure there too"},
	"wall_thickness_not_as_told": {Undetermined, "was measured %s mm thick at one place, for the other somebody only stated %s mm. Measure there too"},
	"plan_deviation":             {PlanDeviation, "plan and survey differ by %s mm"},
	"chain_not_closed":           {Anomaly, "dimensions add up to %s mm, the drawing says %s mm"},
	"chain_geometry_difference":  {Anomaly, "the drawing says %s mm between them, the model has %s mm"},
	"drawing_difference":         {Anomaly, "%s says %s, %s says %s; %s"},
	"slab_below_ceiling":         {Anomaly, "raw slab reaches %s mm below the ceilings under it"},
	"raw_height_not_convertible": {Undetermined, "raw height cannot be converted: floor or ceiling build-up is unknown"},
	"line_shallow":               {Anomaly, "lies %s mm deep at its shallowest known point; the model of the plot asks for %s mm"},
	"line_uphill":                {Anomaly, "rises by %s mm from %s to %s, in the direction it was recorded in"},
	"line_near_tree":             {Anomaly, "passes the tree at %s mm; the model of the plot asks for %s mm"},
	"line_under_planned":         {Anomaly, "something is planned where this line lies: look before digging"},
	"build_up_unknown":           {Recheck, "names the layers %s, which the building does not have, so nothing follows from them. There are: %s"},
	"property_unknown":           {Recheck, "has the property %s, which the program does not know, so nothing follows from it. Known ones: %s"},
	"line_bared":                 {Anomaly, "will lie %s mm above the surface that is planned there"},
	"planned_crosses_line":       {Anomaly, "the planned line touches or crosses a line that is there: look before drilling or digging"},
	"planned_near_line":          {Anomaly, "the planned line comes within %s mm of a line that is there"},
	"line_size_unreadable":       {Undetermined, "its size cannot be read, or not all of it, so a planned line is compared with less than may be there: set core.size to its outer diameter in mm, a number like 100. Width and height go into the model, as in core.size: [200, 100]"},
	"steps_twice":                {Undetermined, "covers the same place as %s, but does not stand on the same points. So both count as there, or will when this one is built: use the same four points for a replacement"},
	"line_at_removed_shaft":      {Undetermined, "ends at the inspection shaft %s, which was removed: enter at which shaft it ends now, or that the line is gone as well"},
	"planned_at_opening":         {Anomaly, "the planned line runs through a window, door or passage"},
	"planned_at_member":          {Anomaly, "the planned line runs through a structural member"},
	"member_in_opening":          {Anomaly, "runs through %s"},
	"planned_not_checked":        {Undetermined, "on its way to or past a storey whose height nobody knows, the planned line was compared with nothing there: look for lines, openings and beams yourself before you drill, or measure how high that storey lies"},
	"planned_may_meet":           {Undetermined, "one of the two leads to or past a storey whose height nobody knows, so nobody can say how close the planned line comes to a line that is there: look for it yourself before you drill, or measure how high that storey lies"},
	"planned_under_tree":         {Anomaly, "the planned line passes %s mm from a tree, under its crown"},
	"lawn_dry":                   {Anomaly, "%s of %s m² are reached by no sprinkler"},
	"zone_flow":                  {Anomaly, "the devices behind this valve use %s l/min together, %s l/min arrive"},
	"open_question":              {Question, "%s"},
	"found_spot_off_wall":        {Anomaly, "found line %d: a place lies not on the wall it names"},
	"found_open_end":             {Question, "found line %d (%s): %d end(s) not known"},
	"device_outside_row":         {Anomaly, "%s does not fit into its row as recorded"},
	"devices_overlap":            {Anomaly, "%s and %s are recorded at the same place"},
	"breaker_without_circuit":    {Question, "%s: no circuit is recorded"},
	"circuit_without_breaker":    {Question, "no breaker is recorded for this circuit"},
	"socket_circuit_without_rcd": {Question, "%s feeds sockets and no residual current device is recorded in front of it"},
	"three_phase_on_one":         {Anomaly, "%s is recorded on one phase and feeds a three phase consumer"},
	"unregistered_type":          {Info, "type is not registered and is drawn generically"},
}

func newFinding(rule string, objects []string, params ...any) Finding {
	r := rules[rule]
	f := Finding{
		ID:   "f-" + strings.Join(append([]string{strings.ReplaceAll(rule, "_", "-")}, objects...), "-"),
		Rule: rule, Class: r.class, Severity: r.class.severity(), Status: Open, Objects: objects,
	}
	f.say(i18n.M(r.text, params...))
	return f
}

func (f Finding) with(value float64, unit string) Finding {
	f.Value, f.Unit = &value, unit
	return f
}

var number = canon.FormatNumber

// checker collects the findings of one run.
type checker struct {
	*plane.Kit
	b      *building.Building
	r      *geometry.Result
	g      *geometry.Geometry
	rooms  map[string]*geometry.Room
	points map[string]pointAt // determined ones, on demand
	levels map[string]int     // of what a line runs between, see levels
	found  []Finding
	// defects counts the findings with one, see plane.MostDefects.
	defects int
	lids    map[lidKey]*lid // on demand
	work    int             // spent on comparing bodies, see maxWork

	floating *geometry.Floating // on demand
	sheet    *survey.Catalogue  // on demand, for the numbers of corners
}

func (c *checker) add(f Finding) { c.found = append(c.found, f) }

// measured adds a finding whose message begins with its value.
func (c *checker) measured(rule string, value float64, unit string, objects ...string) {
	c.add(newFinding(rule, objects, number(value)).with(value, unit))
}

// Run returns all findings, the serious ones first. stored is the input hash of the geometry that is saved with the
// building, see geometry.StoredHash.
func Run(ctx context.Context, b *building.Building, r *geometry.Result, stored string) ([]Finding, error) {
	c := &checker{Kit: plane.NewKit(ctx), b: b, r: r, g: r.Geometry, rooms: map[string]*geometry.Room{}}
	for _, room := range c.g.Rooms {
		c.rooms[room.ID] = room
	}
	if stored != c.g.InputHash {
		c.add(newFinding(StaleGeometry, []string{"derived"}))
	}
	for _, part := range []struct {
		name string
		do   func()
	}{
		{"measurements", func() { c.measurements(ctx) }}, {"walls", c.walls}, {"rooms", c.eachRoom}, {"openings", c.openings},
		{"networks", c.networks}, {"fixtures", c.fixtures}, {"numbers of things", c.counts}, {"objects", c.freeObjects}, {"dimensions of drawings", c.drawings},
		{"slabs", c.slabs}, {"ground", c.ground}, {"boards", c.boards}, {"planned lines", c.planned}, {"members", c.members},
		{"solar panels", c.onRoofs}, {"layers of roofs", c.roofLayers}, {"typical values", c.typicalValues}, {"names", c.unknown},
	} {
		c.At("")
		if err := c.Try(part.do); err != nil {
			c.unfinished(part.name, err)
		}
	}
	for name, t := range c.g.Types {
		if !t.Registered {
			c.add(newFinding("unregistered_type", []string{name}))
		}
	}
	if err := c.Err(); err != nil {
		return nil, err
	}
	c.confirm()
	order := map[Severity]int{Error: 0, Warning: 1, Notice: 2}
	slices.SortStableFunc(c.found, func(a, b Finding) int {
		return cmp.Or(cmp.Compare(order[a.Severity], order[b.Severity]), cmp.Compare(a.Rule, b.Rule), cmp.Compare(a.ID, b.ID))
	})
	return c.found, nil
}

// unfinished says that a part of the check stopped. What it found until then stands, and so does everything else.
func (c *checker) unfinished(part string, err error) {
	object, reason := c.b.Info.ID, i18n.M("%s", err.Error())
	if known := new(fault.Error); errors.As(err, &known) {
		object, reason = cmp.Or(known.Place, object), known.Text()
	}
	f := newFinding("not_checked", []string{object}, i18n.M(part), reason)
	f.ID += "-" + strings.ReplaceAll(part, " ", "-")
	if defect := new(fault.Panic); errors.As(err, &defect) && c.defects < plane.MostDefects { // each holds a stack
		f.Defect = defect
		c.defects++
	}
	c.add(f)
}

func (c *checker) measurements(ctx context.Context) {
	for _, s := range c.r.Report.Skipped {
		if slices.ContainsFunc(c.g.Broken, func(x *geometry.Broken) bool { return x.ID == s.ID && x.Rule == s.Rule }) {
			continue
		}
		objects := s.Objects
		if s.Rule == "point_not_on_wall" {
			objects = []string{s.ID}
		}
		c.add(newFinding(s.Rule, objects))
	}
	for _, x := range c.g.Broken {
		if x.With != "" {
			c.add(newFinding(x.Rule, []string{x.ID, x.With}, x.With))
			continue
		}
		if x.Step != "" {
			f := newFinding(x.Rule, []string{x.ID}, i18n.M(x.Step), x.Said())
			f.ID += "-" + strings.ReplaceAll(x.Step, " ", "-")
			c.add(f)
			continue
		}
		c.add(newFinding(x.Rule, []string{x.ID}, x.Said()))
	}
	rows := byID(c.b.Rows())
	unitOf := func(id string) string {
		if rows[id].Kind == observation.Angle {
			return "degrees"
		}
		return "mm"
	}
	wrong := func(certain bool, ids []string, value float64, group i18n.Text) {
		rule, unit := "measurement_doubtful", unitOf(ids[0])
		if certain {
			rule = "measurement_conflict"
		}
		c.add(newFinding(rule, ids, number(value), i18n.M(unit), group).with(value, unit))
	}
	explained := map[string]bool{}
	for _, conflict := range c.r.Report.Conflicts {
		var ids []string
		suspects := conflict.InOrder()
		for _, s := range suspects {
			ids, explained[s.ID] = append(ids, s.ID), true
		}
		first := suspects[0]
		var hint i18n.Text
		switch {
		case len(conflict.RepeatWall) == 2:
			room, from, to := c.wallNumbers(ctx, conflict.RepeatWall)
			hint = i18n.M(" (or one of the %d listed: they explain it equally well and nothing tells which one is wrong; measure this wall again, all parts: %s, from corner %s to corner %s)", len(ids), room, from, to)
			if room == "" {
				hint = i18n.M(" (or one of the %d listed: they explain it equally well and nothing tells which one is wrong; measure this wall again, all parts)", len(ids))
			}
		case len(ids) > 1 && !conflict.Likely:
			hint = i18n.M(" (or one of the %d listed: they explain it equally well and nothing tells which one is wrong; start with this one)", len(ids))
		case len(ids) > 1 && first.Slip == solve.Point:
			hint = i18n.M(" (or one of the %d listed: they explain it equally well; repeat this one first, it would fit if one end was held at the next point, such as the other edge of a door)", len(ids))
		case first.Slip == solve.Point:
			hint = i18n.M(" (it would fit if one end was held at the next point, such as the other edge of a door)")
		case len(ids) > 1 && first.WouldFit != nil:
			hint = i18n.M(" (or one of the %d listed: they explain it equally well; repeat this one first, it would fit if it were %s mm: %s)",
				len(ids), number(*first.WouldFit), slips[first.Slip])
		case len(ids) > 1:
			hint = i18n.M(" (or one of the %d listed: they explain it equally well; repeat this one first)", len(ids))
		case first.WouldFit != nil:
			hint = i18n.M(" (it would fit if it were %s mm: %s)", number(*first.WouldFit), slips[first.Slip])
		}
		wrong(conflict.Strength == solve.Contradiction, ids, first.OffBy, hint)
	}
	for _, s := range c.r.Report.Suspects {
		if explained[s.ID] {
			continue
		}
		o, unit := rows[s.ID], unitOf(s.ID)
		if o.Source != "plan" {
			wrong(math.Abs(*s.Standardized) >= solve.Certain, []string{o.ID}, s.Residual, i18n.Text{})
		} else if math.Abs(s.Residual) > 30 {
			c.measured("plan_deviation", s.Residual, unit, o.ID)
		}
	}
}

// wallNumbers are the room of a wall and its corners as the measuring sheet numbers them, empty when it cannot.
func (c *checker) wallNumbers(ctx context.Context, wall []string) (room, from, to string) {
	if c.sheet == nil {
		var err error
		if c.sheet, err = survey.NewCatalogue(ctx, c.b, survey.FactsFrom(c.b, c.r)); err != nil {
			c.sheet = &survey.Catalogue{}
		}
	}
	return c.sheet.WallNumbers(wall)
}

// slips are usual mistakes with a number.
var slips = map[string]i18n.Text{
	solve.Digits:  i18n.M("two digits swapped"),
	solve.Metre:   i18n.M("a metre or the first digit wrong"),
	solve.Decimal: i18n.M("ten centimetres off"),
	solve.Unit:    i18n.M("another unit"),
}

func (c *checker) walls() {
	for _, x := range c.r.Thickness {
		measured, other, rule := plane.R1(x.Measured), plane.R1(x.Other), "wall_thickness_deviation"
		format := "was measured %s mm thick at one place, at corner %s only the drawing says something: %s mm. Measure there too"
		if x.Told {
			rule = "wall_thickness_not_as_told"
			format = "was measured %s mm thick at one place, for corner %s somebody only stated %s mm. Measure there too"
		}
		f := newFinding(rule, append([]string{x.Wall, x.Point}, x.Observations...), number(measured), number(other))
		if p := c.b.Point(x.Point); p != nil && p.Label != nil && *p.Label != "" {
			f.say(i18n.M(format, number(measured), *p.Label, number(other)))
		}
		c.add(f.with(plane.R1(measured-other), "mm"))
	}
	for _, w := range c.g.Walls {
		if total, bad := w.Contradicts(); bad {
			c.add(newFinding("layers_thickness_mismatch", []string{w.ID},
				number(total), number(w.Thickness.Min), number(w.Thickness.Max)).with(total, "mm"))
		}
		for _, face := range w.Faces {
			if lean := face.Lean.Value; lean != nil && math.Abs(*lean) > 10 {
				side := w.Storey
				if face.Room != nil {
					side = *face.Room
				}
				c.measured("wall_out_of_plumb", *lean, "mm/m", w.ID, side)
			}
		}
	}
}

func (c *checker) eachRoom() {
	for _, r := range c.g.Rooms {
		worst, turn := c.corners(r)
		// without a measured diagonal the angles come from the plan: a blocked room is not a crooked house
		if worst > 2 && !c.diagonalBlocked(r) {
			c.measured("angle_not_right", plane.R1(worst), "degrees", r.ID)
		}
		if turn < 0 {
			c.add(newFinding("ring_clockwise", []string{r.ID}))
		}
		for part, s := range map[string]*geometry.Surface{"floor": r.Floor, "ceiling": r.Ceiling} {
			if s.Slope != nil && s.Slope.PerMetre > 5 {
				c.measured("surface_not_level", s.Slope.PerMetre, "mm/m", r.ID, part)
			}
		}
		if !r.Determined {
			c.add(newFinding("undetermined", []string{r.ID}))
		}
	}
}

// corners returns the largest deviation from a right angle, where the corner is meant to have one, and the sum of
// all turns in degrees, which is negative for a clockwise ring.
func (c *checker) corners(r *geometry.Room) (worst, turn float64) {
	var pts []geometry.Point2
	for i, id := range r.Points {
		if len(c.b.Point(id).On) == 0 {
			pts = append(pts, r.Polygon[i])
		}
	}
	for i, here := range pts {
		v, w := pts[(i+len(pts)-1)%len(pts)].Sub(here), pts[(i+1)%len(pts)].Sub(here)
		angle := math.Mod(math.Atan2(w.Cross(v), w.Dot(v))*180/math.Pi+360, 360)
		turn += 180 - angle
		if off := min(math.Abs(angle-90), math.Abs(angle-270)); off < 30 {
			worst = max(worst, off)
		}
	}
	return worst, turn
}

func (c *checker) diagonalBlocked(r *geometry.Room) bool {
	ring := slices.DeleteFunc(slices.Clone(r.Points), func(p string) bool { return len(c.b.Point(p).On) > 0 })
	isDiagonal := func(p, q string) bool {
		i, k := slices.Index(ring, p), slices.Index(ring, q)
		if i < 0 || k < 0 {
			return false
		}
		apart := max(i, k) - min(i, k)
		return apart >= 2 && apart != len(ring)-1
	}
	blocked := false
	for _, o := range c.b.Observations {
		switch o.Kind {
		case observation.Distance:
			if isDiagonal(o.From, o.To) {
				return false
			}
		case observation.Skip, observation.Note:
			if label := strings.Split(o.Label, "|"); len(label) == 3 && isDiagonal(label[1], label[2]) {
				blocked = true
			}
		}
	}
	return blocked
}

func (c *checker) openings() {
	for _, o := range c.g.Openings {
		c.aboveCeiling(o)
		if o.Rooms[0] == nil || o.Rooms[1] == nil || o.Type == "core:window" {
			continue
		}
		inside, outside := c.rooms[*o.Rooms[0]], c.rooms[*o.Rooms[1]]
		if inside == nil || outside == nil || len(inside.Floor.Facets) == 0 || len(outside.Floor.Facets) == 0 {
			continue
		}
		if step := c.levelChange(o, inside, outside); math.Abs(step) > 10 {
			c.measured("level_change_between_rooms", plane.R1(step), "mm", *o.Rooms[0], *o.Rooms[1], o.ID)
		}
	}
}

// aboveCeiling finds a wrong height or sill, or an opening of two storeys that was entered in one only.
func (c *checker) aboveCeiling(o *geometry.Opening) {
	if !o.Determined || len(o.Storeys) > 1 || o.State == building.Removed {
		return
	}
	if entered := c.b.Opening(o.ID); entered != nil && len(entered.Continues) > 0 { // it goes on, see opening_goes_on
		return
	}
	for i, id := range o.Rooms {
		if id == nil || c.rooms[*id] == nil {
			continue
		}
		r, quad := c.rooms[*id], [][4]geometry.Point3{o.QuadInside, o.QuadOutside}[i]
		// a room that is open to the storey above has no ceiling to reach above
		if !r.ClearHeight.Determined || r.Floor == nil || len(r.Floor.Facets) == 0 || r.Ceiling == nil || r.Ceiling.Kind == "none" {
			continue
		}
		floor := plane.NewSurface(r.Floor.Facets).Z(plane.Mid(quad[0].Plan(), quad[1].Plan()))
		top := max(quad[2][2], quad[3][2]) - floor - r.ClearHeight.Max // the highest place, so a sloping ceiling is no finding
		var spread float64
		for _, s := range []*float64{r.ClearHeight.Sigma, o.Height.Sigma, o.SillHeight.Sigma} {
			if s != nil {
				spread = math.Hypot(spread, *s)
			}
		}
		if top > max(300, 3*spread) { // glass that ends behind a suspended ceiling is nothing unusual
			c.measured("opening_above_ceiling", plane.R1(top), "mm", o.ID)
			return
		}
	}
}

// slabs of known thickness have to fit between the floor above and the ceiling below.
func (c *checker) slabs() {
	below, given := map[string]string{}, map[string]bool{}
	for i, s := range c.g.Storeys {
		if i > 0 && s.Elevation.Value != nil && c.g.Storeys[i-1].Elevation.Value != nil {
			below[s.ID] = c.g.Storeys[i-1].ID
		}
	}
	for _, o := range c.b.Observations {
		if o.Kind == observation.Dimension && o.Param == "slab_thickness" {
			given[o.Target.ID] = true
		}
	}
	for _, slab := range c.g.Slabs {
		storey, ok := below[slab.Storey]
		if !ok || !given[slab.Storey] && !given[slab.Room] {
			continue
		}
		low := math.Inf(1)
		var bodies []plane.Shape
		for _, s := range slab.Solids {
			if s.Role != "body" {
				continue
			}
			bodies = append(bodies, plane.Polygon(plane.PlanRing(s.Bottom)))
			for _, p := range s.Bottom {
				low = min(low, p[2])
			}
		}
		c.At(slab.ID)
		shape, highest := c.Union(bodies...), math.Inf(-1)
		for _, r := range c.g.Rooms {
			if r.Storey != storey || len(r.Ceiling.Facets) == 0 {
				continue
			}
			room := plane.Polygon(r.Polygon)
			if !room.Near(shape, 0) || c.Intersection(room, shape).Area() <= 1e4 {
				continue
			}
			for _, f := range r.Ceiling.Facets {
				for _, p := range f {
					highest = max(highest, p[2])
				}
			}
		}
		if depth := highest - low; len(bodies) > 0 && depth > rounding {
			c.measured("slab_below_ceiling", plane.R1(depth), "mm", slab.ID)
		}
	}
}

// confirm marks anomalies that a person has confirmed, and reopens them when the value has moved since.
func (c *checker) confirm() {
	known := map[string]building.Finding{}
	for _, f := range c.b.Findings {
		if f.Status == string(Confirmed) {
			known[about(f.Rule, f.Objects)] = f
		}
	}
	for i := range c.found {
		f := &c.found[i]
		match, ok := known[about(f.Rule, f.Objects)]
		if !ok || f.Class != Anomaly || match.Confirmation == nil {
			continue
		}
		if match.Derived == nil || f.Value == nil ||
			math.Abs(*f.Value-match.Derived.Value) <= match.Confirmation.ValidWithin {
			f.Status = Confirmed
		} else {
			f.say(i18n.M("%s (confirmed for %s, reopened)", f.text, number(match.Derived.Value)))
		}
	}
}
