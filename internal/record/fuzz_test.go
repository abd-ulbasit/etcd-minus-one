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
