package record

import (
	"strconv"
	"strings"
	"testing"
)

type edit struct {
	rule     string
	file     File
	line     int
	old, new string
	want     string
}

// Each new field and value put into a good file of format 1.
var newInFormat1 = []edit{
	{"flag swap-change", MinusFile, 1, `"skip-change"`, `"swap-change"`, `flag "swap-change"`},
	{"flag double-change", MinusFile, 1, `"skip-change"`, `"double-change"`, `flag "double-change"`},
	{"flag early-progress", MinusFile, 1, `"skip-change"`, `"early-progress"`, `flag "early-progress"`},
	{"flag drop-condition", MinusFile, 1, `"skip-change"`, `"drop-condition"`, `flag "drop-condition"`},
	{"flag lose-write", MinusFile, 1, `"skip-change"`, `"lose-write"`, `flag "lose-write"`},
	{"flag answer-compacted", MinusFile, 1, `"skip-change"`, `"answer-compacted"`, `flag "answer-compacted"`},
	{"flag stale-read", MinusFile, 1, `"skip-change"`, `"stale-read"`, `flag "stale-read"`},
	{"for", MinusFile, 2, `"t":5`, `"t":5,"for":1`, `format 2`},
	{"did swapped", MinusFile, 4, `"did":"hid"`, `"did":"swapped"`, `did "swapped"`},
	{"did doubled", MinusFile, 4, `"did":"hid"`, `"did":"doubled"`, `did "doubled"`},
	{"did overtook", MinusFile, 4, `"did":"hid"`, `"did":"overtook"`, `did "overtook"`},
	{"did altered", MinusFile, 4, `"did":"hid"`, `"did":"altered"`, `did "altered"`},
	{"call_in", MinusFile, 3, `"did":""`, `"did":"","call_in":{"revision":1,"count":0,"newest":0,"accepted":true}`, `format 2`},
	{"call_out", MinusFile, 3, `"did":""`, `"did":"","call_out":{"revision":1,"count":0,"newest":0,"accepted":true}`, `format 2`},
	{"created", MinusFile, 4, `"revision":4}]`, `"revision":4,"created":0}]`, `format 2`},
	{"t_in of a close", MinusFile, 5, `"t":9`, `"t":9,"t_in":8,"status_in":"OK","did":"","compacted":false`, `format 2`},
	{"mark", ObservationFile, 2, `"error":""`, `"error":"","mark":"w1"`, `format 2`},
	{"empty mark", ObservationFile, 2, `"error":""`, `"error":"","mark":""`, `mark is empty`},
	{"marks", ObservationFile, 3, `"version":"10"}`, `"version":"10","marks":[]}`, `format 2`},
	{"page", ObservationFile, 4, `"how":"list"`, `"how":"page","page":1,"expired":false`, `how "page"`},
	{"page on a list", ObservationFile, 4, `"how":"list"`, `"how":"list","page":1`, `only a page`},
	{"expired on a list", ObservationFile, 4, `"how":"list"`, `"how":"list","expired":false`, `only a page`},
	{"page 0 on a list", ObservationFile, 4, `"how":"list"`, `"how":"list","page":0`, `leave the field out`},
	{"page 0 on a get", ObservationFile, 3, `"how":"get"`, `"how":"get","page":0`, `leave the field out`},
	{"page -0", ObservationFile, 4, `"how":"list"`, `"how":"list","page":-0`, `leave the field out`},
	{"for -0", MinusFile, 2, `"t":5`, `"t":5,"for":-0`, `leave the field out`},
	{"empty version on a list", ObservationFile, 4, `"how":"list"`, `"how":"list","version":""`, `version is empty`},
	{"mark on a delete", ObservationFile, 2, `"op":"create","name":"keep","ok":true,"version":"10","error":""`,
		`"op":"delete","name":"ghost","ok":true,"version":"","error":"","mark":"w1"`, `format 2`},
	{"version on a list", ObservationFile, 4, `"how":"list"`, `"how":"list","version":"1"`, `version`},
	{"watch 3", ObservationFile, 5, `"watch":1`, `"watch":3`, `watch 3`},
	{"outage", ObservationFile, 7, obsRestart, obsOutage, `format 2`},
	{"format 1 written out", MetricsFile, 1, `"abc"`, `"abc","format":1`, `format 1`},
	{"format 0", MetricsFile, 1, `"abc"`, `"abc","format":0`, `format 0`},
	{"unknown format", MetricsFile, 1, `"abc"`, `"abc","format":3`, `format 3`},
}

// Each new field left out of a good file of format 2, and each rule of a new field broken.
var brokenIn2 = []edit{
	{"unknown format", MinusFile, 1, `"format":2`, `"format":3`, `format 3`},
	{"unknown flag", MinusFile, 1, `"stale-read"`, `"stale"`, `flag "stale"`},
	{"for 0", MinusFile, 4, `"for":2`, `"for":0`, `for 0`},
	{"for below 0", MinusFile, 4, `"for":2`, `"for":-1`, `for`},
	{"unknown did", MinusFile, 8, `"swapped"`, `"lost"`, `did "lost"`},
	{"no open line", MinusFile, 8, `"stream":1`, `"stream":9`, `no open line`},
	{"no call_in, sent", MinusFile, 6, `"call_in":{"revision":4,"count":1,"newest":3,"accepted":true},`, ``, `call_in`},
	{"no call_in, not sent", MinusFile, 7,
		`,"call_in":{"op":"range","key":"/k","end":"/l","asked":3,"condition":-1,"limit":1}`, ``, `call_in`},
	{"no call_out, sent", MinusFile, 6, `,"call_out":{"revision":4,"count":1,"newest":3,"accepted":true}`, ``, `call_out`},
	{"no call_out on a sent request", MinusFile, 5,
		`,"call_out":{"op":"put","key":"/k","end":"","asked":0,"condition":-1,"limit":0}`, ``, `call_out`},
	{"call_out, not sent", MinusFile, 7, `"limit":1}`,
		`"limit":1},"call_out":{"op":"range","key":"/k","end":"/l","asked":3,"condition":-1,"limit":1}`, `call_out`},
	{"call on a watch", MinusFile, 8, `"did":"swapped"`,
		`"did":"swapped","call_in":{"revision":1,"count":0,"newest":0,"accepted":true}`, `not a call`},
	{"no op", MinusFile, 7, `"op":"range",`, ``, `call`},
	{"no key", MinusFile, 7, `"key":"/k",`, ``, `call`},
	{"no end", MinusFile, 7, `"end":"/l",`, ``, `call`},
	{"no asked", MinusFile, 7, `"asked":3,`, ``, `call`},
	{"no condition", MinusFile, 7, `"condition":-1,`, ``, `call`},
	{"no limit", MinusFile, 7, `,"limit":1`, ``, `call`},
	{"no revision of an answer", MinusFile, 6, `{"revision":4,`, `{`, `call`},
	{"no count", MinusFile, 6, `"count":1,`, ``, `call`},
	{"no newest", MinusFile, 6, `"newest":3,`, ``, `call`},
	{"no accepted", MinusFile, 6, `,"accepted":true`, ``, `call`},
	{"unknown field in a call", MinusFile, 6, `"count":1,`, `"count":1,"value":"x",`, `unknown field "value"`},
	{"empty call", MinusFile, 7, `{"op":"range","key":"/k","end":"/l","asked":3,"condition":-1,"limit":1}`, `{}`, `call`},
	{"answer in a request", MinusFile, 7, `{"op":"range","key":"/k","end":"/l","asked":3,"condition":-1,"limit":1}`,
		`{"revision":1,"count":0,"newest":0,"accepted":true}`, `request`},
	{"request in an answer", MinusFile, 6, `"call_in":{"revision":4,"count":1,"newest":3,"accepted":true}`,
		`"call_in":{"op":"put","key":"/k","end":"","asked":0,"condition":3,"limit":0}`, `answer`},
	{"unknown op", MinusFile, 7, `"op":"range"`, `"op":"get"`, `op "get"`},
	{"empty key", MinusFile, 7, `"key":"/k"`, `"key":""`, `key is empty`},
	{"compact with a key", MinusFile, 7, `"op":"range","key":"/k","end":"/l"`, `"op":"compact","key":"/k","end":""`, `no key`},
	{"compact with an end", MinusFile, 7, `"op":"range","key":"/k","end":"/l"`, `"op":"compact","key":"","end":"/l"`, `no key`},
	{"both parts in a request", MinusFile, 7, `"limit":1}`,
		`"limit":1,"revision":1,"count":0,"newest":0,"accepted":true}`, `request`},
	{"both parts in an answer", MinusFile, 6, `"accepted":true},"call_out"`,
		`"accepted":true,"op":"put","key":"/k","end":"","asked":0,"condition":3,"limit":0},"call_out"`, `answer`},
	{"asked below 0", MinusFile, 7, `"asked":3`, `"asked":-1`, `asked`},
	{"condition below -1", MinusFile, 7, `"condition":-1`, `"condition":-2`, `condition`},
	{"limit below 0", MinusFile, 7, `"limit":1`, `"limit":-1`, `limit`},
	{"revision below 0", MinusFile, 6, `"call_out":{"revision":4`, `"call_out":{"revision":-1`, `revision`},
	{"count below 0", MinusFile, 6, `"count":1`, `"count":-1`, `count`},
	{"newest below 0", MinusFile, 6, `"newest":3`, `"newest":-1`, `newest`},
	{"no created", MinusFile, 8, `"revision":4,"created":2},{`, `"revision":4},{`, `created`},
	{"no created in events_out", MinusFile, 8, `"events_out":[{"type":"DELETE","key":"/j","revision":5,"created":0}`,
		`"events_out":[{"type":"DELETE","key":"/j","revision":5}`, `created`},
	{"delete with a creation", MinusFile, 8, `"revision":5,"created":0}],"events_out"`, `"revision":5,"created":5}],"events_out"`, `created`},
	{"put without a creation", MinusFile, 8, `"revision":4,"created":2},{`, `"revision":4,"created":0},{`, `created`},
	{"created after the change", MinusFile, 8, `"revision":4,"created":2},{`, `"revision":4,"created":5},{`, `created`},
	{"no t_in", MinusFile, 9, `"t_in":15,`, ``, `close`},
	{"no status_in", MinusFile, 9, `"status_in":"OutOfRange",`, ``, `close`},
	{"no did", MinusFile, 9, `"did":"answered",`, ``, `close`},
	{"no compacted", MinusFile, 9, `,"compacted":true`, ``, `close`},
	{"none of the four", MinusFile, 9, `,"t_in":15,"status_in":"OutOfRange","did":"answered","compacted":true`, ``, `format 2`},
	{"t_in 0", MinusFile, 9, `"t_in":15`, `"t_in":0`, `time t_in`},
	{"status_in", MinusFile, 9, `"status_in":"OutOfRange"`, `"status_in":"Gone"`, `status "Gone"`},
	{"did of a close", MinusFile, 9, `"answered"`, `"hid"`, `did "hid"`},
	{"compacted with another status", MinusFile, 9, `"OutOfRange"`, `"OK"`, `compacted`},
	{"no mark on a create", ObservationFile, 2, `,"mark":"w1"`, ``, `mark`},
	{"no mark on an update", ObservationFile, 2, `"op":"create","name":"keep","ok":true,"version":"10","error":"","mark":"w1"`,
		`"op":"update","name":"keep","ok":true,"version":"10","error":""`, `mark`},
	{"delete with a mark", ObservationFile, 3, `"error":""`, `"error":"","mark":"w1"`, `mark`},
	{"delete with an empty mark", ObservationFile, 3, `"error":""`, `"error":"","mark":""`, `mark is empty`},
	{"no marks in an answer", ObservationFile, 5, `,"marks":[]`, ``, `marks`},
	{"no marks on a page", ObservationFile, 6, `,"marks":["w1"]`, ``, `marks`},
	{"no marks in an OPEN", ObservationFile, 8, `,"marks":["w1"]`, ``, `marks`},
	{"marks not sorted", ObservationFile, 4, `["w1","w2"]`, `["w2","w1"]`, `sorted`},
	{"a mark twice", ObservationFile, 4, `["w1","w2"]`, `["w1","w1"]`, `sorted`},
	{"an empty mark in the list", ObservationFile, 4, `["w1","w2"]`, `[""]`, `marks`},
	{"no page", ObservationFile, 6, `"page":1,`, ``, `page`},
	{"page 0", ObservationFile, 6, `"page":1`, `"page":0`, `page 0`},
	{"page 3", ObservationFile, 6, `"page":1`, `"page":3`, `page 3`},
	{"no expired", ObservationFile, 6, `,"expired":false`, ``, `expired`},
	{"page without version", ObservationFile, 6, `,"version":"12"`, ``, `version`},
	{"empty version", ObservationFile, 6, `"version":"12"`, `"version":""`, `version is empty`},
	{"expired page with a version", ObservationFile, 7, `"expired":true`, `"version":"12","expired":true`, `version`},
	{"expired page that is ok", ObservationFile, 7, `"ok":false`, `"ok":true`, `expired page`},
	{"expired page with objects", ObservationFile, 7, `"objects":[]`,
		`"objects":[{"name":"a","version":"1","marks":[]}]`, `expired page`},
	{"a failed page with a version", ObservationFile, 12, `"expired":false`, `"version":"12","expired":false`, `version`},
	{"page with a name", ObservationFile, 6, `"how":"page"`, `"how":"page","name":"keep"`, `name`},
	{"expired on a list", ObservationFile, 5, `"how":"list"`, `"how":"list","expired":true`, `only a page`},
	{"watch 4", ObservationFile, 9, `"watch":3`, `"watch":4`, `watch 4`},
	{"no what", ObservationFile, 11, `"what":"put-back-old",`, ``, `what`},
	{"no start", ObservationFile, 11, `"start":7,`, ``, `start`},
	{"no ready", ObservationFile, 11, `"ready":8,`, ``, `ready`},
	{"no failed", ObservationFile, 11, `,"failed":2`, ``, `failed`},
	{"what", ObservationFile, 11, `"put-back-old"`, `"put-back"`, `what "put-back"`},
	{"outage start", ObservationFile, 11, `"start":7`, `"start":0`, `time start`},
	{"outage ready", ObservationFile, 11, `"ready":8`, `"ready":0`, `time ready`},
	{"failed below 0", ObservationFile, 11, `"failed":2`, `"failed":-1`, `failed`},
}

// editedIn is the lines with old replaced by new on one of them.
func editedIn(t testing.TB, good []string, line int, old, new string) string {
	t.Helper()
	lines := append([]string(nil), good...)
	if !strings.Contains(lines[line-1], old) {
		t.Fatalf("line %d has no %q to replace", line, old)
	}
	lines[line-1] = strings.Replace(lines[line-1], old, new, 1)
	return join(lines)
}

func TestNewFieldsAreRefused(t *testing.T) {
	for name, c := range map[string]struct {
		good  func(File) []string
		edits []edit
	}{"into format 1": {goodLines, newInFormat1}, "in format 2": {goodLines2, brokenIn2}} {
		for _, e := range c.edits {
			t.Run(name+"/"+e.rule, func(t *testing.T) {
				data := editedIn(t, c.good(e.file), e.line, e.old, e.new)
				_, _, err := read(strings.NewReader(data), "some.jsonl", e.file)
				if err == nil || !strings.Contains(err.Error(), e.want) {
					t.Errorf("got %v, want %q", err, e.want)
				}
				if at := "some.jsonl:" + strconv.Itoa(e.line) + ":"; err != nil && !strings.Contains(err.Error(), at) {
					t.Errorf("got %v, want it at %s", err, at)
				}
			})
		}
	}
}
