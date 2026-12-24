// Package obstest keeps what the server would send to a collector, and looks through it: whatever a test does, nothing about
// a person or a building may be in it.
package obstest

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/layer87-labs/nosquare/internal/server/obs"
)

// Collector takes the place of a real one.
type Collector struct {
	Meter  obs.Meter
	Tracer trace.Tracer
	reader *metric.ManualReader
	spans  *tracetest.InMemoryExporter
}

// New checks at the end of the test what has come together.
func New(t testing.TB) *Collector {
	c := &Collector{reader: metric.NewManualReader(), spans: tracetest.NewInMemoryExporter()}
	c.Meter = obs.Meter{Meter: metric.NewMeterProvider(metric.WithReader(c.reader)).Meter("test")}
	c.Tracer = sdktrace.NewTracerProvider(sdktrace.WithSampler(sdktrace.AlwaysSample()), sdktrace.WithSyncer(c.spans)).Tracer("test")
	t.Cleanup(func() {
		for _, line := range slices.Concat(strings.Split(c.Metrics(), "\n"), c.Spans()) {
			if found := Personal(line); found != "" {
				t.Errorf("%s would be sent to the collector: %s", found, line)
			}
		}
	})
	return c
}

// allowed are the attributes there are. A new one belongs here only when its values come from a fixed set.
var allowed = []string{"http.request.method", "http.response.status_code", "http.route", "url.scheme", "error.type", "db.system.name",
	"db.client.connection.pool.name", "db.client.connection.state", "nosquare.code", "nosquare.tool", "kind", "result", "way", "tool",
	"status", "days"}

var personal = map[string]*regexp.Regexp{
	"an address":        regexp.MustCompile(`@|example\.(org|com|net)`),
	"an id":             regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-`),
	"a token or a hash": regexp.MustCompile(`[0-9A-Za-z_-]{40,}`),
	"a network":         regexp.MustCompile(`\d+\.\d+\.\d+\.\d+|::`),
	"a query":           regexp.MustCompile(`\?|(?i)\b(select|insert into|update \w+ set|delete from) `),
}

var attributes = regexp.MustCompile(`([\w.]+)="`)

// Personal names what does not belong into a line of Metrics or Spans, or is empty.
func Personal(line string) string {
	for what, pattern := range personal {
		if pattern.MatchString(line) {
			return what
		}
	}
	for _, found := range attributes.FindAllStringSubmatch(line, -1) {
		if !slices.Contains(allowed, found[1]) {
			return "the unknown attribute " + found[1]
		}
	}
	return ""
}

func list(set []attribute.KeyValue) string {
	if len(set) == 0 {
		return ""
	}
	parts := make([]string, len(set))
	for i, a := range set {
		parts[i] = fmt.Sprintf("%s=%q", a.Key, a.Value.String())
	}
	slices.Sort(parts)
	return "{" + strings.Join(parts, ",") + "}"
}

// Metrics has a line for every value: name{attribute="value"} number. Of a histogram it is how often.
func (c *Collector) Metrics() string {
	var all metricdata.ResourceMetrics
	if err := c.reader.Collect(context.Background(), &all); err != nil {
		return err.Error()
	}
	var lines []string
	add := func(name string, set attribute.Set, value any) {
		lines = append(lines, fmt.Sprintf("%s%s %d", name, list(set.ToSlice()), value))
	}
	for _, scope := range all.ScopeMetrics {
		for _, m := range scope.Metrics {
			switch data := m.Data.(type) {
			case metricdata.Sum[int64]:
				for _, p := range data.DataPoints {
					add(m.Name, p.Attributes, p.Value)
				}
			case metricdata.Gauge[int64]:
				for _, p := range data.DataPoints {
					add(m.Name, p.Attributes, p.Value)
				}
			case metricdata.Histogram[float64]:
				for _, p := range data.DataPoints {
					add(m.Name, p.Attributes, p.Count)
				}
			default:
				lines = append(lines, fmt.Sprintf("%s has the unexpected type %T", m.Name, data))
			}
		}
	}
	slices.Sort(lines)
	return "\n" + strings.Join(lines, "\n") + "\n"
}

// Spans has a line for every span that is finished: name{attributes}, its events, links and what it says about an error.
func (c *Collector) Spans() (lines []string) {
	for _, s := range c.spans.GetSpans() {
		line := s.Name + list(s.Attributes) + s.Status.Description
		for _, e := range s.Events {
			line += " event " + e.Name + list(e.Attributes)
		}
		for _, l := range s.Links {
			line += " link " + list(l.Attributes)
		}
		lines = append(lines, line)
	}
	return lines
}

// Finished are the spans themselves.
func (c *Collector) Finished() tracetest.SpanStubs { return c.spans.GetSpans() }
