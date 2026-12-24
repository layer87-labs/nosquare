package obs

import (
	"strings"
	"testing"
)

func TestLoggerWritesOnlyKnownFields(t *testing.T) {
	var out strings.Builder
	log := NewLogger(&out)
	log.InfoContext(WithTrace(t.Context(), "4f2a"), "signed in", "account_id", "a1", "email", "ada@example.org")
	line := out.String()
	if !strings.Contains(line, `"trace_id":"4f2a"`) || !strings.Contains(line, `"account_id":"a1"`) {
		t.Errorf("fields are missing: %s", line)
	}
	if strings.Contains(line, "ada@") {
		t.Errorf("address in the log: %s", line)
	}
}
