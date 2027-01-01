package record

import (
	"reflect"
	"strings"
	"testing"
)

// Good lines, written by hand. With the values below they pin which field on disk fills which Go field.
const (
	logRun     = `{"kind":"run","run":"r1","part":"A","commit":"abc","format":2,"flag":"skip-change","target":"DELETE:/k","late_us":0}`
	logOpen    = `{"kind":"open","stream":1,"method":"/etcdserverpb.Watch/Watch","t":5}`
	logRequest = `{"kind":"message","stream":1,"dir":"request","pos":1,"t_in":6,"t_out":7,"hash_in":"aa","hash_out":"aa","did":""}`
	logHidden  = `{"kind":"message","stream":1,"dir":"response","pos":1,"t_in":8,"t_out":0,"hash_in":"bb","hash_out":"","did":"hid","watch":0,"revision":4,"events_in":[{"type":"DELETE","key":"/k","revision":4,"created":0}],"events_out":[]}`
	logClose   = `{"kind":"close","stream":1,"status":"Canceled","t":9,"t_in":9,"status_in":"Canceled","did":"","compacted":false}`

	obsRun     = `{"kind":"run","run":"r1","part":"B","commit":"abc","format":2}`
	obsWrite   = `{"kind":"write","start":1,"end":2,"op":"create","name":"keep","ok":true,"version":"10","error":"","mark":"w1"}`
	obsGet     = `{"kind":"answer","start":3,"end":4,"round":1,"how":"get","name":"keep","ok":true,"objects":[{"name":"keep","version":"10","marks":[]}],"error":""}`
	obsList    = `{"kind":"answer","start":3,"end":4,"round":1,"how":"list","ok":false,"objects":[],"error":"refused"}`
	obsOpen    = `{"kind":"watch","t":5,"watch":1,"type":"OPEN","name":"","version":"10","objects":[]}`
	obsAdded   = `{"kind":"watch","t":6,"watch":2,"type":"ADDED","name":"keep","version":"11"}`
	obsRestart = `{"kind":"restart","start":7,"ready":8}`

	metRun    = `{"kind":"run","run":"r1","part":"B","commit":"abc","format":2}`
	metMetric = `{"kind":"metric","t":1,"name":"up","labels":"a=\"b\"","value":"+Inf"}`
)

func goodLines(f File) []string {
	switch f {
	case MinusFile:
		return []string{logRun, logOpen, logRequest, logHidden, logClose, `{"kind":"end","lines":5}`}
	case ObservationFile:
		return []string{obsRun, obsWrite, obsGet, obsList, obsOpen, obsAdded, obsRestart, `{"kind":"end","lines":7}`}
	case ClusterFile:
		return clusterLines()
	case AlertsFile:
		return alertLines()
	default:
		return []string{metRun, metMetric, `{"kind":"end","lines":2}`}
	}
}

func TestSamplesAreReadAsTheseValues(t *testing.T) {
	logFirst := Run{ID: "r1", Part: PartA, Commit: "abc", Format: Format2, Setting: &Setting{Flag: FlagSkipChange, Target: "DELETE:/k"}}
	other := Run{ID: "r1", Part: PartB, Commit: "abc", Format: Format2}
	keep := Objects{{Name: "keep", Version: "10", Marks: []string{}}}
	for f, want := range map[File]struct {
		run   Run
		lines []Line
	}{
		MinusFile: {logFirst, []Line{
			Open{Stream: 1, Method: "/etcdserverpb.Watch/Watch", T: 5},
			Message{Stream: 1, Dir: DirRequest, Pos: 1, TIn: 6, TOut: 7, HashIn: "aa", HashOut: "aa"},
			Message{Stream: 1, Dir: DirResponse, Pos: 1, TIn: 8, HashIn: "bb", Did: DidHid,
				WatchResponse: &WatchResponse{Revision: 4, EventsOut: Events{},
					EventsIn: Events{{Type: EventDelete, Key: "/k", Revision: 4, Created: Number{Set: true}}}}},
			Close{Stream: 1, Status: "Canceled", T: 9, Ending: &Ending{TIn: 9, StatusIn: "Canceled"}},
		}},
		ObservationFile: {other, []Line{
			Write{Start: 1, End: 2, Op: OpCreate, Name: "keep", OK: true, Version: "10", Mark: "w1"},
			Answer{Start: 3, End: 4, Round: 1, How: HowGet, Name: "keep", OK: true, Objects: keep},
			Answer{Start: 3, End: 4, Round: 1, How: HowList, Objects: Objects{}, Error: "refused"},
			Watch{T: 5, Watch: 1, Type: TypeOpen, Version: "10", Objects: Objects{}},
			Watch{T: 6, Watch: 2, Type: TypeAdded, Name: "keep", Version: "11"},
			Restart{Start: 7, Ready: 8},
		}},
		MetricsFile: {other, []Line{Metric{T: 1, Name: "up", Labels: `a="b"`, Value: "+Inf"}}},
	} {
		run, lines, err := read(strings.NewReader(join(goodLines(f))), "good", f)
		if err != nil || !reflect.DeepEqual(run, want.run) || !reflect.DeepEqual(lines, want.lines) {
			t.Errorf("file %d: %v\nread %+v %+v\nwant %+v %+v", f, err, run, lines, want.run, want.lines)
		}
	}
}
