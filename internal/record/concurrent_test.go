package record

import (
	"bytes"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// slow holds up its second call, the first line after the run line, until release is closed.
type slow struct {
	calls            atomic.Int32
	entered, release chan struct{}
}

func (s *slow) Write(p []byte) (int, error) {
	if s.calls.Add(1) == 2 {
		close(s.entered)
		<-s.release
	}
	return len(p), nil
}

// While one line is on its way out, no other line and no end line may start. This needs no
// race detector, so "make check" sees a lost lock too. The wait can only miss a mistake on a
// very busy machine. It cannot fail a correct writer.
func TestOneLineAtATime(t *testing.T) {
	out := &slow{entered: make(chan struct{}), release: make(chan struct{})}
	w, err := NewWriter(out, MetricsFile, run)
	if err != nil {
		t.Fatal(err)
	}
	metric := Metric{T: 1, Name: "up", Value: "1"}
	var all sync.WaitGroup
	first := make(chan error, 1)
	all.Go(func() { first <- w.Add(metric) })
	// An Add that returns before release never reached Write. Waiting for entered alone would
	// then hang until the test times out.
	select {
	case <-out.entered:
	case err := <-first:
		t.Fatalf("the first Add did not write: %v", err)
	}
	all.Go(func() { w.Add(metric) })
	all.Go(func() { w.End() })
	time.Sleep(100 * time.Millisecond)
	if calls := out.calls.Load(); calls != 2 {
		t.Errorf("%d calls of Write while the second had not returned", calls)
	}
	close(out.release)
	all.Wait()
}

func TestManyGoroutinesLoseNoLine(t *testing.T) {
	var out bytes.Buffer
	w, err := NewWriter(&out, MetricsFile, run)
	if err != nil {
		t.Fatal(err)
	}
	var all sync.WaitGroup
	for range 8 {
		all.Go(func() {
			for range 200 {
				if err := w.Add(Metric{T: 1, Name: "up", Value: "1"}); err != nil {
					t.Error(err)
				}
			}
		})
	}
	all.Wait()
	if err := w.End(); err != nil {
		t.Fatal(err)
	}
	_, lines, err := read(&out, "written", MetricsFile)
	if err != nil || len(lines) != 8*200 {
		t.Errorf("%d lines: %v", len(lines), err)
	}
}
