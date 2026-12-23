package program

import (
	"bytes"
	"fmt"
	"regexp"
	"testing"
)

// Fill writes values into the fields of a measuring sheet the way a viewer does: as an incremental update.
func Fill(t testing.TB, sheet []byte, values map[string]string) []byte {
	t.Helper()
	update := bytes.Clone(sheet)
	for name, value := range values {
		object := regexp.MustCompile(`(?m)^(\d+) 0 obj\n(<</Type /Annot [^\n]*/T \(` + regexp.QuoteMeta(name) + `\)[^\n]*)>>$`)
		found := object.FindSubmatch(sheet)
		if found == nil {
			t.Fatalf("no field %s", name)
		}
		update = fmt.Appendf(update, "\n%s 0 obj\n%s /V (%s)>>\nendobj\n", found[1], found[2], value)
	}
	return update
}
