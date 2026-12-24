package fired

import "github.com/abd-ulbasit/etcd-minus-one/internal/record"

// The good logs of row 8. ghost is created at revision 4 and updated at 5. Then a second page,
// asked at revision 4, is refused.

const (
	prefix  = "/registry/configmaps/"
	secrets = "/registry/secrets/"
)

func page(asked int64) record.CallRequest {
	r := read(prefix)
	r.End, r.Asked, r.Limit = "/registry/configmaps0", asked, 1
	return r
}

// refusedPage is a second page that etcd refused at second t because its history is gone. did is
// what minus did to the end, and sent when the stream closed.
func refusedPage(stream int, t, sent float64, did, status string) []record.LogLine {
	request := plain(stream, record.DirRequest, 1, t)
	in, out := page(4), page(4)
	request.CallIn, request.CallOut = &record.Call{CallRequest: &in}, &record.Call{CallRequest: &out}
	end := record.Close{Stream: stream, Status: status, T: at(sent),
		Ending: &record.Ending{TIn: at(t + 0.05), StatusIn: "OutOfRange", Did: did, Compacted: true}}
	return []record.LogLine{open(stream, get), request, end}
}

// answered is a refusal that minus answered with what etcd said to its own request, stream own.
func answered(stream, own int, t float64) []record.LogLine {
	response := plain(stream, record.DirResponse, 1, t+0.2)
	in, out := shows(5, 5), shows(5, 5)
	response.CallIn, response.CallOut = &record.Call{CallAnswer: &in}, &record.Call{CallAnswer: &out}
	lines := refusedPage(stream, t, t+0.3, record.DidAnswered, "OK")
	return joined(lines[:2], ownCall(stream, own, get, t+0.06, page(0), shows(5, 5)),
		[]record.LogLine{response, lines[2]})
}

func refusedRun(variant Variant, refusals ...[]record.LogLine) record.Log {
	return logOfRow(8, variant, joined(
		rpc(3, txn, 1.5, put(ghost, 0), said(4)),
		rpc(4, txn, 2, put(ghost, 4), said(5)),
		joined(refusals...),
		[]record.LogLine{answer(1, 2, 2.2, 5, updated)},
	)...)
}

func refusedBreak() record.Log {
	return refusedRun(Break, answered(5, 6, 3), answered(7, 8, 4))
}

func heldRefusal(stream int, t float64) []record.LogLine {
	return refusedPage(stream, t, t+2.051, record.DidHeld, "OutOfRange")
}

func refusedTwin() record.Log {
	return refusedRun(Twin, heldRefusal(5, 3), heldRefusal(6, 4), heldRefusal(7, 5))
}

func refusedClean() record.Log {
	return refusedRun(Clean, refusedPage(5, 3, 3.051, "", "OutOfRange"))
}
