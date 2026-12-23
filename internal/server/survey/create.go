package survey

import (
	"context"
	"fmt"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/draft"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/storage"
)

// How a building begins: empty, with its storeys, and then from a floor plan.

const maxNewStoreys = 12

// CreateArgs describe a new building.
type CreateArgs struct {
	Name     string `json:"name" jsonschema:"what the person calls it, otherwise something neutral such as House; nothing personal from a plan"`
	Language string `json:"language,omitempty" jsonschema:"de or en, for names and labels; default: the language of the person"`
	Storeys  int    `json:"storeys,omitempty" jsonschema:"number of storeys from the ground floor up, 1 to 12; default 1. Their ids are s-ground, s-upper, s-upper-2 and so on"`
	Basement bool   `json:"basement,omitempty" jsonschema:"whether there is a basement, s-basement"`
}

// PlanArgs bring a floor plan.
type PlanArgs struct {
	Plan    string `json:"plan" jsonschema:"the sheet as YAML, see read_model part=guide id=drawings; without names of people, addresses, plot or file numbers"`
	Replace bool   `json:"replace,omitempty" jsonschema:"enter the same revision of a drawing again, only for typing errors"`
}

func storeyNames(language string, upper int) (basement, ground string, above []string) {
	basement, ground = "Basement", "Ground floor"
	if language == "de" {
		basement, ground = "Keller", "Erdgeschoss"
	}
	for n := 1; n <= upper; n++ {
		switch {
		case language == "de" && upper == 1:
			above = append(above, "Obergeschoss")
		case language == "de":
			above = append(above, fmt.Sprintf("%d. Obergeschoss", n))
		case upper == 1:
			above = append(above, "Upper floor")
		default:
			above = append(above, fmt.Sprintf("Upper floor %d", n))
		}
	}
	return basement, ground, above
}

// create makes a building with empty storeys.
func (j *job) create(ctx context.Context) (*Result, error) {
	var args CreateArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	args.Storeys = max(args.Storeys, 1)
	if args.Storeys > maxNewStoreys {
		return nil, fault.New(fault.Usage, "storeys", "give 1 to %d storeys; more can be added later", maxNewStoreys)
	}
	if args.Name == "" {
		return nil, fault.New(fault.Usage, "name", "give the building a name")
	}
	if args.Language != "de" && args.Language != "en" {
		args.Language = j.Input.Tool.Language
	}
	memory := storage.NewMemory(nil)
	if _, err := building.Create(ctx, memory, args.Name, args.Language); err != nil {
		return nil, err
	}
	const main = "model/building.yaml"
	data, err := building.ReadFile(ctx, memory, main, j.Limits.Bytes)
	if err != nil {
		return nil, err
	}
	model, err := canon.ParseYAML(data, main)
	if err != nil {
		return nil, err
	}
	type storey struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	basement, ground, above := storeyNames(args.Language, args.Storeys-1)
	var storeys []storey // from bottom to top
	if args.Basement {
		storeys = append(storeys, storey{"basement", basement})
	}
	storeys = append(storeys, storey{"ground", ground})
	for n, name := range above {
		id := "upper"
		if n > 0 {
			id = fmt.Sprintf("upper-%d", n+1)
		}
		storeys = append(storeys, storey{id, name})
	}
	for i, s := range storeys {
		storeys[i].ID = "s-" + s.ID
		if s.ID == "ground" { // Create has made it
			continue
		}
		empty := []string{}
		file, err := canon.FromValue(map[string]any{"storey": map[string]any{"id": "s-" + s.ID, "outline": empty},
			"points": empty, "rooms": empty, "walls": empty, "openings": empty})
		if err != nil {
			return nil, err
		}
		if err := memory.Write(ctx, "model/storeys/"+s.ID+".yaml", file.YAML()); err != nil {
			return nil, err
		}
	}
	list, err := canon.FromValue(storeys)
	if err != nil {
		return nil, err
	}
	model.Set("storeys", list)
	if err := memory.Write(ctx, main, model.YAML()); err != nil {
		return nil, err
	}
	files, err := j.readBack(ctx, memory)
	if err != nil {
		return nil, err
	}
	b, derived, err := j.derive(ctx, files)
	if err != nil {
		return nil, err
	}
	result, err := j.result(b, derived)
	if err != nil {
		return nil, err
	}
	result.Files = files
	return result, nil
}

// plan makes rooms, walls and openings from the dimension chains of a floor plan.
func (j *job) plan(ctx context.Context, now *state) (*Result, error) {
	var args PlanArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	memory := storage.NewMemory(now.files)
	made, err := draft.Apply(ctx, memory, []byte(args.Plan), "plan", args.Replace)
	if err != nil {
		return nil, err
	}
	files, err := j.readBack(ctx, memory)
	if err != nil {
		return nil, err
	}
	c := Change{NeedsConfirm: !j.Input.Tool.Confirmed}
	for _, remark := range made.Remarks {
		c.Remarks = append(c.Remarks, remark.In(j.Input.Tool.Language))
	}
	return j.changed(ctx, now, files, c)
}
