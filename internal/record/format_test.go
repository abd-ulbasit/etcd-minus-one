package record

import (
	"strings"
	"testing"
)

// A file that does not name its format could lack every field the judges need, and still be read.
func TestARunLineWithoutFormatIsRefused(t *testing.T) {
	for _, f := range []File{MinusFile, ObservationFile, MetricsFile} {
		data := editedIn(t, fullLines(f), 1, `,"format":2`, ``)
		_, _, err := read(strings.NewReader(data), "some.jsonl", f)
		if err == nil || !strings.Contains(err.Error(), `some.jsonl:1: no "format": want 2`) {
			t.Errorf("file %d: got %v", f, err)
		}
	}
}
