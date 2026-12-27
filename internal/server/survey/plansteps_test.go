package survey

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/planning"
)

func stepsOf(steps ...string) Tool {
	return Tool{Name: ToolPlanning, Language: "en", Via: "ai", Args: []byte(`{"steps":[` + strings.Join(steps, ",") + `]}`)}
}

// Several steps lead to the very files that the same changes make one after the other.
func TestStepsOfAPlanAreLikeSingleChanges(t *testing.T) {
	p := patient()
	files := example(t, "detached-house")
	steps := []string{
		`{"device":{"type":"hvac:heat_pump","x":11300,"y":3600,"height":300},"as":"unit"}`,
		`{"line":{"type":"hvac:pipe","from":{"node":"$unit"},"via":[{"x":11000,"y":3000,"depth":600}],"to":{"type":"hvac:junction","x":11000,"y":1000,"depth":600}},"as":"pipe"}`,
		`{"panels":{"roof":"e-roof","plane":"south","width":800,"length":1200},"as":"south"}`,
		`{"panels":{"id":"$south","name":"Bath","clearance":250}}`,
		`{"shade":{"name":"$unit next door","beside":{"side":"A","start":0,"distance":8000,"width":9000,"depth":9000},"height":8000}}`,
		`{"device":{"type":"net:access_point","storey":"s-ground","x":3000,"y":3000,"height":2300,"power_is":"eirp","radio_source":"$invented","bands":[{"band":"wlan_5","power":20}]},"as":"ap"}`,
		`{"device":{"type":"net:access_point","storey":"s-ground","x":3500,"y":3000,"height":2300,"same_as":"$ap"},"as":"second"}`,
		`{"panels":{"roof":"e-roof","plane":"north","width":1134,"length":1762}}`,
		`{"line":{"id":"$pipe","type":"hvac:pipe","from":{"node":"$unit"},"to":{"type":"hvac:junction","x":11000,"y":1500,"depth":600}}}`,
		`{"device":{"type":"elec:socket","storey":"s-ground","x":3000,"y":3000,"height":300},"as":"socket"}`,
		`{"remove":["$socket"]}`,
		`{"built":["$second"]}`,
	}
	answer, r := asked(t, p, files, stepsOf(steps...))
	expect(t, answer, "needs_confirmation", true)
	names, _ := answer["names"].(map[string]any)
	if len(names) != 6 {
		t.Fatalf("names: %v", names)
	}
	if text := fmt.Sprint(answer["remarks"]); strings.Contains(text, names["socket"].(string)) || !strings.Contains(text, names["unit"].(string)) {
		t.Errorf("remarks: %s", text)
	}
	if fields, _ := pick(answer, "panels.fields").([]any); len(fields) != 2 {
		t.Errorf("fields of panels: %v", fields)
	}

	single := files
	for i, step := range steps {
		var one map[string]any
		if err := json.Unmarshal([]byte(step), &one); err != nil {
			t.Fatal(err)
		}
		delete(one, "as")
		text, _ := json.Marshal(one)
		for name, id := range names {
			text = []byte(strings.ReplaceAll(string(text), `"$`+name+`"`, `"`+id.(string)+`"`))
		}
		_, done := asked(t, p, single, Tool{Name: ToolPlanning, Language: "en", Via: "ai", Args: text})
		if single = done.Files; single == nil {
			t.Fatalf("step %d changes nothing", i+1)
		}
	}
	if !maps.EqualFunc(single, r.Files, func(a, b []byte) bool { return string(a) == string(b) }) {
		for name := range r.Files {
			if string(r.Files[name]) != string(single[name]) {
				t.Errorf("%s:\n%s\n---\n%s", name, r.Files[name], single[name])
			}
		}
	}
	if !strings.Contains(fmt.Sprintf("%s", r.Files), "$unit next door") {
		t.Error("a name that a person has written is changed")
	}
}

func TestAStepThatFailsIsNamed(t *testing.T) {
	p := patient()
	files := example(t, "detached-house")
	good := `{"device":{"type":"elec:socket","storey":"s-ground","x":3000,"y":3000,"height":300},"as":"a"}`
	for want, steps := range map[string][]string{
		"step 2: s-attic-2: there is no such storey":                      {good, `{"device":{"type":"elec:socket","storey":"s-attic-2","x":1,"y":1,"height":300}}`},
		"step 2: $b: no step before this one has this name; there are: a": {good, `{"remove":["$b"]}`, `{"device":{"type":"elec:socket","storey":"s-ground","x":3000,"y":3000,"height":300},"as":"b"}`},
		"step 1: $a: no step before this one has a name":                  {`{"remove":["$a"]}`, good},
		"step 2: as: a name has":                                          {good, good},
		"step 2: as: this step makes nothing":                             {good, `{"remove":["$a"],"as":"gone"}`},
		"step 2: give one of line":                                        {good, `{}`},
		"step 2: panels: no panel fits":                                   {good, `{"panels":{"roof":"e-roof","plane":"north","width":4900,"length":5000}}`, strings.Replace(good, `,"as":"a"`, "", 1)},
		"31 steps; one call takes up to 30":                               make([]string, 31),
	} {
		for i := range steps {
			if steps[i] == "" {
				steps[i] = `{"discard":true}`
			}
		}
		holds(t, refusal(t, p, files, stepsOf(steps...)), want)
	}
}

// The large example has to stay clear of the time of a run even with as many steps as are allowed.
func TestMostStepsInTheLargestExample(t *testing.T) {
	if testing.Short() {
		t.Skip("takes long")
	}
	files, _, err := Unpack(zipped(t, "", example(t, "office")), ArchiveLimits{Bytes: usual().Bytes, Files: usual().Files})
	if err != nil {
		t.Fatal(err)
	}
	var steps []string
	for i := range maxPlanSteps {
		steps = append(steps, fmt.Sprintf(`{"line":{"type":"elec:cable","from":{"type":"elec:junction_box","storey":"s-level-0","x":%[1]d,"y":3000,"height":2400},
			"to":{"type":"elec:socket","storey":"s-level-0","x":%[1]d,"y":3500,"height":300}}}`, 2000+i*200))
	}
	answer, _ := asked(t, patient(), files, stepsOf(steps...))
	expect(t, answer, "difference.observations.added", 2*maxPlanSteps)
}

// Steps that lay panels compute the building again each time. When that gets too long the answer says how many would fit,
// and does not wait for the end of the run.
func TestStepsThatTakeTooLongAreCounted(t *testing.T) {
	files := example(t, "detached-house")
	tool := stepsOf()
	j := &job{Limits: usual(), Input: Input{Files: files, Tool: &tool}}
	now, err := j.open(t.Context(), files)
	if err != nil {
		t.Fatal(err)
	}
	j.Limits.Timeout = time.Millisecond
	field := planning.Panels{Roof: "e-roof", Plane: "north", Width: new(1134.0), Length: new(1762.0)}
	steps := []PlanStep{{Request: planning.Request{Panels: &field}, As: "north"}, {Request: planning.Request{Panels: &planning.Panels{ID: "$north", Name: "North"}}},
		{Request: planning.Request{Panels: &planning.Panels{ID: "$north", Name: "Roof"}}}}
	_, _, _, err = j.planSteps(t.Context(), now, steps)
	if fault.CodeOf(err) != fault.Limit || !strings.Contains(err.Error(), "1 or fewer fit") {
		t.Error(err)
	}
}

// Lines that are drawn again, built or taken out need no geometry, but each reads the building again.
func TestStepsThatReadTheBuildingAreCounted(t *testing.T) {
	files := example(t, "detached-house")
	tool := stepsOf()
	j := &job{Limits: usual(), Input: Input{Files: files, Tool: &tool}}
	now, err := j.open(t.Context(), files)
	if err != nil {
		t.Fatal(err)
	}
	j.Limits.Timeout = time.Millisecond
	steps := []PlanStep{{Request: planning.Request{Remove: []string{"e-solar-1"}}}, {Request: planning.Request{Remove: []string{"e-solar-1"}}}}
	if _, _, _, err = j.planSteps(t.Context(), now, steps); fault.CodeOf(err) != fault.Limit || !strings.Contains(err.Error(), "1 or fewer fit") {
		t.Error(err)
	}
}

func TestNamesInWhatPeopleWrite(t *testing.T) {
	s := PlanStep{Request: planning.Request{Radio: &planning.Radio{Losses: []planning.RadioLoss{{Barrier: "$wall", Source: "$tested"}}}}}
	if err := s.resolve(map[string]string{"wall": "w-1"}); err != nil || s.Radio.Losses[0].Barrier != "w-1" || s.Radio.Losses[0].Source != "$tested" {
		t.Errorf("%v %+v", err, s.Radio)
	}
}
