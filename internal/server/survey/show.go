package survey

import (
	"context"
	"runtime"
	"runtime/debug"
	"time"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/show"
)

// ShowArgs say what a picture is to show.
type ShowArgs struct {
	Of      string `json:"of,omitempty" jsonschema:"house (default), storey or room"`
	Storey  string `json:"storey,omitempty" jsonschema:"id, for a storey"`
	Room    string `json:"room,omitempty" jsonschema:"id, for a room"`
	From    string `json:"from,omitempty" jsonschema:"side of the house to look from, a letter as in read_plan; two letters such as AB: the corner between them (default); above"`
	Planned string `json:"planned,omitempty" jsonschema:"with (default) or without what is only planned"`
}

// working ends a context after so much work of this process. Time on the clock would refuse an ordinary house whenever the
// machine is busy; the time of the whole run limits that already.
func working(ctx context.Context, most time.Duration) (context.Context, context.CancelFunc) {
	ctx, stop := context.WithCancel(ctx)
	before := worked()
	go func() {
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if worked()-before > most {
					stop()
					return
				}
			}
		}
	}()
	return ctx, stop
}

// show draws the building as it is stored.
func (j *job) show(ctx context.Context, now *state) (*Result, error) {
	var args ShowArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	if args.Planned != "" && args.Planned != "with" && args.Planned != "without" {
		return nil, fault.New(fault.Usage, "planned", "planned is with or without")
	}
	defer debug.SetGCPercent(debug.SetGCPercent(15)) // a picture leaves little behind, and a large building has filled most of the memory
	runtime.GC()
	drawing, stop := working(ctx, j.Limits.Timeout*3/20) // others wait for the worker
	defer stop()
	picture, seen, err := show.Picture(drawing, now.result.Geometry,
		show.What{Model: now.b, Skipped: now.result.Report.Skipped,
			Of: args.Of, Storey: args.Storey, Room: args.Room, From: args.From, Without: args.Planned == "without", FoundLines: len(now.b.Found)}, j.Input.Tool.Language)
	if err != nil && drawing.Err() != nil && ctx.Err() == nil {
		return nil, fault.New(fault.Limit, "picture", "the picture took too long. Try again later, or look at a storey or a room")
	} else if err != nil {
		return nil, err
	}
	result, err := answered(seen)
	if err != nil {
		return nil, err
	}
	result.Pictures = [][]byte{picture}
	return result, nil
}
