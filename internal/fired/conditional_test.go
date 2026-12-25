package fired

import (
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// Each log is one edit from a good one of row 5. Stream 3 creates, 4 is late, 5 is the other write.
func TestConditionalRules(t *testing.T) {
	request, response := record.DirRequest, record.DirResponse
	other, held := "another update of the key was confirmed", "is held for"
	update, gone := "the late request is an update", "the condition is gone"
	both4 := func(name string, e edit, rule string) []planted {
		return []planted{{name, 5, Break, e, rule}, {name + ", twin", 5, Twin, e, rule}}
	}
	cases := []planted{
		{"the condition is still there", 5, Break, left(4, func(r *record.CallRequest) { r.Condition.N = 4 }), gone},
		{"another condition, not none", 5, Break, left(4, func(r *record.CallRequest) { r.Condition.N = 5 }), gone},
		{"the limit changed too", 5, Break, left(4, func(r *record.CallRequest) { r.Limit = 1 }), gone},
		{"the break was refused", 5, Break, told(4, refused(5)), "etcd accepted the late one"},
		{"the late write of the twin was accepted", 5, Twin, told(4, said(6)), "etcd refused the late one"},
		{"the twin's late write was never answered", 5, Twin, neverAnswered(4, 4.2), "etcd refused the late one"},
	}
	cases = append(cases, both4("nobody else wrote", without1(5), other)...)
	cases = append(cases, both4("the other write was a create",
		asks(5, func(r *record.CallRequest) { r.Condition.N = 0 }), other)...)
	cases = append(cases, both4("the other write was of another key", asks(5, onKey(keep)), other)...)
	cases = append(cases, both4("the other write was refused", told(5, refused(5)), other)...)
	cases = append(cases, both4("the other write was confirmed after the release",
		when(5, response, 2.6, 4.05), other)...)
	cases = append(cases, both4("the other write was confirmed before the late one came",
		both(when(5, request, 1.8, 1.8), when(5, response, 1.9, 1.9)), other)...)
	cases = append(cases, both4("the other write is the version the late one names", told(5, said(4)), other)...)
	cases = append(cases, both4("the other call was a delete",
		both(moved(5, erase), asks(5, func(r *record.CallRequest) { *r = remove(ghost) })), other)...)
	// The late one came at second 2 and left at 4.001. A confirmation in those very microseconds
	// is not during the hold.
	cases = append(cases, both4("the other write left as the late one came",
		both(when(5, request, 1.8, 1.8), line(5, response, func(m *record.Message) { m.TIn, m.TOut = at(1.9), at(2) })), other)...)
	cases = append(cases, both4("the other write left as the late one did",
		when(5, response, 2.6, 4.001), other)...)
	cases = append(cases, both4("held 1.9 seconds", when(4, request, 2, 3.9), held)...)
	cases = append(cases, []planted{
		{"the late write was of another key", 5, Twin, asks(4, onKey(keep)), update},
		{"the late write was a create", 5, Twin, asks(4, func(r *record.CallRequest) { r.Condition.N = 0 }), update},
		{"the late write only read", 5, Twin,
			asks(4, func(r *record.CallRequest) { r.Op = record.CallRange }), update},
		{"the late write was not a Txn", 5, Twin,
			both(moved(4, "/etcdserverpb.KV/Put"), asks(4, noCondition)), update},
	}...)
	refusesRows(t, cases)
}

func TestConditionalCleanNeedsTwoUpdates(t *testing.T) {
	two := "two updates of the key were accepted after its create"
	refusesRows(t, []planted{
		{"one update", 5, Clean, without1(5), two},
		{"an update refused", 5, Clean, told(5, refused(5)), two},
		{"an update older than the create", 5, Clean, told(4, said(3)), two},
		{"an update at the revision of the create", 5, Clean, told(4, said(4)), two},
		{"no create", 5, Clean, without1(3), two},
		{"the create was refused", 5, Clean, told(3, refused(3)), two},
		{"updates of another key", 5, Clean, asks(5, onKey(keep)), two},
	})
}

func TestConditionalAcceptsOtherTraffic(t *testing.T) {
	accepts(t, []planted{
		{"a list and a write of another key", 5, Break, add(joined(
			rpc(9, get, 3, read(keep), shows(5, 2)), rpc(10, txn, 3, put(keep, 2), said(7)))...), ""},
		{"the other update began before the late one came", 5, Break, when(5, record.DirRequest, 1.8, 1.8), ""},
		{"the other update began before the late one came", 5, Twin, when(5, record.DirRequest, 1.8, 1.8), ""},
		{"held 2 seconds to the microsecond", 5, Break, when(4, record.DirRequest, 2, 4), ""},
		{"a refused create before the one that worked", 5, Clean,
			both(told(3, refused(3)), add(rpc(9, txn, 1.6, put(ghost, 0), said(4))...)), ""},
		{"a get that etcd never answered", 5, Break, add(rpc(9, get, 3, read(ghost), shows(5, 2))[:2]...), ""},
	})
}
