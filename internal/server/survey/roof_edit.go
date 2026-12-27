package survey

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/fault"
)

// A simple roof in one step for an AI client: what the form of the web page does, with the same refusals. What the model
// has to assume is said with the preview, because the client would else take it for known.

// RoofEdit is what an AI client sends.
type RoofEdit struct {
	Shape   string               `json:"shape" jsonschema:"gable (ridge in the middle), hip (ridge along the longer sides, eaves all around), shed or flat"`
	Heights string               `json:"heights" jsonschema:"where eaves and ridge were taken. inside: from the floor straight up to the slope one sees in the room, at the inner side of the wall. outside: from the floor to the top of the covering at the outer side of the wall, as on most plans. A plan that counts from the ground needs the height of the floor taken off"`
	From    string               `json:"from,omitempty" jsonschema:"storey from whose floor the heights count, one of storeys in read_model part=roof; default: the top one with rooms"`
	Over    string               `json:"over,omitempty" jsonschema:"storey whose outer walls the roof covers; only when read_model part=roof lists covers"`
	Eaves   string               `json:"eaves,omitempty" jsonschema:"letter of the side of the house with the eaves, from sides of read_model part=roof: one of the two of a gable roof, the low side of a shed roof, the side a flat roof falls to (leave it out when nobody knows). A hipped roof needs none"`
	Values  map[string]RoofValue `json:"values" jsonschema:"only what the person has given, each with value and source (survey: measured, plan: read off a plan, assumption: estimated). eaves is needed in any case. mm: eaves, ridge (of a shed roof the high wall), overhang, sides (overhang at the gables or the other sides of a shed roof), thickness. Degrees: pitch (instead of ridge), hip_pitch (short sides of a hipped roof; only one that is as steep on all sides can be entered here). Percent: fall (of a flat roof). Leave out what nobody knows; the answer says what the model then assumes. When a roof is changed, give all values again: one that is missing no longer counts"`
}

const roofRemark = "Say to the person what is not known and where each value comes from. The model replaces no planning; before work on the roof a professional has to check the structure and the measures."

// roofPart is what an AI client has to know before it enters a roof.
func (j *job) roofPart(now *state, over string) (*Result, error) {
	page := j.roofNow(now, over)
	page.Rooms, page.Openings = nil, nil // the storey has them
	page.Cuts, page.Looks = j.roofCuts(now), j.roofLooks(now)
	remark := "sides go around the house; from and to are places in mm on the plan, and the letters are those of the page Roof. " + roofRemark
	switch page.Obstacle {
	case "rooms":
		remark = "a roof lies on walls, and there are none yet: enter the rooms of the top storey first"
	case "apart":
		remark = "the rooms of the top storey are not joined, so nobody can say how large the roof is: join them first"
	case "wings":
		remark = "by its rooms the house is no plain rectangle. When a room is missing, enter it first. A roof over several wings has to be written as points and planes"
	case "height":
		remark = "it is not known how high the top storey lies: enter the room height of the storey below first"
	default:
		if page.Roof != nil && !page.Roof.Simple {
			remark = "this roof did not come from the form, or somebody has measured or moved its corners. It can only be changed as points and planes"
		} else if len(page.Covers) > 0 && page.Over == "" {
			remark = "the storeys differ in size: ask over which of covers the roof lies, then read this part again with its id"
		}
	}
	return answeredWith(struct {
		*RoofPage
		Windows any    `json:"windows,omitempty"` // hides those of the page
		Remark  string `json:"remark"`
	}{RoofPage: page, Remark: remark}, harmlessJSON)
}

func (j *job) editRoof(ctx context.Context, now *state, edit *RoofEdit) (*Result, error) {
	if edit == nil {
		return nil, fault.New(fault.Usage, "roof", "say which shape the roof has and what is known of its measures")
	}
	args := RoofArgs(*edit)
	_, before, _ := j.presentRoof(now.b)
	files, added, err := j.roofed(ctx, now, &args)
	if err != nil {
		return nil, err
	}
	if err := j.Limits.weigh(files); err != nil {
		return nil, err
	}
	after, err := j.replace(ctx, now, files)
	if err != nil {
		return nil, err
	}
	c := Change{NeedsConfirm: !j.Input.Tool.Confirmed, Added: added, Roof: j.roofNow(after, args.Over).Roof}
	c.Remarks = append(roofLost(before, &args), args.assumed()...)
	if c.Roof != nil {
		c.Remarks = append(c.Remarks, c.Roof.doubts()...)
	}
	c.Remarks = append(c.Remarks, roofRemark)
	return j.changedTo(ctx, now, after, c)
}

// roofLost names the values that the roof no longer has, because they are easily left out by mistake.
func roofLost(before *PresentRoof, a *RoofArgs) (list []string) {
	if before == nil || before.Args == nil {
		return nil
	}
	if before.Args.Shape != a.Shape {
		list = append(list, fmt.Sprintf("the %s roof becomes a %s roof", before.Args.Shape, a.Shape))
	}
	for _, name := range RoofValues {
		was, given := before.Args.Values[name]
		if _, still := a.Values[name]; given && (!still || before.Args.Heights != a.Heights && (name == RoofEaves || name == RoofRidge)) {
			text := fmt.Sprintf("%s, %g (%s), no longer counts", name, was.Value, was.Source)
			if slices.Contains(before.Others, name) {
				text += "; somebody has recorded it apart from the form"
			}
			list = append(list, text)
		}
	}
	return list
}

// assumed says what the model takes where nothing was given.
func (a *RoofArgs) assumed() (list []string) {
	for _, name := range roofShapes[a.Shape] {
		if _, given := a.Values[name]; given {
			continue
		}
		switch name {
		case RoofOverhang, RoofSides:
			list = append(list, name+" is not known: the roof ends at the wall in the model")
		case RoofThickness:
			list = append(list, "thickness is not known: unless its layers are recorded, the model takes 200 mm")
		case RoofHipPitch:
			list = append(list, "hip_pitch is not known: the short sides are as steep as the long ones in the model. If they are not, do not store this roof")
		case RoofFall:
			list = append(list, "fall is not known: the roof is level in the model")
		}
	}
	return list
}

// doubts are the notices of the page about the rooms under the roof.
func (r *PresentRoof) doubts() (list []string) {
	if len(r.Sloping) > 0 {
		list = append(list, "the roof cuts into these rooms, and their ceilings follow it: "+strings.Join(r.Sloping, ", ")+". If they have a level ceiling, one of the heights is wrong or counts from another floor")
	}
	for _, x := range r.Lower {
		list = append(list, fmt.Sprintf("%s: the ceiling was measured up to %.0f mm lower than the roof; one of the heights is wrong if it follows the slope there", x.Name, x.By))
	}
	for _, x := range r.Level {
		list = append(list, fmt.Sprintf("%s: the ceiling was measured at %g mm just where the slope is; ask whether it is level there", x.Name, x.Measured))
	}
	return list
}
