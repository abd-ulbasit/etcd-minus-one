package fired

import "github.com/abd-ulbasit/etcd-minus-one/internal/record"

// The good logs of row 7 of a cluster. etcd stops at second 2 and at second 6. Each time it ends
// its watches some milliseconds apart, and a call that began after the first end is still answered.

const ghostPod = "/registry/pods/default/ghost"

// short is a call that began at second t, was answered at second done and was closed at once.
func short(stream int, t, done float64, asks record.CallRequest, told record.CallAnswer) []record.LogLine {
	method := txn
	if asks.Op == record.CallRange {
		method = get
	}
	lines := rpc(stream, method, t, asks, told)
	lines[0] = openAt(stream, method, t)
	theCall(lines, record.DirResponse, func(m record.Message) record.Message {
		m.TIn, m.TOut = at(done), at(done)+10
		return m
	})
	lines[3] = endedOK(stream, done+0.01)
	return lines
}

func openAt(stream int, method string, t float64) record.Open {
	return record.Open{Stream: stream, Method: method, T: at(t)}
}

// stoppedWatch is a watch from second t that etcd ended at second end.
func stoppedWatch(stream int, t, end float64) []record.LogLine {
	return []record.LogLine{openAt(stream, methodWatch, t), plain(stream, record.DirRequest, 1, t),
		answer(stream, 1, t+0.01, 3), down(stream, end)}
}

// stopsOfACluster is all of it but the reads and writes after the second stop.
func stopsOfACluster() []record.LogLine {
	return joined(
		stoppedWatch(1, 1, 2), stoppedWatch(2, 1, 2.004), stoppedWatch(3, 1, 2.008),
		short(10, 2.001, 2.002, read(ghostPod), said(3)),
		stoppedWatch(4, 2.5, 6), stoppedWatch(5, 2.5, 6.004),
		short(11, 3, 3.1, put(keep, 2), said(4)),
		// The create of the Pod, and what the kubelet writes of it.
		short(20, 4, 4.1, put(ghostPod, 0), said(5)),
		short(21, 4.3, 4.4, put(ghostPod, 5), said(6)),
		short(23, 6.001, 6.002, read(keep), said(6)),
	)
}

func clusterRestore(variant Variant) record.Log {
	last := short(30, 7, 7.1, read(ghostPod), shows(7, 6))
	if variant == Break {
		// The old copy: the Pod was never made.
		last = short(30, 7, 7.1, read(ghostPod), record.CallAnswer{Revision: 4, Accepted: true})
		return logAfter(7, variant, joined(stopsOfACluster(), last)...)
	}
	// The Pod lives on, and the kubelet goes on writing it.
	return logAfter(7, variant, joined(stopsOfACluster(), last,
		short(31, 8, 8.1, put(ghostPod, 6), said(8)))...)
}

func clusterRestoreClean() record.Log {
	return logAfter(7, Clean, joined(
		[]record.LogLine{open(1, methodWatch), plain(1, record.DirRequest, 1, 1), answer(1, 1, 1.1, 3)},
		short(20, 4, 4.1, put(ghostPod, 0), said(5)),
		short(21, 4.3, 4.4, put(ghostPod, 5), said(6)),
		short(30, 7, 7.1, read(ghostPod), shows(6, 6)),
	)...)
}

var goodRestore = map[Variant]func() record.Log{
	Break: func() record.Log { return clusterRestore(Break) },
	Twin:  func() record.Log { return clusterRestore(Twin) },
	Clean: clusterRestoreClean,
}
