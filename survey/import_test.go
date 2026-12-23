package survey_test

import (
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/survey"
)

func TestCheckDate(t *testing.T) {
	now := time.Now().UTC()
	for _, day := range []string{"2026-12-23", "2024-02-29", now.Format(time.DateOnly), now.AddDate(0, 0, 1).Format(time.DateOnly)} {
		if err := survey.CheckDate(day); err != nil {
			t.Errorf("%s: %v", day, err)
		}
	}
	for _, day := range []string{"", "2026-02-30", "2026-13-01", "9999-99-99", "2999-01-01", "26-12-23", "2026-12-23/x", now.AddDate(0, 0, 3).Format(time.DateOnly)} {
		if err := survey.CheckDate(day); fault.CodeOf(err) != fault.Usage {
			t.Errorf("%q: %v", day, err)
		}
	}
}
