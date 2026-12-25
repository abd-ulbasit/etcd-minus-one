package fired

import "github.com/abd-ulbasit/etcd-minus-one/internal/record"

// The good logs of row 7. etcd is stopped at seconds 2 and 6. Watches 1 and 2 meet the first
// stop, watch 5 the second. The create of ghost, stream 4, is confirmed in between.

// down is how a stream ends when etcd stops at second t.
func down(stream int, t float64) record.Close {
	return record.Close{Stream: stream, Status: "Unavailable", T: at(t),
		Ending: &record.Ending{TIn: at(t), StatusIn: "Unavailable"}}
}

// watching is one more watch that etcd answered.
func watching(stream int, t float64, revision int64) []record.LogLine {
	return []record.LogLine{open(stream, methodWatch), plain(stream, record.DirRequest, 1, t),
		answer(stream, 1, t+0.1, revision)}
}

// restored is a run with both stops. The get after the second is told last.
func restored(variant Variant, last int64) record.Log {
	return logOfRow(7, variant, joined(
		[]record.LogLine{answer(1, 2, 1.2, 3), down(1, 2), down(2, 2)},
		rpc(3, get, 3, read(ghost), record.CallAnswer{Revision: 3, Accepted: true}),
		rpc(4, txn, 4, put(ghost, 0), said(4)),
		watching(5, 4.5, 4),
		[]record.LogLine{down(5, 6)},
		rpc(6, get, 7, read(ghost), record.CallAnswer{Revision: last, Accepted: true}),
	)...)
}

func restoreBreak() record.Log { return restored(Break, 3) }

func restoreTwin() record.Log { return restored(Twin, 4) }

func restoreClean() record.Log {
	return logOfRow(7, Clean, joined(
		[]record.LogLine{answer(1, 2, 1.2, 3)},
		rpc(3, get, 3, read(ghost), record.CallAnswer{Revision: 3, Accepted: true}),
		rpc(4, txn, 4, put(ghost, 0), said(4)),
		rpc(6, get, 7, read(ghost), shows(4, 4)),
	)...)
}
