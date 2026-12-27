package record

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
)

func join(lines []string) string { return strings.Join(lines, "\n") + "\n" }

func TestGoodSamplesAreAccepted(t *testing.T) {
	for _, f := range []File{MinusFile, ObservationFile, MetricsFile} {
		_, lines, err := read(strings.NewReader(join(goodLines(f))), "good", f)
		if err != nil {
			t.Fatalf("file %d: %v", f, err)
		}
		if want := len(goodLines(f)) - 2; len(lines) != want {
			t.Errorf("file %d: %d lines, want %d", f, len(lines), want)
		}
	}
}

// Each case is a good file with one edit: old is replaced by new on one line (counted from 1).
var broken = []struct {
	rule     string
	file     File
	line     int
	old, new string
	want     string
}{
	{"unknown field", MinusFile, 2, `"t":5`, `"t":5,"x":1`, `unknown field "x"`},
	{"field in the wrong case", MinusFile, 2, `"t":5`, `"t":5,"T":6`, `unknown field "T"`},
	{"field twice", MinusFile, 2, `"t":5`, `"t":5,"t":6`, `field "t" twice`},
	{"unknown field in an event", MinusFile, 4, `"key":"/k"`, `"key":"/k","x":1`, `unknown field "x"`},
	{"unknown field in an object", ObservationFile, 3, `"marks":[]}`, `"marks":[],"x":1}`, `unknown field "x"`},
	{"unknown kind", MinusFile, 2, `"open"`, `"opened"`, `unknown kind "opened"`},
	{"kind of another file", MetricsFile, 2, metMetric, obsRestart, `does not belong`},
	{"no kind", MinusFile, 2, `"kind":"open",`, ``, `missing field "kind"`},
	{"missing field", MinusFile, 2, `,"t":5`, ``, `missing field "t"`},
	{"null field", ObservationFile, 2, `"ok":true`, `"ok":null`, `missing field "ok"`},
	{"missing field in an event", MinusFile, 4, `,"revision":4,"created":0}`, `,"created":0}`, `missing field "revision"`},
	{"missing field in an object", ObservationFile, 3, `,"version":"10","marks"`, `,"marks"`, `missing field "version"`},
	{"half a watch response", MinusFile, 4, `,"events_out":[]`, ``, `watch response`},
	{"half a flag setting", MinusFile, 1, `,"late_us":0`, ``, `flag, target and late_us`},
	{"log without the flag", MinusFile, 1, logRun, obsRun, `flag, target and late_us`},
	{"observation with a flag", ObservationFile, 1, obsRun, logRun, `flag, target and late_us`},
	{"no run line first", MinusFile, 1, logRun, logOpen, `first line must be "run"`},
	{"second run line", ObservationFile, 2, obsWrite, obsRun, `does not belong`},
	{"wrong count", MinusFile, 6, `"lines":5`, `"lines":4`, `says 4 lines came before it, not 5`},
	{"not JSON", MinusFile, 2, `"t":5}`, `"t":5`, `unexpected`},
	{"two objects on a line", MinusFile, 2, `"t":5}`, `"t":5}{}`, `after the object`},
	{"not an object", MinusFile, 2, logOpen, `[1]`, `not an object`},
	{"empty line", MinusFile, 2, logOpen, ``, `not an object`},
	{"not UTF-8", MinusFile, 2, `Watch/Watch`, "Watch/\xff", `UTF-8`},
	{"wrong type", MinusFile, 2, `"t":5`, `"t":"5"`, `cannot unmarshal`},
	{"null optional name", ObservationFile, 4, `"how":"list"`, `"how":"list","name":null`, `field "name" is null`},
	{"null optional list", ObservationFile, 6, `"version":"11"`, `"version":"11","objects":null`, `field "objects" is null`},
	{"commit empty", MinusFile, 1, `"abc"`, `""`, `commit is empty`},
	{"run ID empty", MinusFile, 1, `"r1"`, `""`, `run is empty`},
	{"part", MinusFile, 1, `"part":"A"`, `"part":"C"`, `part "C"`},
	{"flag", MinusFile, 1, `"skip-change"`, `"skip"`, `flag "skip"`},
	{"negative delay", MinusFile, 1, `"late_us":0`, `"late_us":-1`, `late_us`},
	{"stream 0", MinusFile, 2, `"stream":1`, `"stream":0`, `stream 0`},
	{"method empty", MinusFile, 2, `"/etcdserverpb.Watch/Watch"`, `""`, `method is empty`},
	{"open time", MinusFile, 2, `"t":5`, `"t":0`, `time t is 0`},
	{"message stream 0", MinusFile, 3, `"stream":1`, `"stream":0`, `stream 0`},
	{"dir", MinusFile, 3, `"dir":"request"`, `"dir":"up"`, `dir "up"`},
	{"pos", MinusFile, 3, `"pos":1`, `"pos":0`, `pos 0`},
	{"t_in", MinusFile, 3, `"t_in":6`, `"t_in":0`, `time t_in is 0`},
	{"sent without a time", MinusFile, 3, `"t_out":7`, `"t_out":0`, `t_out`},
	{"time without sending", MinusFile, 4, `"t_out":0`, `"t_out":9`, `t_out`},
	{"hash_in", MinusFile, 3, `"hash_in":"aa"`, `"hash_in":""`, `hash_in is empty`},
	{"did", MinusFile, 4, `"did":"hid"`, `"did":"lost"`, `did "lost"`},
	{"event type", MinusFile, 4, `"DELETE","key"`, `"GONE","key"`, `event type "GONE"`},
	{"event key", MinusFile, 4, `"key":"/k"`, `"key":""`, `key is empty`},
	{"close stream 0", MinusFile, 5, `"stream":1`, `"stream":0`, `stream 0`},
	{"status", MinusFile, 5, `"Canceled"`, `"Gone"`, `status "Gone"`},
	{"close time", MinusFile, 5, `"t":9`, `"t":0`, `time t is 0`},
	{"write start", ObservationFile, 2, `"start":1`, `"start":0`, `time start is 0`},
	{"write end", ObservationFile, 2, `"end":2`, `"end":0`, `time end is 0`},
	{"op", ObservationFile, 2, `"create"`, `"patch"`, `op "patch"`},
	{"write name", ObservationFile, 2, `"keep"`, `""`, `name is empty`},
	{"answer start", ObservationFile, 3, `"start":3`, `"start":0`, `time start is 0`},
	{"answer end", ObservationFile, 3, `"end":4`, `"end":0`, `time end is 0`},
	{"round", ObservationFile, 3, `"round":1`, `"round":-1`, `round -1`},
	{"how", ObservationFile, 3, `"how":"get"`, `"how":"head"`, `how "head"`},
	{"get without a name", ObservationFile, 3, `"how":"get","name":"keep"`, `"how":"get"`, `name`},
	{"list with a name", ObservationFile, 4, `"how":"list"`, `"how":"list","name":"keep"`, `name`},
	{"object name", ObservationFile, 3, `{"name":"keep"`, `{"name":""`, `object`},
	{"object version", ObservationFile, 3, `"version":"10","marks"`, `"version":"","marks"`, `object`},
	{"watch time", ObservationFile, 5, `"t":5`, `"t":0`, `time t is 0`},
	{"watch number", ObservationFile, 5, `"watch":1`, `"watch":0`, `watch 0`},
	{"watch type", ObservationFile, 6, `"ADDED"`, `"SYNC"`, `type "SYNC"`},
	{"OPEN without a list", ObservationFile, 5, `,"objects":[]`, ``, `objects`},
	{"change with a list", ObservationFile, 6, `"version":"11"`, `"version":"11","objects":[]`, `objects`},
	{"change without a name", ObservationFile, 6, `"name":"keep"`, `"name":""`, `name is empty`},
	{"empty part", MinusFile, 1, `"part":"A"`, `"part":""`, `part ""`},
	{"time below 0", MinusFile, 2, `"t":5`, `"t":-1`, `time t is 0 or below`},
	{"t_out below 0", MinusFile, 3, `"t_out":7`, `"t_out":-1`, `t_out`},
	{"event type sent on", MinusFile, 4, `"events_out":[]`, `"events_out":[{"type":"GONE","key":"/k","revision":4,"created":2}]`, `event type "GONE"`},
	{"event key sent on", MinusFile, 4, `"events_out":[]`, `"events_out":[{"type":"PUT","key":"","revision":4,"created":2}]`, `key is empty`},
	{"event revision 0", MinusFile, 4, `"revision":4,"created"`, `"revision":0,"created"`, `event revision 0`},
	{"header revision below 0", MinusFile, 4, `"revision":4,"events_in"`, `"revision":-5,"events_in"`, `revision -5`},
	{"request with watch fields", MinusFile, 3, `"did":""`, `"did":"","watch":0,"revision":4,"events_in":[],"events_out":[]`, `only a response`},
	{"lone high surrogate", MinusFile, 4, `"key":"/k"`, `"key":"/k\ud800"`, `surrogate`},
	{"lone low surrogate", MinusFile, 4, `"key":"/k"`, `"key":"\udc00/k"`, `surrogate`},
	{"high surrogate before a letter", MinusFile, 4, `"key":"/k"`, `"key":"\ud800\u0041"`, `surrogate`},
	{"object in an OPEN", ObservationFile, 5, `"objects":[]`, `"objects":[{"name":"keep","version":"","marks":[]}]`, `object`},
	{"MODIFIED without a name", ObservationFile, 6, `"ADDED","name":"keep"`, `"MODIFIED","name":""`, `name is empty`},
	{"DELETED without a name", ObservationFile, 6, `"ADDED","name":"keep"`, `"DELETED","name":""`, `name is empty`},
	{"OPEN without a version", ObservationFile, 5, `"version":"10"`, `"version":""`, `version is empty`},
	{"ADDED without a version", ObservationFile, 6, `"version":"11"`, `"version":""`, `version is empty`},
	{"MODIFIED without a version", ObservationFile, 6, `"ADDED","name":"keep","version":"11"`, `"MODIFIED","name":"keep","version":""`, `version is empty`},
	{"DELETED without a version", ObservationFile, 6, `"ADDED","name":"keep","version":"11"`, `"DELETED","name":"keep","version":""`, `version is empty`},
	{"BOOKMARK without a version", ObservationFile, 6, `"ADDED","name":"keep","version":"11"`, `"BOOKMARK","name":"","version":""`, `version is empty`},
	{"restart start", ObservationFile, 7, `"start":7`, `"start":0`, `time start is 0`},
	{"restart ready", ObservationFile, 7, `"ready":8`, `"ready":0`, `time ready is 0`},
	{"metric time", MetricsFile, 2, `"t":1`, `"t":0`, `time t is 0`},
	{"metric name", MetricsFile, 2, `"up"`, `""`, `name is empty`},
	{"metric value", MetricsFile, 2, `"+Inf"`, `"much"`, `value "much"`},
}

// edited is the good file with old replaced by new on one line.
func edited(t testing.TB, f File, line int, old, new string) string {
	t.Helper()
	lines := goodLines(f)
	if !strings.Contains(lines[line-1], old) {
		t.Fatalf("the sample line has no %q to replace", old)
	}
	lines[line-1] = strings.Replace(lines[line-1], old, new, 1)
	return join(lines)
}

func TestBrokenSamplesAreRefused(t *testing.T) {
	for _, c := range broken {
		t.Run(c.rule, func(t *testing.T) {
			refused(t, c.file, edited(t, c.file, c.line, c.old, c.new), c.line, c.want)
		})
	}
}

// Unusual lines that a real run can hold. Refusing one would throw away a good run.
func TestUnusualLinesAreAccepted(t *testing.T) {
	for _, c := range []struct {
		file     File
		line     int
		old, new string
	}{
		// etcd cancels a watch from a compacted revision with header revision 0.
		{MinusFile, 4, `"revision":4,"events_in"`, `"revision":0,"events_in"`},
		{MinusFile, 4, `"key":"/k"`, `"key":"\ud83d\ude00"`}, // both halves of a surrogate pair
		{MinusFile, 4, `"key":"/k"`, `"key":"\\ud800"`},      // a backslash, then letters
		{MinusFile, 5, `"Canceled"`, `"OK"`},
		{MinusFile, 5, `"Canceled"`, `"Unauthenticated"`}, // the last gRPC code
		{ObservationFile, 6, `"ADDED","name":"keep","version":"11"`, `"ERROR","name":"","version":""`},
	} {
		data := edited(t, c.file, c.line, c.old, c.new)
		if _, _, err := read(strings.NewReader(data), "good", c.file); err != nil {
			t.Errorf("%s: %v", c.new, err)
		}
	}
}

// The ways a whole file can be wrong, which one edit of one line cannot show.
func TestBrokenFilesAreRefused(t *testing.T) {
	good := join(goodLines(MetricsFile))
	end := `{"kind":"end","lines":2}` + "\n"
	body := strings.TrimSuffix(good, end)
	refused(t, MetricsFile, "", 1, "no end line")
	refused(t, MetricsFile, body, 3, "no end line")
	refused(t, MetricsFile, good+metMetric+"\n", 4, "after the end line")
	refused(t, MetricsFile, good+end, 4, "after the end line")
	refused(t, MetricsFile, good+"\n", 4, "after the end line")
	refused(t, MetricsFile, strings.TrimSuffix(good, "\n"), 3, "cut off")
	// A line was lost: the end line counts more lines than there are.
	lost := strings.Replace(good, goodLines(MetricsFile)[1]+"\n", "", 1)
	refused(t, MetricsFile, lost, 2, "says 2 lines")
	// The disk fails after some good lines. That is not the end of the file.
	failing := io.MultiReader(strings.NewReader(body), iotest.ErrReader(errors.New("bad disk")))
	refusedFrom(t, MetricsFile, failing, 3, "bad disk")
}

func refused(t *testing.T, f File, data string, line int, want string) {
	t.Helper()
	refusedFrom(t, f, strings.NewReader(data), line, want)
}

func refusedFrom(t *testing.T, f File, r io.Reader, line int, want string) {
	t.Helper()
	run, lines, err := read(r, "some.jsonl", f)
	if err == nil {
		t.Fatalf("accepted, but want %q", want)
	}
	// Half a file must not be usable by mistake.
	if run != (Run{}) || lines != nil {
		t.Errorf("returned %+v %+v with the error", run, lines)
	}
	where := "some.jsonl:" + string(rune('0'+line)) + ":"
	if !strings.Contains(err.Error(), where) || !strings.Contains(err.Error(), want) {
		t.Errorf("error %q, want %q and %q", err, where, want)
	}
}

func TestReadersOpenPlainAndGzippedFiles(t *testing.T) {
	var zipped bytes.Buffer
	z := gzip.NewWriter(&zipped)
	z.Write([]byte(join(goodLines(MinusFile))))
	z.Close()
	dir := t.TempDir()
	put := func(name string, data []byte) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	for _, path := range []string{put("minus.jsonl", []byte(join(goodLines(MinusFile)))), put("minus.jsonl.gz", zipped.Bytes())} {
		log, err := ReadLog(path)
		if err != nil || log.Run.ID != "r1" || len(log.Lines) != 4 || len(log.Messages()) != 2 {
			t.Errorf("%s: %+v, %v", path, log, err)
		}
	}
	o, err := ReadObservation(put("observation.jsonl", []byte(join(goodLines(ObservationFile)))))
	if err != nil || len(o.Lines) != 6 || len(o.Writes()) != 1 || len(o.Answers()) != 2 || len(o.Watches()) != 2 {
		t.Errorf("observation: %+v, %v", o, err)
	}
	m, err := ReadMetrics(put("metrics.jsonl", []byte(join(goodLines(MetricsFile)))))
	if err != nil || len(m.Lines) != 1 || m.Lines[0].Name != "up" {
		t.Errorf("metrics: %+v, %v", m, err)
	}

	// A cut gzip file, a file that is not gzip and a missing file: all name the file.
	cut := put("cut.jsonl.gz", zipped.Bytes()[:zipped.Len()-4])
	for _, path := range []string{cut, put("plain.gz", []byte("x")), filepath.Join(dir, "absent")} {
		if _, err := ReadLog(path); err == nil || !strings.Contains(err.Error(), filepath.Base(path)) {
			t.Errorf("ReadLog(%s) = %v", path, err)
		}
		if _, err := ReadObservation(path); err == nil {
			t.Errorf("ReadObservation(%s) accepted", path)
		}
		if _, err := ReadMetrics(path); err == nil {
			t.Errorf("ReadMetrics(%s) accepted", path)
		}
	}
}
