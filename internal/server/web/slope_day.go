package web

import (
	"encoding/json"
	"math"
	"net/http"
	"time"

	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
	"github.com/layer87-labs/nosquare/plot"
)

type slopeDayData struct {
	Building        store.Building
	Area, Day, Mark string
	Steps           bool
	Values          []slopeLine // Text is what was measured, Source when
}

// askDay shows what was measured on the day of the work and asks whether that was before or after it. An answer counts
// only for the values that were shown.
func (s *Server) askDay(w http.ResponseWriter, r *http.Request, c *call, b store.Building, a survey.SlopeArgs) (asked bool, err error) {
	args, err := json.Marshal(survey.SlopeDay{Area: a.Area, Day: a.Day})
	if err != nil {
		return false, err
	}
	result, err := s.Pool.DeriveFrom(r.Context(), c.person.ID, s.work(r.Context(), c, b.ID, b.HeadID, survey.Tool{Name: survey.ToolSlopeDay, Args: args, Language: c.language}, false))
	if err != nil {
		return false, refusalOfGround(err)
	}
	var values plot.DayValues
	if err := json.Unmarshal(result.Answer, &values); err != nil {
		return false, err
	}
	if len(values.Rows) == 0 || a.Measured == plot.BeforeWork+":"+values.Mark || a.Measured == plot.AfterWork+":"+values.Mark {
		return false, nil
	}
	d := slopeDayData{Building: b, Area: a.Area, Day: a.Day, Mark: values.Mark, Steps: r.PostForm.Get("what") == "steps"}
	for _, x := range values.Rows {
		text := decimal(c.language, math.Abs(x.Value)/10) + "\u00a0cm"
		key := map[string]string{"height": "slope.day_height", "depth": "slope.day_depth"}[x.What]
		if key == "" {
			key = "slope.day_cover"
		}
		if x.What == "height" && x.Value < 0 {
			key = "slope.day_higher"
		}
		from := x.From
		if x.Floor {
			from = i18n.T(c.language, "slope.day_floor", "name", from)
		}
		when := plot.TimeText(x.Time)
		if len(when) >= len(time.DateOnly) {
			when = dayText(when[:len(time.DateOnly)], c.language) + when[len(time.DateOnly):]
		}
		if x.Replaced {
			when += ", " + i18n.T(c.language, "slope.day_replaced")
		}
		d.Values = append(d.Values, slopeLine{Name: x.Place, Text: i18n.T(c.language, key, "value", text, "from", from), Source: when})
	}
	s.render(w, c, http.StatusOK, "slopeday", "slope.day_title", d)
	return true, nil
}
