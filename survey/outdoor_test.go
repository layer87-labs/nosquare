package survey_test

import (
	"io"
	"testing"

	"github.com/layer87-labs/nosquare/storage"
	"github.com/layer87-labs/nosquare/survey"
)

func TestOutdoorSheetHasNoTextOnText(t *testing.T) {
	for _, name := range []string{"detached-house", "terraced-house"} {
		store, err := storage.OpenDir("../examples/" + name)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = store.Close() }()
		c, err := survey.Open(t.Context(), store)
		if err != nil {
			t.Fatal(err)
		}
		for _, locale := range []string{"de", "en"} {
			sheet, err := c.PlotSheet(io.Discard, locale, "2026-12-24", true)
			if err != nil || len(sheet.Clashes) > 0 {
				t.Errorf("%s %s: %v %q", name, locale, err, sheet.Clashes)
			}
		}
	}
}
