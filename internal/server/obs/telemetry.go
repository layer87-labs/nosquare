package obs

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/go-logr/logr"
	"go.opentelemetry.io/contrib/instrumentation/runtime"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"

	"github.com/layer87-labs/nosquare/internal/server/product"
)

const scope = "github.com/layer87-labs/nosquare"

var goodbye = 5 * time.Second // for what is left when the server stops; a test shortens it

// Telemetry sends metrics and traces to a collector with OTLP. Without a collector nothing is measured or sent, and requests
// have a trace id all the same, for the log.
type Telemetry struct {
	Meter  Meter
	Tracer trace.Tracer
	stop   []func(context.Context) error
}

// Silent makes trace ids and records nothing.
func Silent() trace.Tracer {
	return sdktrace.NewTracerProvider(sdktrace.WithSampler(sdktrace.NeverSample())).Tracer(scope)
}

// Start reads the standard variables OTEL_*. The libraries read most of them themselves, from the environment of the process,
// and take a default for a value they do not know; getenv is for those where that would hide a mistake.
func Start(ctx context.Context, getenv func(string) string, log *slog.Logger, version string) (*Telemetry, error) {
	t := &Telemetry{Tracer: Silent()}
	if strings.EqualFold(getenv("OTEL_SDK_DISABLED"), "true") {
		return t, nil
	}
	traces, err := protocolOf(getenv, "TRACES")
	if err != nil {
		return nil, err
	}
	metrics, err := protocolOf(getenv, "METRICS")
	if err != nil {
		return nil, err
	}
	if traces == "" && metrics == "" {
		return t, nil
	}
	if sampler := getenv("OTEL_TRACES_SAMPLER"); sampler != "" && !slices.Contains([]string{"always_on", "always_off", "traceidratio",
		"parentbased_always_on", "parentbased_always_off", "parentbased_traceidratio"}, sampler) {
		return nil, fmt.Errorf("OTEL_TRACES_SAMPLER: %q is not known", sampler)
	}

	// what goes wrong while sending is worth a line now and then, and nothing else
	var last atomic.Int64
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
		now, before := time.Now().Unix(), last.Load()
		if now-before >= 60 && last.CompareAndSwap(before, now) {
			log.Warn("telemetry was not sent", "code", "W_TELEMETRY", "error", fmt.Sprintf("%.300s", err)) // a collector may answer with much
		}
	}))
	otel.SetLogger(logr.FromSlogHandler(log.Handler()))

	about, err := resource.New(ctx, resource.WithTelemetrySDK(), resource.WithAttributes(attribute.String("service.name", product.Name),
		attribute.String("service.version", version), attribute.String("service.instance.id", instance())), resource.WithFromEnv())
	if err != nil {
		return nil, fmt.Errorf("OTEL_RESOURCE_ATTRIBUTES: %w", err)
	}
	if traces != "" {
		exporter, err := spanExporter(ctx, traces)
		if err != nil {
			return nil, err
		}
		// a full queue drops spans, it never waits
		provider := sdktrace.NewTracerProvider(sdktrace.WithResource(about), sdktrace.WithBatcher(exporter))
		t.Tracer, t.stop = provider.Tracer(scope), append(t.stop, provider.Shutdown)
	}
	if metrics != "" {
		exporter, err := metricExporter(ctx, metrics)
		if err != nil {
			return nil, err
		}
		provider := metric.NewMeterProvider(metric.WithResource(about), metric.WithReader(metric.NewPeriodicReader(exporter)))
		t.Meter, t.stop = Meter{provider.Meter(scope)}, append(t.stop, provider.Shutdown)
		if err := runtime.Start(runtime.WithMeterProvider(provider)); err != nil {
			return nil, err
		}
	}
	return t, nil
}

func spanExporter(ctx context.Context, protocol string) (sdktrace.SpanExporter, error) {
	if protocol == "grpc" {
		return otlptracegrpc.New(ctx)
	}
	return otlptracehttp.New(ctx)
}

func metricExporter(ctx context.Context, protocol string) (metric.Exporter, error) {
	if protocol == "grpc" {
		return otlpmetricgrpc.New(ctx)
	}
	return otlpmetrichttp.New(ctx)
}

// protocolOf is empty when a signal has no collector to go to.
func protocolOf(getenv func(string) string, signal string) (string, error) {
	of := func(what string) (name, value string) { // what is said for one signal counts before what is said for all
		if name = "OTEL_EXPORTER_OTLP_" + signal + "_" + what; getenv(name) == "" {
			name = "OTEL_EXPORTER_OTLP_" + what
		}
		return name, getenv(name)
	}
	name, endpoint := of("ENDPOINT")
	if endpoint == "" || getenv("OTEL_"+signal+"_EXPORTER") == "none" {
		return "", nil
	}
	// the value stays out of the message, it may hold a password
	if u, err := url.Parse(endpoint); err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New(name + " must be an address with http:// or https://")
	} else if u.User != nil {
		return "", errors.New(name + " must not hold a password, it belongs into OTEL_EXPORTER_OTLP_HEADERS")
	}
	if name, headers := of("HEADERS"); headers != "" {
		for pair := range strings.SplitSeq(headers, ",") {
			key, value, ok := strings.Cut(pair, "=")
			if _, err := url.PathUnescape(value); !ok || strings.TrimSpace(key) == "" || err != nil {
				return "", errors.New(name + " must be name=value,name=value with special characters percent-encoded")
			}
		}
	}
	switch name, protocol := of("PROTOCOL"); protocol {
	case "", "http/protobuf":
		return "http/protobuf", nil
	case "grpc":
		return protocol, nil
	default:
		return "", fmt.Errorf("%s: %q is not possible, only http/protobuf and grpc", name, protocol)
	}
}

// instance tells replicas apart, as a random UUID: it says nothing about the machine.
func instance() string {
	var id [16]byte
	rand.Read(id[:]) // never fails
	id[6], id[8] = id[6]&0x0f|0x40, id[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])
}

// Stop sends what is left, for a few seconds at most.
func (t *Telemetry) Stop() {
	ctx, cancel := context.WithTimeout(context.Background(), goodbye)
	defer cancel()
	done := make(chan error, len(t.stop))
	for _, stop := range t.stop {
		go func() { done <- stop(ctx) }()
	}
	for range t.stop {
		select {
		case err := <-done:
			if err != nil {
				otel.Handle(err)
			}
		case <-ctx.Done():
			return
		}
	}
}

// Step begins a span inside the one of the context, and end finishes it. Without one there is nothing to belong to, and nothing
// is recorded. The same rules hold for attributes as for metrics, see Meter. Errors are not attached: their text may quote
// anything.
func Step(ctx context.Context, name string, attributes ...attribute.KeyValue) (inside context.Context, end func()) {
	parent := trace.SpanFromContext(ctx)
	if !parent.IsRecording() {
		return ctx, func() {}
	}
	inside, span := parent.TracerProvider().Tracer(scope).Start(ctx, name, trace.WithAttributes(attributes...))
	return inside, func() { span.End() }
}
