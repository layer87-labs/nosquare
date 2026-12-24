package web

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/internal/server/obs"
	"github.com/layer87-labs/nosquare/internal/server/obs/obstest"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Its text may quote a building, so a panic that gets out must not end up in the span.
func TestAPanicLeavesNothingInItsSpan(t *testing.T) {
	sent := obstest.New(t)
	s := &Server{Log: obs.NewLogger(io.Discard), Tracer: sent.Tracer, duration: sent.Meter.Timer("http.server.request.duration", "")}
	s.Config.BaseURL = &url.URL{Scheme: "https"}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("the panic did not get out")
			}
		}()
		s.observe(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })).
			ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	}()
	if spans := sent.Finished(); len(spans) != 1 || len(spans[0].Events) != 0 {
		t.Errorf("%d spans, %v", len(spans), sent.Spans())
	}
}

// The SDK runs a tool in a goroutine of its own, where a panic would end the program for everybody.
func TestAPanicInAToolStaysInItsRequest(t *testing.T) {
	var log bytes.Buffer
	m := &client{s: &Server{Log: obs.NewLogger(&log)}, r: httptest.NewRequest("POST", "/mcp", nil), c: &call{origin: store.Origin{TraceID: "0123abcd"}}}
	_, err := m.around(func(context.Context, string, mcp.Request) (mcp.Result, error) { panic("Living room") })(t.Context(), "tools/call", nil)
	if err == nil || !strings.Contains(err.Error(), "E_INTERNAL") || !strings.Contains(err.Error(), "0123abcd") {
		t.Errorf("answer: %v", err)
	}
	if !strings.Contains(log.String(), "stack") || strings.Contains(log.String(), "Living room") {
		t.Errorf("log: %s", log.String())
	}
}
