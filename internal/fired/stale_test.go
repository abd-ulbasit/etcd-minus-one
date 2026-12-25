package fired

import (
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// Each log is one edit from a good one of row 9. Stream 4 updates, 5 reads.
func TestStaleRules(t *testing.T) {
	request, response := record.DirRequest, record.DirResponse
	after, get1 := "began after the update was confirmed", "a get of the key"
	before, asked := "shows the version before the update", "only the asked revision differs"
	// The read arrives at second 2.05, before the update's answer left.
	early := when(5, request, 2.05, 2.05)
	aList := asks(5, func(r *record.CallRequest) { r.End = ghost + "0" })
	refusesRows(t, []planted{
		{"the read began before the confirmation", 9, Break, early, after},
		{"the read began before the confirmation", 9, Twin, early, after},
		{"no update", 9, Break, without1(4), after},
		{"the update was refused", 9, Break, told(4, refused(5)), after},
		{"it was a list", 9, Break, aList, get1},
		{"it was a list", 9, Twin, aList, get1},
		{"a read of another key", 9, Break, asks(5, onKey(keep)), get1},
		{"a Txn that reads", 9, Break, moved(5, txn), get1},
		{"newest is the update although the request was altered", 9, Break, told(5, shows(5, 5)), before},
		{"the answer shows nothing", 9, Break, told(5, record.CallAnswer{Revision: 5, Accepted: true}), before},
		{"never answered", 9, Break, neverAnswered(5, 3.2), before},
		{"the altered read never left", 9, Break, both(neverAnswered(5, 3.2),
			line(5, request, func(m *record.Message) { unsent(m); m.CallOut = nil })), asked},
		{"the update was confirmed as the read came", 9, Break, line(5, request, func(m *record.Message) { m.TIn, m.TOut = at(2.1)+10, at(2.1)+10 }), after},
		{"the limit changed too", 9, Break, left(5, func(r *record.CallRequest) { r.Limit = 1 }), asked},
		{"the asked revision did not change", 9, Break, left(5, func(r *record.CallRequest) { r.Asked = 0 }), asked},
		{"it asked for a revision already", 9, Break,
			line(5, request, func(m *record.Message) { m.CallIn.CallRequest.Asked = 5 }), asked},
		{"the held read shows the version before", 9, Twin, told(5, shows(5, 4)), "shows the update"},
		{"the held read shows nothing", 9, Twin,
			told(5, record.CallAnswer{Revision: 5, Accepted: true}), "shows the update"},
		{"held 1.9 seconds", 9, Twin, when(5, response, 3.1, 5), "is held for"},
	})
}

func TestStaleCleanNeedsAReadAfterTheUpdate(t *testing.T) {
	rule := "a get of the key began after the update was confirmed"
	refusesRows(t, []planted{
		{"the read began before", 9, Clean, when(5, record.DirRequest, 2.05, 2.05), rule},
		{"no read", 9, Clean, without1(5), rule},
		{"a list", 9, Clean, asks(5, func(r *record.CallRequest) { r.End = ghost + "0" }), rule},
		{"no answer", 9, Clean, neverAnswered(5, 3.2), rule},
		{"no update", 9, Clean, without1(4), rule},
	})
}

// A second update, to revision 6, confirmed before the read of second 3. It is now the latest.
func TestStaleGoesByTheLatestConfirmedUpdate(t *testing.T) {
	again := add(rpc(6, txn, 2.5, put(ghost, 5), said(6))...)
	refusesRows(t, []planted{
		{"the version before an older update", 9, Break, again, "shows the version before the update"},
		{"the update before the latest", 9, Twin, again, "shows the update"},
	})
	accepts(t, []planted{
		{"the version before the latest", 9, Break, both(again, told(5, shows(6, 5))), ""},
		{"the latest", 9, Twin, both(again, told(5, shows(6, 6))), ""},
		{"an update confirmed after the read began", 9, Break, add(rpc(6, txn, 3.05, put(ghost, 5), said(6))...), ""},
		{"an earlier get", 9, Break, add(rpc(9, get, 1.8, read(ghost), shows(4, 4))...), ""},
	})
}
