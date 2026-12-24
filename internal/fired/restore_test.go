package fired

import (
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// closing edits how a stream ended.
func closing(stream int, f func(*record.Close)) edit {
	return func(l *record.Log) {
		for i, each := range l.Lines {
			if c, ok := each.(record.Close); ok && c.Stream == stream {
				ending := *c.Ending
				c.Ending = &ending
				f(&c)
				l.Lines[i] = c
				return
			}
		}
		panic("no such close")
	}
}

// downAt moves the end of a stream that etcd stopped.
func downAt(stream int, t float64) edit {
	return closing(stream, func(c *record.Close) { *c = down(stream, t) })
}

// at7 is one more call after the second stop, told revision.
func at7(stream int, t float64, revision int64) edit {
	return add(rpc(stream, get, t, read(ghost), record.CallAnswer{Revision: revision, Accepted: true})...)
}

const (
	twice    = "etcd stopped twice"
	lower    = "is told a lower revision"
	noneLow  = "no call is told a lower revision"
	second   = "the second time after the create"
	rangeAll = "/etcdserverpb.KV/RangeStream"
)

func TestRestoreRules(t *testing.T) {
	noStop := func(stream int) edit {
		return closing(stream, func(c *record.Close) { *c = ended(stream, 9) })
	}
	// The whole create moves behind the second stop.
	lateCreate := both(when(4, record.DirRequest, 6.5, 6.5), when(4, record.DirResponse, 6.6, 6.6),
		closing(4, func(c *record.Close) { c.T = at(9) }))
	// One stop only, at second 6. A call that began before it is answered between the two ends.
	oneStop := both(noStop(1), noStop(2), noStop(5), downAt(1, 6), downAt(2, 6.2),
		add(rpc(7, get, 5.9, read(ghost), shows(4, 4))...), when(7, record.DirResponse, 6.1, 6.1))
	// A call that failed, as the tries of the client do while etcd is down, is no open stream.
	failed := []record.LogLine{open(8, get), down(8, 2)}
	// A RangeStream may say revision 0 before its last answer.
	says0 := add(rpc(9, rangeAll, 8, read(ghost), record.CallAnswer{Accepted: true})...)
	third := both(add(watching(7, 8, 4)...), add(down(7, 9)), at7(8, 10, 4))
	// The moment at which the confirmation of the create left.
	confirmed := at(4.1) + 10
	asConfirmed := closing(5, func(c *record.Close) { c.TIn = confirmed })
	beganAsConfirmed := both(told(6, shows(4, 4)), add(rpc(7, get, 4.2, read(ghost), shows(3, 3))...),
		line(7, record.DirRequest, func(m *record.Message) { m.TIn, m.TOut = confirmed, confirmed }))
	// A watch that the client ended, with a call that succeeds after it.
	canceled := add(append(watching(7, 4.5, 4), ended(7, 5))...)
	refusesRows(t, []planted{
		{"the second stop as the create was confirmed", 7, Twin, asConfirmed, second},
		{"the lower call began as the create was confirmed", 7, Break, beganAsConfirmed, lower},
		{"the only call after the second began as etcd stopped", 7, Twin,
			when(6, record.DirRequest, 6, 6), twice},
		{"one stop", 7, Break, noStop(5), twice},
		{"one stop", 7, Twin, noStop(5), twice},
		{"three stops", 7, Twin, third, twice},
		{"one stop with a call in flight", 7, Twin, oneStop, twice},
		{"only calls failed", 7, Twin, both(noStop(1), noStop(2), add(failed...)), twice},
		{"no call succeeds after the second", 7, Twin, without1(6), twice},
		{"a stop in a clean run", 7, Clean, add(append(watching(7, 5, 4), down(7, 6))...), "etcd did not stop"},
		{"the second before the create", 7, Break, both(lateCreate, asks(6, onKey(keep))), second},
		{"the second before the create", 7, Twin, lateCreate, second},
		{"an equal revision", 7, Break, told(6, shows(4, 4)), lower},
		{"the lower call began before the create was confirmed", 7, Break,
			both(told(6, shows(4, 4)), add(rpc(7, get, 4.05, read(ghost), shows(3, 3))...)), lower},
		{"revision 0 instead of a lower one", 7, Break,
			both(told(6, shows(4, 4)), says0), lower},
		{"the lower one is never answered", 7, Break, both(at7(7, 8, 4), neverAnswered(6, 9)), lower},
		{"a lower revision", 7, Twin, told(6, shows(3, 3)), noneLow},
		{"a lower revision", 7, Clean, told(6, shows(3, 3)), noneLow},
		{"no create", 7, Twin, without1(4), "the call of a create"},
		{"no create", 7, Clean, without1(4), "the call of a create"},
		{"a watch response held", 7, Twin, did(5, 1, record.DidHeld), "did is empty"},
		{"minus held an end", 7, Twin, closing(3, func(c *record.Close) { c.Did = record.DidHeld }),
			"ends no call of its own accord"},
		{"minus made a call", 7, Break, add(ownCall(4, 9, erase, 4.2, remove(keep), said(6))...), "no call of its own"},
	})
	accepts(t, []planted{
		{"a watch that the client ended is no stop", 7, Clean, canceled, ""},
		{"revision 0 among good answers", 7, Twin, says0, ""},
		{"revision 0 among good answers", 7, Clean, says0, ""},
		{"a try that failed while etcd was down", 7, Clean, add(failed...), ""},
		{"watches that ended as etcd answered", 7, Twin, downAt(2, 3.1), ""},
		{"a lower revision on a call that began as the other answer came", 7, Twin,
			both(told(6, shows(5, 4)), add(rpc(7, get, 7.1, read(ghost), shows(4, 4))...)), ""},
	})
}
