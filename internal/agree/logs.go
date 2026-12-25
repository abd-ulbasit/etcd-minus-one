package agree

// The logs of run B against its observation: the same delete, and the same restart.

import (
	"path/filepath"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/noticed"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/runfolder"
)

// seenLate is how long after the answer to the delete minus may first see it. etcd sends the
// change to the watch at about the time it answers, so this leaves room for a slow machine only.
const seenLate = 5 * time.Second

// checkSameDelete wants the log of minus and the observation to tell of one delete. Both clocks
// are those of one machine.
func (f *files) checkSameDelete(deleted record.Write) {
	if f.flagB == nil {
		return // refused already
	}
	seen := f.flagB.FirstSeen
	if seen < deleted.Start || seen > deleted.End+seenLate.Microseconds() {
		f.Fail("b/minus.jsonl: not of this delete: minus first saw it %s after the answer to it",
			time.Duration(seen-deleted.End)*time.Microsecond)
	}
}

// checkRestartLogs wants the first log to end at the restart and the second to begin there.
func (f *files) checkRestartLogs(deleted record.Write) {
	restarts := restartsOf(f.Observation)
	if len(restarts) != 1 {
		f.Fail("b/observation.jsonl: %d restarts, not 1", len(restarts))
		return
	}
	restart := restarts[0]
	oldest1, newest1, ok1 := f.span("b/apiserver-1.log", deleted.Start)
	oldest2, _, ok2 := f.span("b/apiserver-2.log", deleted.Start)
	if ok1 && (oldest1 > deleted.Start || newest1 < restart.Start) {
		f.Fail("b/apiserver-1.log: it does not cover the time from the delete to the restart")
	}
	if ok1 && newest1 > restart.Ready {
		f.Fail("b/apiserver-1.log: it goes on after the restart was over")
	}
	if ok2 && (oldest2 > restart.Ready || (ok1 && oldest2 < newest1)) {
		f.Fail("b/apiserver-2.log: it does not begin at the restart")
	}
}

// span is the times of the first and last line of a log of the API server.
func (f *files) span(name string, near int64) (oldest, newest int64, ok bool) {
	log, err := runfolder.Open(filepath.Join(f.Dir, name))
	if err == nil {
		defer log.Close()
		oldest, newest, err = noticed.Span(log, near)
	}
	if err != nil {
		f.Fail("%s: %v", name, err)
	}
	return oldest, newest, err == nil
}
