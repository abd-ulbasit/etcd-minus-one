package record

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

// Good lines with every field, written by hand: one or more for each row of the table in issue 62.
const (
	fullLogRun = `{"kind":"run","run":"r1","part":"A","commit":"abc","format":2,"flag":"stale-read","target":"UPDATE:/k","late_us":0}`
	fullLogTxn = `{"kind":"open","stream":2,"method":"/etcdserverpb.KV/Txn","t":6}`
	fullLogOwn = `{"kind":"open","stream":3,"method":"/etcdserverpb.KV/Range","t":7,"for":2}`
	logAsked   = `{"kind":"message","stream":2,"dir":"request","pos":1,"t_in":8,"t_out":9,"hash_in":"cc","hash_out":"dd","did":"altered",` +
		`"call_in":{"op":"put","key":"/k","end":"","asked":0,"condition":3,"limit":0},` +
		`"call_out":{"op":"put","key":"/k","end":"","asked":0,"condition":-1,"limit":0}}`
	logAnswer = `{"kind":"message","stream":2,"dir":"response","pos":1,"t_in":10,"t_out":11,"hash_in":"ee","hash_out":"ee","did":"",` +
		`"call_in":{"revision":4,"count":1,"newest":3,"accepted":true},"call_out":{"revision":4,"count":1,"newest":3,"accepted":true}}`
	logUnsent = `{"kind":"message","stream":3,"dir":"request","pos":1,"t_in":12,"t_out":0,"hash_in":"ff","hash_out":"","did":"held",` +
		`"call_in":{"op":"range","key":"/k","end":"/l","asked":3,"condition":-1,"limit":1}}`
	logWatched = `{"kind":"message","stream":1,"dir":"response","pos":1,"t_in":13,"t_out":14,"hash_in":"ab","hash_out":"ba","did":"swapped",` +
		`"watch":0,"revision":5,"events_in":[{"type":"PUT","key":"/k","revision":4,"created":2},{"type":"DELETE","key":"/j","revision":5,"created":0}],` +
		`"events_out":[{"type":"DELETE","key":"/j","revision":5,"created":0},{"type":"PUT","key":"/k","revision":4,"created":2}]}`
	fullLogClose = `{"kind":"close","stream":2,"status":"OK","t":16,"t_in":15,"status_in":"OutOfRange","did":"answered","compacted":true}`

	fullObsRun    = `{"kind":"run","run":"r1","part":"B","commit":"abc","format":2}`
	fullObsCreate = `{"kind":"write","start":1,"end":2,"op":"create","name":"keep","ok":true,"version":"10","error":"","mark":"w1"}`
	fullObsDelete = `{"kind":"write","start":1,"end":2,"op":"delete","name":"ghost","ok":true,"version":"","error":""}`
	fullObsGet    = `{"kind":"answer","start":3,"end":4,"round":1,"how":"get","name":"keep","ok":true,"objects":[{"name":"keep","version":"10","marks":["w1","w2"]}],"error":""}`
	fullObsList   = `{"kind":"answer","start":3,"end":4,"round":1,"how":"list","ok":true,"objects":[{"name":"keep","version":"10","marks":[]}],"error":""}`
	obsPage       = `{"kind":"answer","start":3,"end":4,"round":1,"how":"page","page":1,"ok":true,"objects":[{"name":"keep","version":"10","marks":["w1"]}],"version":"12","expired":false,"error":""}`
	obsFailed     = `{"kind":"answer","start":3,"end":4,"round":3,"how":"page","page":2,"ok":false,"objects":[],"expired":false,"error":"refused"}`
	obsExpired    = `{"kind":"answer","start":3,"end":4,"round":2,"how":"page","page":2,"ok":false,"objects":[],"expired":true,"error":"too old"}`
	fullObsOpen   = `{"kind":"watch","t":5,"watch":1,"type":"OPEN","name":"","version":"10","objects":[{"name":"keep","version":"10","marks":["w1"]}]}`
	obsThird      = `{"kind":"watch","t":6,"watch":3,"type":"ADDED","name":"keep","version":"11"}`
	obsOutage     = `{"kind":"outage","what":"put-back-old","start":7,"ready":8,"failed":2}`
	fullMetRun    = `{"kind":"run","run":"r1","part":"B","commit":"abc","format":2}`
	fullLogWatch  = `{"kind":"open","stream":1,"method":"/etcdserverpb.Watch/Watch","t":5}`
)

func fullLines(f File) []string {
	switch f {
	case MinusFile:
		return []string{fullLogRun, fullLogWatch, fullLogTxn, fullLogOwn, logAsked, logAnswer, logUnsent, logWatched, fullLogClose,
			`{"kind":"end","lines":9}`}
	case ObservationFile:
		return []string{fullObsRun, fullObsCreate, fullObsDelete, fullObsGet, fullObsList, obsPage, obsExpired, fullObsOpen, obsThird,
			obsRestart, obsOutage, obsFailed,
			`{"kind":"end","lines":12}`}
	case ClusterFile:
		return clusterLines()
	case AlertsFile:
		return alertLines()
	default:
		return []string{fullMetRun, metMetric, `{"kind":"end","lines":2}`}
	}
}

var allFiles = []File{MinusFile, ObservationFile, MetricsFile, ClusterFile, AlertsFile}

// What was read is written again byte for byte. That pins the names and the order of the fields.
func TestGoodFilesAreWrittenAgainByteForByte(t *testing.T) {
	for _, f := range allFiles {
		for samples, lines := range map[string][]string{"small": goodLines(f), "full": fullLines(f)} {
			run, body, err := read(strings.NewReader(join(lines)), "good", f)
			if err != nil {
				t.Fatalf("file %d, %s: %v", f, samples, err)
			}
			if got := string(write(t, f, run, body)); got != join(lines) {
				t.Errorf("file %d, %s: wrote\n%s\nwant\n%s", f, samples, got, join(lines))
			}
		}
	}
}

func TestFullSamplesAreReadAsTheseValues(t *testing.T) {
	run, lines, err := read(strings.NewReader(join(fullLines(MinusFile))), "good", MinusFile)
	if err != nil {
		t.Fatal(err)
	}
	created := func(n int64) Number { return Number{Set: true, N: n} }
	events := Events{{Type: EventPut, Key: "/k", Revision: 4, Created: created(2)},
		{Type: EventDelete, Key: "/j", Revision: 5, Created: created(0)}}
	want := []Line{
		Open{Stream: 3, Method: "/etcdserverpb.KV/Range", T: 7, For: 2},
		Message{Stream: 2, Dir: DirRequest, Pos: 1, TIn: 8, TOut: 9, HashIn: "cc", HashOut: "dd", Did: DidAltered,
			CallIn:  &Call{CallRequest: &CallRequest{Op: CallPut, Key: "/k", Condition: Number{Set: true, N: 3}}},
			CallOut: &Call{CallRequest: &CallRequest{Op: CallPut, Key: "/k", Condition: Number{Set: true, N: -1}}}},
		Message{Stream: 1, Dir: DirResponse, Pos: 1, TIn: 13, TOut: 14, HashIn: "ab", HashOut: "ba", Did: DidSwapped,
			WatchResponse: &WatchResponse{Revision: 5, EventsIn: events, EventsOut: Events{events[1], events[0]}}},
		Close{Stream: 2, Status: "OK", T: 16,
			Ending: &Ending{TIn: 15, StatusIn: "OutOfRange", Did: DidAnswered, Compacted: true}},
	}
	got := []Line{lines[2], lines[3], lines[6], lines[7]}
	if run.Format != 2 || !reflect.DeepEqual(got, want) {
		t.Errorf("read %+v %+v\nwant %+v", run, got, want)
	}

	_, lines, err = read(strings.NewReader(join(fullLines(ObservationFile))), "good", ObservationFile)
	if err != nil {
		t.Fatal(err)
	}
	no := false
	want = []Line{
		Write{Start: 1, End: 2, Op: OpCreate, Name: "keep", OK: true, Version: "10", Mark: "w1"},
		Answer{Start: 3, End: 4, Round: 1, How: HowPage, Page: 1, OK: true, Version: "12", Expired: &no,
			Objects: Objects{{Name: "keep", Version: "10", Marks: []string{"w1"}}}},
		Outage{What: WhatPutBackOld, Start: 7, Ready: 8, Failed: 2},
		// A page that failed for another reason: not expired, and there is no list version to give.
		Answer{Start: 3, End: 4, Round: 3, How: HowPage, Page: 2, Objects: Objects{}, Expired: &no, Error: "refused"},
	}
	got = []Line{lines[0], lines[4], lines[9], lines[10]}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("read %+v\nwant %+v", got, want)
	}
}

func TestMessagesFindsAndOutagesAreCounted(t *testing.T) {
	o := Observation{Lines: []ObservationLine{Outage{}, Restart{}}}
	if len(o.Outages()) != 1 {
		t.Errorf("outages: %+v", o.Outages())
	}
}

// Every value the table allows, and the edges of the numbers.
func TestEveryValueOfAFieldIsAccepted(t *testing.T) {
	change := func(f File, line int, old string, values ...string) {
		for _, new := range values {
			data := editedIn(t, fullLines(f), line, old, new)
			if _, _, err := read(strings.NewReader(data), "good", f); err != nil {
				t.Errorf("%s: %v", new, err)
			}
		}
	}
	change(MinusFile, 1, `"stale-read"`, `""`, `"skip-change"`, `"swap-change"`, `"double-change"`,
		`"early-progress"`, `"drop-condition"`, `"lose-write"`, `"answer-compacted"`)
	change(MinusFile, 8, `"swapped"`, `""`, `"hid"`, `"held"`, `"doubled"`, `"overtook"`, `"altered"`)
	change(MinusFile, 9, `"answered"`, `""`, `"held"`)
	change(MinusFile, 9, `"compacted":true`, `"compacted":false`)
	// Created at the first revision of all, and by this very change.
	change(MinusFile, 8, `"revision":4,"created":2},{`, `"revision":4,"created":1},{`, `"revision":4,"created":4},{`)
	change(ObservationFile, 11, `"put-back-old"`, `"copy"`, `"put-back-now"`)
	change(ObservationFile, 11, `"failed":2`, `"failed":0`)
	change(ObservationFile, 6, `"page":1`, `"page":2`)
}

func TestTheWriterRefusesWhatTheReaderRefuses(t *testing.T) {
	logFirst, _ := logOfEveryKind()
	sent := Message{Stream: 1, Dir: DirRequest, Pos: 1, TIn: 1, TOut: 2, HashIn: "a", HashOut: "a"}
	called := sent
	called.CallIn = &Call{}
	for name, c := range map[string]struct {
		run   Run
		lines []Line
	}{
		"a mark on a delete":           {run, []Line{Write{Start: 1, End: 2, Op: OpDelete, Name: "a", Mark: "w1"}}},
		"no mark on a create":          {run, []Line{Write{Start: 1, End: 2, Op: OpCreate, Name: "a"}}},
		"an object without marks":      {run, []Line{Answer{Start: 1, End: 2, How: HowList, Objects: Objects{{Name: "a", Version: "1"}}}}},
		"a call without its open line": {logFirst, []Line{sent}},
		"a call without call_in":       {logFirst, []Line{Open{Stream: 1, Method: "/etcdserverpb.KV/Put", T: 1}, sent}},
		"a call on another method":     {logFirst, []Line{Open{Stream: 1, Method: "/m", T: 1}, called}},
		"an event without created": {logFirst, []Line{Message{Stream: 1, Dir: DirResponse, Pos: 1, TIn: 1, HashIn: "a",
			WatchResponse: &WatchResponse{EventsIn: Events{{Type: EventPut, Key: "/k", Revision: 1}}}}}},
		"a close without its ending": {logFirst, []Line{Close{Stream: 1, Status: "OK", T: 1}}},
	} {
		f := ObservationFile
		if c.run.Setting != nil {
			f = MinusFile
		}
		var out bytes.Buffer
		w, err := NewWriter(&out, f, c.run)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range c.lines {
			err = w.Add(line)
		}
		if err == nil || w.End() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	for _, format := range []int{0, 1, 3, -1} {
		first := run
		first.Format = format
		if _, err := NewWriter(&bytes.Buffer{}, MetricsFile, first); err == nil {
			t.Errorf("format %d was written", format)
		}
	}
}
