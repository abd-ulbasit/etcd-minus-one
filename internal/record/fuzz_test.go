package record

import (
	"bytes"
	"reflect"
	"testing"
)

// fuzz checks that a reader never panics and that what it accepts survives a round trip.
func fuzz(f *testing.F, file File) {
	f.Add([]byte(join(goodLines(file))))
	for _, c := range broken {
		if c.file == file {
			f.Add([]byte(edited(f, file, c.line, c.old, c.new)))
		}
	}
	// The samples with every field, and each way one is broken.
	f.Add([]byte(join(fullLines(file))))
	for _, e := range append(brokenCluster(), brokenFields...) {
		if e.file == file {
			f.Add([]byte(editedIn(f, fullLines(file), e.line, e.old, e.new)))
		}
	}
	firstLine, body := everyKind[file]()
	f.Add(write(f, file, firstLine, body))
	f.Fuzz(func(t *testing.T, data []byte) {
		first, lines, err := read(bytes.NewReader(data), "fuzz", file)
		if err != nil {
			return
		}
		again := write(t, file, first, lines)
		firstAgain, linesAgain, err := read(bytes.NewReader(again), "again", file)
		if err != nil {
			t.Fatalf("%v\n%s", err, again)
		}
		if !reflect.DeepEqual(first, firstAgain) || !reflect.DeepEqual(lines, linesAgain) {
			t.Fatalf("changed by a round trip:\n%s\n%s", data, again)
		}
	})
}

func FuzzReadLog(f *testing.F)         { fuzz(f, MinusFile) }
func FuzzReadObservation(f *testing.F) { fuzz(f, ObservationFile) }
func FuzzReadMetrics(f *testing.F)     { fuzz(f, MetricsFile) }
func FuzzReadCluster(f *testing.F)     { fuzz(f, ClusterFile) }
func FuzzReadAlerts(f *testing.F)      { fuzz(f, AlertsFile) }

// The audit log has no writer, so there is no round trip. What is accepted must be whole: every
// event has what a judge needs, and the same bytes cut short by one are refused.
func FuzzReadAudit(f *testing.F) {
	f.Add([]byte(join(auditLines())))
	for _, e := range brokenAudit {
		f.Add([]byte(editedIn(f, auditLines(), e.line, e.old, e.new)))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		events, err := readAudit(bytes.NewReader(data), "fuzz")
		if err != nil {
			return
		}
		if len(events) != bytes.Count(data, []byte("\n")) {
			t.Fatalf("%d events from\n%s", len(events), data)
		}
		for _, e := range events {
			if e.Stage == "" || e.Verb == "" || (e.User == "" && e.Code != 401) || e.Resource == "" || e.URI == "" || e.Start <= 0 || e.End <= 0 || e.Code < 100 {
				t.Fatalf("a hole was accepted: %+v\n%s", e, data)
			}
		}
		if _, err := readAudit(bytes.NewReader(data[:len(data)-1]), "cut"); err == nil {
			t.Fatalf("accepted without its last byte:\n%s", data)
		}
	})
}
