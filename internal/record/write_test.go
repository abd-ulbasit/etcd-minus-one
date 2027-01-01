package record

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"
)

var run = Run{ID: "r1", Part: PartB, Commit: "abc", Format: Format2}

func logOfEveryKind() (Run, []Line) {
	first := run
	first.Setting = &Setting{Flag: FlagSkipChange, Target: "DELETE:/k", LateUS: 2}
	events := Events{{Type: EventPut, Key: "/k", Revision: 3, Created: Number{Set: true, N: 3}}}
	return first, []Line{
		Open{Stream: 1, Method: "/m", T: 1},
		Message{Stream: 1, Dir: DirRequest, Pos: 1, TIn: 2, TOut: 3, HashIn: "a", HashOut: "a"},
		Message{Stream: 1, Dir: DirResponse, Pos: 1, TIn: 4, TOut: 5, HashIn: "b", HashOut: "c", Did: DidHeld,
			WatchResponse: &WatchResponse{Watch: -1, Revision: 3, EventsIn: events, EventsOut: Events{}}},
		Close{Stream: 1, Status: "OK", T: 6, Ending: &Ending{TIn: 6, StatusIn: "OK"}},
	}
}

func observationOfEveryKind() (Run, []Line) {
	objects := Objects{{Name: "keep", Version: "1", Marks: []string{"w1"}}}
	return run, []Line{
		Write{Start: 1, End: 2, Op: OpDelete, Name: "ghost", OK: true},
		Answer{Start: 3, End: 4, How: HowGet, Name: "ghost", OK: true, Objects: Objects{}},
		Answer{Start: 3, End: 4, Round: 2, How: HowList, Objects: objects, Error: "no <answer> & more"},
		Watch{T: 5, Watch: 1, Type: TypeOpen, Version: "1", Objects: Objects{}},
		Watch{T: 6, Watch: 2, Type: TypeClosed},
		Restart{Start: 7, Ready: 8},
	}
}

func metricsOfEveryKind() (Run, []Line) {
	return run, []Line{Metric{T: 1, Name: "up", Value: "NaN"}}
}

func write(t testing.TB, f File, first Run, lines []Line) []byte {
	t.Helper()
	var out bytes.Buffer
	w, err := NewWriter(&out, f, first)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range lines {
		if err := w.Add(line); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.End(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

var everyKind = map[File]func() (Run, []Line){
	MinusFile: logOfEveryKind, ObservationFile: observationOfEveryKind, MetricsFile: metricsOfEveryKind,
	ClusterFile: clusterOfEveryKind, AlertsFile: alertsOfEveryKind,
}

func TestWritingAndReadingGivesTheSameBack(t *testing.T) {
	for f, make := range everyKind {
		first, lines := make()
		data := write(t, f, first, lines)
		gotRun, got, err := read(bytes.NewReader(data), "written", f)
		if err != nil {
			t.Fatalf("%v\n%s", err, data)
		}
		if !reflect.DeepEqual(gotRun, first) || !reflect.DeepEqual(got, lines) {
			t.Errorf("read back %+v %+v\nwant %+v %+v", gotRun, got, first, lines)
		}
	}
}

func TestNilListsAreWrittenAsEmpty(t *testing.T) {
	data := write(t, ObservationFile, run, []Line{Answer{Start: 1, End: 2, How: HowList}})
	if !strings.Contains(string(data), `"objects":[]`) {
		t.Errorf("wrote %s", data)
	}
	first, _ := logOfEveryKind()
	data = write(t, MinusFile, first, []Line{Open{Stream: 1, Method: "/m", T: 1}, Message{Stream: 1, Dir: DirResponse, Pos: 1, TIn: 1, HashIn: "a",
		WatchResponse: &WatchResponse{}}})
	if !strings.Contains(string(data), `"events_in":[],"events_out":[]`) {
		t.Errorf("wrote %s", data)
	}
}

// A line the writer cannot write is a hole, so the file must never get its end line.
func TestAfterABadLineThereIsNoEnd(t *testing.T) {
	bad := []Line{
		Restart{Start: 1},
		Open{Stream: 1, Method: "/m", T: 1},
		run,
		Watch{T: 1, Watch: 1, Type: TypeOpen},
		Write{Start: 1, End: 1, Op: OpCreate, Name: "\xff", Mark: "w1"},
		Answer{Start: 1, End: 1, How: HowList, Objects: Objects{{Name: "\xff", Version: "1", Marks: []string{}}}},
		nil,
	}
	for _, line := range bad {
		var out bytes.Buffer
		w, err := NewWriter(&out, ObservationFile, run)
		if err != nil {
			t.Fatal(err)
		}
		before := out.Len()
		if err := w.Add(line); err == nil {
			t.Errorf("Add(%+v) accepted", line)
		}
		if w.Add(Restart{Start: 1, Ready: 2}) == nil || w.End() == nil || out.Len() != before {
			t.Errorf("after %+v the writer went on: %s", line, out.String())
		}
	}
}

func TestNotUTF8IsNotWritten(t *testing.T) {
	logFirst, _ := logOfEveryKind()
	for _, c := range []struct {
		f    File
		line Line
	}{
		{MinusFile, Open{Stream: 1, Method: "\xff", T: 1}},
		{MinusFile, Message{Stream: 1, Dir: DirRequest, Pos: 1, TIn: 1, TOut: 2, HashIn: "a", HashOut: "\xff"}},
		{MinusFile, Message{Stream: 1, Dir: DirResponse, Pos: 1, TIn: 1, HashIn: "a",
			WatchResponse: &WatchResponse{EventsIn: Events{{Type: EventPut, Key: "\xff", Revision: 1, Created: Number{Set: true, N: 1}}}}}},
		{ObservationFile, Write{Start: 1, End: 1, Op: OpCreate, Name: "a", Version: "\xff", Mark: "w1"}},
		{ObservationFile, Answer{Start: 1, End: 1, How: HowGet, Name: "\xff"}},
		{ObservationFile, Watch{T: 1, Watch: 1, Type: TypeError, Name: "\xff"}},
		{ObservationFile, Watch{T: 1, Watch: 1, Type: TypeError, Version: "\xff"}},
		{MetricsFile, Metric{T: 1, Name: "up", Labels: "\xff", Value: "1"}},
	} {
		first := run
		if c.f == MinusFile {
			first = logFirst
		}
		w, err := NewWriter(&bytes.Buffer{}, c.f, first)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.Add(c.line); err == nil || !strings.Contains(err.Error(), "UTF-8") {
			t.Errorf("Add(%+v) = %v", c.line, err)
		}
	}
	logFirst.Target = "\xff"
	if _, err := NewWriter(&bytes.Buffer{}, MinusFile, logFirst); err == nil || !strings.Contains(err.Error(), "UTF-8") {
		t.Errorf("a target that is not UTF-8: %v", err)
	}
}

func TestEndIsTheLastLine(t *testing.T) {
	var out bytes.Buffer
	w, err := NewWriter(&out, MetricsFile, run)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.End(); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out.String(), `{"kind":"end","lines":1}`+"\n") {
		t.Errorf("wrote %s", out.String())
	}
	if w.Add(Metric{T: 1, Name: "up", Value: "1"}) == nil || w.End() == nil {
		t.Error("writing after End was accepted")
	}
}

func TestNewWriterRefusesAWrongRunLine(t *testing.T) {
	logFirst, _ := logOfEveryKind()
	for _, c := range []struct {
		f     File
		first Run
	}{{MinusFile, run}, {ObservationFile, logFirst}, {MetricsFile, Run{ID: "r", Part: PartA, Format: Format2}}, {File(0), run},
		{File(6), run}, {ClusterFile, logFirst}, {AlertsFile, logFirst},
		{ClusterFile, Run{ID: "r", Part: PartA, Commit: "c", Format: Format2}},
		{AlertsFile, Run{ID: "r", Part: PartA, Commit: "c", Format: Format2}}} {
		var out bytes.Buffer
		if _, err := NewWriter(&out, c.f, c.first); err == nil || out.Len() != 0 {
			t.Errorf("NewWriter(%d, %+v): %v, wrote %q", c.f, c.first, err, out.String())
		}
	}
}

type full struct{ left int }

func (f *full) Write(p []byte) (int, error) {
	if f.left == 0 {
		return 0, errors.New("disk full")
	}
	f.left--
	return len(p), nil
}

func TestAFailedWriteStopsTheWriter(t *testing.T) {
	if _, err := NewWriter(&full{}, MetricsFile, run); err == nil {
		t.Error("a failed run line was not reported")
	}
	out := &full{left: 1}
	w, err := NewWriter(out, MetricsFile, run)
	if err != nil {
		t.Fatal(err)
	}
	if w.Add(Metric{T: 1, Name: "up", Value: "1"}) == nil {
		t.Fatal("a failed line was not reported")
	}
	out.left = 5
	if w.End() == nil || out.left != 5 {
		t.Error("an end line was written over a hole")
	}
	w, err = NewWriter(&full{left: 1}, MetricsFile, run)
	if err != nil {
		t.Fatal(err)
	}
	if w.End() == nil {
		t.Error("a failed end line was not reported")
	}
}
