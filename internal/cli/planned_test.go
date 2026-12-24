package cli

import (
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
