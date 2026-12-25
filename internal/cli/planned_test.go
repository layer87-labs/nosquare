package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A place one level too deep was left out without a word, and the line ended up in the corner of the plot.
func TestPlanWithAFieldNobodyKnowsIsRefused(t *testing.T) {
	house := filepath.Join(t.TempDir(), "house")
	if err := os.CopyFS(house, os.DirFS("../../examples/detached-house")); err != nil {
		t.Fatal(err)
	}
	const line = `{line: {type: "elec:cable", from: {type: "elec:socket", %s}, to: {type: "elec:socket", storey: s-ground, x: 2000, y: 1000, height: 300}}}`
	plan := func(from string) string { return strings.Replace(line, "%s", from, 1) }
	if code, _, stderr := runMain(t, plan("place: {storey: s-ground, x: 1000, y: 1000, height: 300}"), "planned", "apply", "-", house); code == 0 || !strings.Contains(stderr, "place") {
		t.Errorf("%d %s", code, stderr)
	}
	if code, _, stderr := runMain(t, plan("storey: s-ground, x: 1000, y: 1000, height: 300"), "planned", "apply", "-", house); code != 0 {
		t.Fatalf("%d %s", code, stderr)
	}
	if code, stdout, stderr := runMain(t, "", "planned", "list", house); code != 0 || !strings.Contains(stdout, "1.00 m") {
		t.Errorf("%d %s %s", code, stdout, stderr)
	}
}

// A program reads the JSON, so what a change costs stands there too.
func TestPlanSaysInJSONWhichFieldLosesPanels(t *testing.T) {
	house := filepath.Join(t.TempDir(), "house")
	if err := os.CopyFS(house, os.DirFS("../../examples/detached-house")); err != nil {
		t.Fatal(err)
	}
	var stdout string
	for _, change := range []string{
		`{panels: {id: e-solar-1, take_away: [[1, 9], [2, 9], [3, 9]]}}`,
		`{panels: {roof: e-roof, plane: south, width: 500, length: 500}}`,
		`{panels: {id: e-solar-1, put_back: [[1, 9], [2, 9], [3, 9]]}}`,
	} {
		if strings.Contains(stdout, "losses") {
			t.Errorf("nothing was lost: %s", stdout)
		}
		code, out, stderr := runMain(t, change, "planned", "apply", "-json", "-", house)
		if code != 0 {
			t.Fatalf("%d %s", code, stderr)
		}
		stdout = out
	}
	var answer struct {
		Created []string
		Losses  []struct {
			ID            string
			Before, After int
		}
	}
	if err := json.Unmarshal([]byte(stdout), &answer); err != nil {
		t.Fatal(err)
	}
	if len(answer.Created) != 1 || len(answer.Losses) != 1 || answer.Losses[0].ID == "e-solar-1" || answer.Losses[0].Before == 0 || answer.Losses[0].After >= answer.Losses[0].Before {
		t.Errorf("%s", stdout)
	}
}
