package record

// Good lines, written by hand, so the tests also pin the field names on disk.
const (
	logRun     = `{"kind":"run","run":"r1","part":"A","commit":"abc","flag":"skip-change","target":"DELETE:/k","late_us":0}`
	logOpen    = `{"kind":"open","stream":1,"method":"/etcdserverpb.Watch/Watch","t":5}`
	logRequest = `{"kind":"message","stream":1,"dir":"request","pos":1,"t_in":6,"t_out":7,"hash_in":"aa","hash_out":"aa","did":""}`
	logHidden  = `{"kind":"message","stream":1,"dir":"response","pos":1,"t_in":8,"t_out":0,"hash_in":"bb","hash_out":"","did":"hid","watch":0,"revision":4,"events_in":[{"type":"DELETE","key":"/k","revision":4}],"events_out":[]}`
	logClose   = `{"kind":"close","stream":1,"status":"Canceled","t":9}`

	obsRun     = `{"kind":"run","run":"r1","part":"B","commit":"abc"}`
	obsWrite   = `{"kind":"write","start":1,"end":2,"op":"create","name":"keep","ok":true,"version":"10","error":""}`
	obsGet     = `{"kind":"answer","start":3,"end":4,"round":1,"how":"get","name":"keep","ok":true,"objects":[{"name":"keep","version":"10"}],"error":""}`
	obsList    = `{"kind":"answer","start":3,"end":4,"round":1,"how":"list","ok":false,"objects":[],"error":"refused"}`
	obsOpen    = `{"kind":"watch","t":5,"watch":1,"type":"OPEN","name":"","version":"10","objects":[]}`
	obsAdded   = `{"kind":"watch","t":6,"watch":2,"type":"ADDED","name":"keep","version":"11"}`
	obsRestart = `{"kind":"restart","start":7,"ready":8}`

	metRun    = `{"kind":"run","run":"r1","part":"B","commit":"abc"}`
	metMetric = `{"kind":"metric","t":1,"name":"up","labels":"a=\"b\"","value":"+Inf"}`
)

func goodLines(f File) []string {
	switch f {
	case MinusFile:
		return []string{logRun, logOpen, logRequest, logHidden, logClose, `{"kind":"end","lines":5}`}
	case ObservationFile:
		return []string{obsRun, obsWrite, obsGet, obsList, obsOpen, obsAdded, obsRestart, `{"kind":"end","lines":7}`}
	default:
		return []string{metRun, metMetric, `{"kind":"end","lines":2}`}
	}
}
