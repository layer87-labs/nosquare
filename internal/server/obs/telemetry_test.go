package obs

import (
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// collector writes down what arrives, and can be slow on purpose.
type collector struct {
	*httptest.Server
	mu      sync.Mutex
	got     map[string]string // bodies by path
	headers http.Header
}

func newCollector(answer func()) *collector {
	c := &collector{got: map[string]string{}}
	c.Server = httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		c.mu.Lock()
		c.got[r.URL.Path] += string(body)
		c.headers = r.Header
		c.mu.Unlock()
		answer()
	}))
	return c
}

func TestTelemetryArrives(t *testing.T) {
	c := newCollector(func() {})
	defer c.Close()
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", c.URL)
	t.Setenv("OTEL_EXPORTER_OTLP_HEADERS", "authorization=Bearer%20abc")
	t.Setenv("OTEL_SERVICE_NAME", "houses")
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "deployment.environment.name=test")
	telemetry, err := Start(t.Context(), os.Getenv, NewLogger(io.Discard), "1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	telemetry.Meter.Counter("mails", "mail", "Mails.", "kind").Inc(t.Context(), "sign_in")
	ctx, span := telemetry.Tracer.Start(t.Context(), "GET /buildings/{id}")
	_, end := Step(ctx, "transaction")
	end()
	span.End()
	telemetry.Stop()
	for path, wants := range map[string][]string{
		"/v1/metrics": {"nosquare.mails", "sign_in", "go.memory.used", "houses", "1.2.3", "service.instance.id", "deployment.environment.name"},
		"/v1/traces":  {"GET /buildings/{id}", "transaction", "houses", string(must(hex.DecodeString(Trace(ctx))))},
	} {
		for _, want := range wants {
			if !strings.Contains(c.got[path], want) {
				t.Errorf("%s: %q has not arrived", path, want)
			}
		}
		if host, _ := os.Hostname(); host != "" && strings.Contains(c.got[path], host) {
			t.Errorf("%s names the machine", path)
		}
	}
	if got := c.headers.Get("Authorization"); got != "Bearer abc" {
		t.Errorf("header: %q", got)
	}
}

// Whatever happens to the collector, nobody waits for it: not a request, and the end of the server only for a moment.
func TestNobodyWaitsForTheCollector(t *testing.T) {
	defer func(before time.Duration) { goodbye = before }(goodbye)
	goodbye = 300 * time.Millisecond
	forever := make(chan struct{})
	hanging := newCollector(func() { <-forever })
	defer hanging.Close()
	defer close(forever)
	for _, endpoint := range []string{hanging.URL, "http://127.0.0.1:1"} {
		for _, protocol := range []string{"http/protobuf", "grpc"} {
			// the libraries read the environment themselves
			t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", endpoint)
			t.Setenv("OTEL_EXPORTER_OTLP_PROTOCOL", protocol)
			telemetry, err := Start(t.Context(), os.Getenv, NewLogger(io.Discard), "")
			if err != nil {
				t.Fatal(err)
			}
			counter := telemetry.Meter.Counter("mails", "mail", "Mails.")
			begin := time.Now()
			for range 20_000 { // many times what fits into the queue
				ctx, span := telemetry.Tracer.Start(t.Context(), "GET /")
				counter.Inc(ctx)
				span.End()
			}
			if took := time.Since(begin); took > 2*time.Second {
				t.Errorf("%s %s: 20000 requests waited %v", endpoint, protocol, took)
			}
			begin = time.Now()
			telemetry.Stop()
			if took := time.Since(begin); took > goodbye+time.Second {
				t.Errorf("%s %s: the end took %v", endpoint, protocol, took)
			}
		}
	}
}

func TestWithoutACollector(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"nothing set":  {},
		"switched off": {"OTEL_SDK_DISABLED": "true", "OTEL_EXPORTER_OTLP_ENDPOINT": "http://collector:4318"},
		"no exporter":  {"OTEL_TRACES_EXPORTER": "none", "OTEL_METRICS_EXPORTER": "none", "OTEL_EXPORTER_OTLP_ENDPOINT": "http://collector:4318"},
	} {
		telemetry, err := Start(t.Context(), func(key string) string { return env[key] }, NewLogger(io.Discard), "")
		if err != nil {
			t.Fatal(err)
		}
		telemetry.Meter.Counter("mails", "mail", "Mails.").Inc(t.Context())
		ctx, span := telemetry.Tracer.Start(t.Context(), "GET /")
		if len(telemetry.stop) != 0 || telemetry.Meter.Meter != nil || span.IsRecording() {
			t.Errorf("%s: something is recorded", name)
		}
		if len(Trace(ctx)) != 32 {
			t.Errorf("%s: trace id %q", name, Trace(ctx))
		}
		telemetry.Stop()
	}
}

func TestSettingsThatAreWrong(t *testing.T) {
	for name, value := range map[string]string{
		"OTEL_EXPORTER_OTLP_ENDPOINT":         "collector:4318",
		"OTEL_EXPORTER_OTLP_TRACES_ENDPOINT":  "https://",
		"OTEL_EXPORTER_OTLP_PROTOCOL":         "http/json",
		"OTEL_TRACES_SAMPLER":                 "sometimes",
		"OTEL_EXPORTER_OTLP_METRICS_ENDPOINT": "https://me:hunter2@collector",
		"OTEL_EXPORTER_OTLP_HEADERS":          "Bearer hunter2",
		"OTEL_EXPORTER_OTLP_METRICS_HEADERS":  "authorization=100%hunter2",
	} {
		env := map[string]string{"OTEL_EXPORTER_OTLP_ENDPOINT": "http://collector:4318"}
		env[name] = value
		if _, err := Start(t.Context(), func(key string) string { return env[key] }, NewLogger(io.Discard), ""); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s=%s: %v", name, value, err)
		} else if strings.Contains(err.Error(), "hunter2") {
			t.Errorf("the message has the password: %v", err)
		}
	}
}
