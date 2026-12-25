package web_test

import (
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// One wall of a side has layers that do not add up: the page of the side says so beside the U-value of the others.
func TestASideWhereOnlySomeLayersAddUp(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, path := warm(t, i, ada)
	part := path + "?part=" + url.QueryEscape("wall/A/outside")
	layers := url.Values{"do": {"value"}, "part": {"wall/A/outside"}}
	for _, m := range regexp.MustCompile(`name="material" value="([^"]+)"`).FindAllStringSubmatch(ada.get(part).Body, -1) {
		layers["material"], layers["lambda"] = append(layers["material"], m[1]), append(layers["lambda"], "0.5")
	}
	saved(t, ada, path, layers)
	const reason = "do not add up to the thickness"
	if page := ada.get(part).Body; !strings.Contains(page, "computed from the layers") || strings.Contains(page, reason) {
		t.Fatal("the layers of all walls should add up at first")
	}
	ai := ada.connect(true, house)
	change := map[string]any{"building_id": house, "base_version": at(ai.must("building_status", map[string]any{"building_id": house}), "head_version.id"),
		"observations": []any{map[string]any{"kind": "dimension", "target": "w-parlour-out-1/masonry", "param": "thickness", "value": 700, "sigma": 1, "source": "survey"}}}
	if token := ai.must("add_observations", change)["confirm"]; token != nil {
		change["confirm"] = token
		ai.must("add_observations", change)
	}
	page := ada.get(part).Body
	if !strings.Contains(page, "computed from the layers") || !regexp.MustCompile(`<li>\d+ m²: no U-value from the layers, because they `+reason).MatchString(page) {
		t.Error("the page of the side does not say that one of its walls has no U-value, and why")
	}
}
