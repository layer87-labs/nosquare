package cli

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"sync/atomic"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/homeassistant"
)

// home is the Home Assistant beside a building that is shown on this computer.
type home struct {
	ctx      context.Context // of the program: a question outlives the page that asked first, but not Ctrl+C
	client   *homeassistant.Client
	bindings atomic.Pointer[[]building.Binding]
}

func (a *app) home(ctx context.Context, file string, d derived) (*home, error) {
	if len(d.b.Bindings) == 0 {
		return nil, fault.New(fault.Empty, "model/bindings/home-assistant.yaml", "no object is bound to an entity of Home Assistant yet; see docs/live-view.md")
	}
	if file == "" {
		var err error
		if file, err = homeassistant.DefaultFile(); err != nil {
			return nil, err
		}
	}
	settings, err := homeassistant.Load(os.Getenv, file, d.root)
	if err != nil {
		return nil, err
	}
	h := &home{ctx: ctx, client: homeassistant.New(settings)}
	h.bindings.Store(&d.b.Bindings)
	return h, nil
}

// wrap adds the states to the pages of the viewer. The page learns states and the kind of a problem, nothing else.
func (h *home) wrap(next http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", next)
	mux.HandleFunc("GET /states/building.json", func(w http.ResponseWriter, _ *http.Request) {
		var answer struct {
			States  []homeassistant.State `json:"states"`
			Problem homeassistant.Problem `json:"problem,omitempty"`
		}
		answer.States = []homeassistant.State{}
		if found, err := h.client.States(h.ctx, *h.bindings.Load()); err != nil {
			answer.Problem = problemOf(err)
		} else {
			answer.States = found
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(answer) // fails only when the browser has gone away
	})
	return mux
}

func problemOf(err error) homeassistant.Problem {
	var p homeassistant.Problem
	if !errors.As(err, &p) {
		p = homeassistant.Unexpected
	}
	return p
}

func (h *home) explain(a *app, err error) string {
	switch problemOf(err) {
	case homeassistant.Unreachable:
		return a.t("Home Assistant does not answer; the page keeps trying")
	case homeassistant.Refused:
		return a.t("Home Assistant refuses the token; make a new one in your profile there")
	case homeassistant.NotLocal:
		return a.t("The address of Home Assistant is a public one; use https:// for it, or the token could be read on the way")
	}
	return a.t("Home Assistant gives an answer that is not understood; check the address")
}
