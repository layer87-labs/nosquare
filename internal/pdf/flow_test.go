package pdf

import (
	"strings"
	"testing"
	"time"
)

// A pasted word of many thousand letters is cut in linear time.
func TestWrapLongWord(t *testing.T) {
	f, err := NewFlow()
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	var lines []string
	for range 40 {
		lines = f.Wrap(strings.Repeat("i", 4000), Regular, 500)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("40 words of 4000 letters took %v", took)
	}
	if strings.Join(lines, "") != strings.Repeat("i", 4000) || len(lines) < 2 || f.Doc.TextWidth(lines[0], Regular, Size) > 500 {
		t.Errorf("%d lines", len(lines))
	}
}
