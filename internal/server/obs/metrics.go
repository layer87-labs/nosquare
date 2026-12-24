package obs

import (
	"context"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"

	"github.com/layer87-labs/nosquare/internal/server/product"
)

// Meter declares what the server counts. Values of attributes come from a fixed set in the code or are routes as they are
// declared, never from a request: no address, name, network, id or path. The zero Meter counts nothing.
type Meter struct{ metric.Meter }

func (m Meter) meter() metric.Meter {
	if m.Meter == nil {
		return noop.NewMeterProvider().Meter("")
	}
	return m.Meter
}

// must is for names that are written in the code: the first test finds a wrong one.
func must[T any](instrument T, err error) T {
	if err != nil {
		panic("obs: " + err.Error())
	}
	return instrument
}

// Counter is a number that only grows.
type Counter struct {
	counter metric.Int64Counter
	keys    []string
}

// Counter declares one; what it counts is a word in the singular, name goes behind the name of the product.
func (m Meter) Counter(name, what, about string, keys ...string) Counter {
	return Counter{must(m.meter().Int64Counter(product.MetricPrefix+name, metric.WithUnit("{"+what+"}"), metric.WithDescription(about))), keys}
}

// Inc adds one. There is a value for each key.
func (c Counter) Inc(ctx context.Context, values ...string) { c.add(ctx, 1, values) }

func (c Counter) add(ctx context.Context, n int64, values []string) {
	if len(values) != len(c.keys) {
		panic("obs: wrong number of values")
	}
	attributes := make([]attribute.KeyValue, len(values))
	for i, v := range values {
		attributes[i] = attribute.String(c.keys[i], v)
	}
	c.counter.Add(ctx, n, metric.WithAttributes(attributes...))
}

// Zero makes a value known before it happens for the first time. Otherwise the step from nothing to 1 is no increase for whoever
// watches, and the first failure goes unseen.
func (c Counter) Zero(values ...string) { c.add(context.Background(), 0, values) }

// Timer is a histogram of durations.
type Timer struct{ histogram metric.Float64Histogram }

// Timer declares one with its full name, because some have a name that everybody uses.
func (m Meter) Timer(name, about string) Timer {
	return Timer{must(m.meter().Float64Histogram(name, metric.WithUnit("s"), metric.WithDescription(about),
		metric.WithExplicitBucketBoundaries(.005, .01, .025, .05, .075, .1, .25, .5, .75, 1, 2.5, 5, 7.5, 10, 20)))}
}

// Observe adds a duration.
func (t Timer) Observe(ctx context.Context, d time.Duration, attributes ...attribute.KeyValue) {
	t.histogram.Record(ctx, d.Seconds(), metric.WithAttributes(attributes...))
}

// Value is one value of a gauge.
type Value struct {
	Now        int64
	Attributes []attribute.KeyValue
}

// Gauge declares values that are read when they are sent. Without a value there is a gap, which is right when it is not known.
func (m Meter) Gauge(name, unit, about string, read func(context.Context) []Value) {
	must(m.meter().Int64ObservableGauge(name, metric.WithUnit(unit), metric.WithDescription(about),
		metric.WithInt64Callback(func(ctx context.Context, o metric.Int64Observer) error {
			for _, v := range read(ctx) {
				o.Observe(v.Now, metric.WithAttributes(v.Attributes...))
			}
			return nil
		})))
}

// Level is a gauge of the product with one value, such as the length of a queue.
func (m Meter) Level(name, unit, about string, read func() int64) {
	m.Gauge(product.MetricPrefix+name, unit, about, func(context.Context) []Value { return []Value{{Now: read()}} })
}
