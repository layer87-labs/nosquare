package web_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/layer87-labs/nosquare/internal/server/obs/obstest"
)

// Every test of this package looks through what would be sent, see obstest. This one makes sure that there is something to
// look through, and that looking finds what it should.
func TestWhatACollectorLearns(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	id, _ := ada.create("Lake-house")
	ada.get("/buildings/" + id + "?note=secret-question")
	ada.get("/nobody/" + id)
	ai := ada.connect(true, id)
	if _, err := ai.CallTool(t.Context(), &mcp.CallToolParams{Name: "list_buildings", Arguments: map[string]any{}}); err != nil {
		t.Fatal(err)
	}
	i.settled()

	spans, metrics := strings.Join(i.seen.Spans(), "\n"), i.metrics()
	for _, want := range []string{
		`GET /buildings/{building}{http.request.method="GET",http.response.status_code="200",http.route="/buildings/{building}",url.scheme="http"}`,
		`transaction{db.system.name="postgresql"}`, `compute`, `wait for a worker`, `nosquare.tool="list_buildings"`,
	} {
		if !strings.Contains(spans, want) {
			t.Errorf("no span with %s", want)
		}
	}
	for _, want := range []string{
		`http.server.request.duration{http.request.method="GET",http.response.status_code="200",http.route="/buildings/{building}",url.scheme="http"} `,
		`nosquare.mails{kind="sign_in",result="sent"} `, `nosquare.sign_ins{result="ok",way="link"} `, `nosquare.derive.runs{result="ok"} `, `nosquare.derive.duration `,
		`nosquare.derive.running 0`, `nosquare.derive.workers 2`, `nosquare.tool_calls{result="ok",tool="list_buildings"} 1`,
	} {
		if !strings.Contains(metrics, "\n"+want) {
			t.Errorf("no metric %s in %s", want, metrics)
		}
	}
	for _, secret := range []string{"Lake-house", "secret", "ada", id, "127.0.0.1"} {
		if strings.Contains(spans+metrics, secret) {
			t.Errorf("%q would be sent", secret)
		}
	}
	for _, line := range []string{`x{kind="ada@example.org"}`, `x{kind="` + id + `"}`, `x{kind="192.0.2.7"}`, `x{http.route="/a?b"}`, `x{kind="select 1"}`, `x{kind="DELETE FROM accounts"}`,
		`x{kind="` + strings.Repeat("a1", 22) + `"}`, `x{user_agent.original="y"}`} {
		if obstest.Personal(line) == "" {
			t.Errorf("not found: %s", line)
		}
	}
}

// Strangers do not decide about our traces, neither about their ids nor whether they are recorded.
func TestATraceFromOutsideIsNotTakenOver(t *testing.T) {
	i := start(t)
	for _, flags := range []string{"01", "00"} {
		r, _ := http.NewRequest("GET", i.URL+"/sign-in", nil)
		r.Header.Set("Traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-"+flags)
		r.Header.Set("Tracestate", "vendor=value")
		r.Header.Set("Baggage", "who=ada")
		a := i.browser().do(r)
		id := a.Header.Get("X-Trace-Id")
		if a.Status != 200 || len(id) != 32 || id == "4bf92f3577b34da6a3ce929d0e0e4736" {
			t.Fatalf("%d, trace %q", a.Status, id)
		}
		var found bool
		for _, span := range i.seen.Finished() {
			if span.SpanContext.TraceID().String() != id {
				continue
			}
			if span.SpanKind == trace.SpanKindServer {
				found = !span.Parent.IsValid() && len(span.Links) == 0 && span.SpanContext.TraceState().Len() == 0
			} else if !span.Parent.IsValid() {
				t.Errorf("%s has no parent", span.Name)
			}
		}
		if !found {
			t.Errorf("no root span with the id of the answer")
		}
	}
}

func TestAnErrorOfTheServerMarksItsSpan(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	i.Store.Close()
	if a := ada.get("/buildings"); a.Status < 500 {
		t.Fatalf("status %d", a.Status)
	}
	spans := i.seen.Finished()
	n := slices.IndexFunc(spans, func(s tracetest.SpanStub) bool { return s.Status.Code == codes.Error })
	if n < 0 || spans[n].Status.Description != "" || !slices.ContainsFunc(spans[n].Attributes, func(a attribute.KeyValue) bool { return a.Key == "error.type" }) {
		t.Errorf("no span with an error, or it tells more than the status")
	}
}
