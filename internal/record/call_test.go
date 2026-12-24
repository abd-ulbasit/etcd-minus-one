package record

import (
	"bytes"
	"testing"
)

const kv = "/etcdserverpb.KV/"

// What each method can do, written out by hand. A Txn alone has a condition.
var fits = map[string][]string{
	"Range": {CallRange}, "RangeStream": {CallRange}, "Put": {CallPut}, "DeleteRange": {CallDelete},
	"Compact": {CallCompact}, "Txn": {CallRange, CallPut, CallDelete},
}

// writeCall gives one message of this method to the writer of format 2.
func writeCall(t *testing.T, method, dir string, call Call) error {
	t.Helper()
	first, _ := logOfEveryKind()
	first.Format = Format2
	w, err := NewWriter(&bytes.Buffer{}, MinusFile, first)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Add(Open{Stream: 1, Method: kv + method, T: 1}); err != nil {
		t.Fatal(err)
	}
	return w.Add(Message{Stream: 1, Dir: dir, Pos: 1, TIn: 1, TOut: 2, HashIn: "a", HashOut: "a",
		CallIn: &call, CallOut: &call})
}

// Every method with every op and condition. A condition that was not set is never written: its zero
// would read as "the key must not exist".
func TestACallFitsItsMethod(t *testing.T) {
	set := func(n int64) Number { return Number{Set: true, N: n} }
	for method, ops := range fits {
		for _, op := range []string{CallRange, CallPut, CallDelete, CallCompact} {
			for _, condition := range []Number{{}, set(-1), set(0), set(3)} {
				request := CallRequest{Op: op, Key: "/k", Condition: condition}
				if op == CallCompact {
					request.Key = ""
				}
				want := false
				for _, fit := range ops {
					want = want || fit == op
				}
				want = want && condition.Set && (method == "Txn" || condition.N == -1)
				err := writeCall(t, method, DirRequest, Call{CallRequest: &request})
				if (err == nil) != want {
					t.Errorf("%s, op %s, condition %+v: %v", method, op, condition, err)
				}
			}
		}
	}
}

// Only a RangeStream has answers without a header, and so without a revision.
func TestOnlyARangeStreamAnswersWithoutARevision(t *testing.T) {
	for method := range fits {
		for revision := range int64(2) {
			err := writeCall(t, method, DirResponse, Call{CallAnswer: &CallAnswer{Revision: revision}})
			if want := revision > 0 || method == "RangeStream"; (err == nil) != want {
				t.Errorf("%s, revision %d: %v", method, revision, err)
			}
		}
	}
}
