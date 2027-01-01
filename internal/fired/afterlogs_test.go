package fired

import (
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// The good logs of the cluster rows that wait for a key. In each the marker is created at
// revision 10, with three updates of the target before it and three after.

const (
	web0  = "/registry/pods/default/web-0"
	web   = "/registry/deployments/default/web"
	goKey = "/registry/configmaps/default/go"
)

// updateOfPod is an update of web-0 at a revision. It was created at revision 2.
func updateOfPod(revision int64) record.Event {
	return change2(record.EventPut, web0, revision, 2)
}

func clusterRow(number int) rows.ClusterRow {
	r, err := rows.ClusterByNumber(number)
	if err != nil {
		panic(err)
	}
	return r
}

func logAfter(number int, variant Variant, lines ...record.LogLine) record.Log {
	r := clusterRow(number)
	setting := record.Setting{Flag: r.Flag, Target: r.Target, After: r.After}
	switch variant {
	case Twin:
		setting.LateUS = r.Late.Microseconds()
	case Clean:
		setting = record.Setting{}
	}
	return record.Log{Run: record.Run{ID: "r1", Part: record.PartB, Commit: "abc",
		Format: record.Format2, Setting: &setting}, Lines: lines}
}

// podWatches are two watches from before the marker, each sent the three updates before it.
func podWatches() []record.LogLine {
	var lines []record.LogLine
	for stream := 1; stream <= 2; stream++ {
		lines = append(lines, open(stream, methodWatch), plain(stream, record.DirRequest, 1, 1),
			answer(stream, 1, 1.1, 3), answer(stream, 2, 2, 4, updateOfPod(4)),
			answer(stream, 3, 2.1, 5, updateOfPod(5)), answer(stream, 4, 2.2, 6, updateOfPod(6)))
	}
	return joined(lines, rpc(3, txn, 3.5, put(goKey, 0), said(10)))
}

// each is what the two watches are sent next, after the four messages of podWatches.
func each(what func(stream int) []record.LogLine) []record.LogLine {
	return joined(what(1), what(2))
}

func skipBreak() record.Log {
	return logAfter(1, Break, joined(podWatches(), each(func(s int) []record.LogLine {
		return []record.LogLine{hidden(answer(s, 5, 5, 11, updateOfPod(11))),
			answer(s, 6, 5.5, 12, updateOfPod(12)), answer(s, 7, 6, 13, updateOfPod(13))}
	}))...)
}

// The second update waits behind the held first one for 2.0009 seconds, the third for 1.
func skipTwin() record.Log {
	return logAfter(1, Twin, joined(podWatches(), each(func(s int) []record.LogLine {
		return []record.LogLine{held(answer(s, 5, 5, 11, updateOfPod(11)), 7.001),
			sentAt(answer(s, 6, 5.0001, 12, updateOfPod(12)), 7.001),
			sentAt(answer(s, 7, 6, 13, updateOfPod(13)), 7.001)}
	}))...)
}

func skipClean() record.Log {
	return logAfter(1, Clean, joined(podWatches(), each(func(s int) []record.LogLine {
		return []record.LogLine{answer(s, 5, 5, 11, updateOfPod(11)),
			answer(s, 6, 5.5, 12, updateOfPod(12)), answer(s, 7, 6, 13, updateOfPod(13))}
	}))...)
}

func updateOfWeb(revision int64) record.Event {
	return change2(record.EventPut, web, revision, 3)
}

// conditionalAfter is row 5. Streams 4 to 6 are the updates before the marker, stream 8 is the
// target, 9 to 11 the updates after it.
func conditionalAfter(variant Variant, target, other []record.LogLine) record.Log {
	return logAfter(5, variant, joined(
		[]record.LogLine{open(1, methodWatch), plain(1, record.DirRequest, 1, 1), answer(1, 1, 1.1, 2),
			answer(1, 2, 2, 4, updateOfWeb(4))},
		rpc(3, txn, 1.5, put(web, 0), said(3)),
		rpc(4, txn, 2, put(web, 3), said(4)),
		rpc(5, txn, 2.1, put(web, 4), said(5)),
		rpc(6, txn, 2.2, put(web, 5), said(6)),
		rpc(7, txn, 3.5, put(goKey, 0), said(10)),
		target, other,
		rpc(10, txn, 8, put(web, 11), said(13)),
		rpc(11, txn, 8.5, put(web, 13), said(14)),
		[]record.LogLine{answer(1, 3, 8.2, 13, updateOfWeb(11), updateOfWeb(13))},
	)...)
}

func lateTarget(told record.CallAnswer, f func(record.Message) record.Message) []record.LogLine {
	lines := rpc(8, txn, 5, put(web, 6), told)
	theCall(lines, record.DirRequest, func(m record.Message) record.Message { return f(sentAt(m, 7.001)) })
	return theCall(lines, record.DirResponse, func(m record.Message) record.Message {
		m.TIn, m.TOut = at(7.1), at(7.1)+10
		return m
	})
}

func dropBreak() record.Log {
	return conditionalAfter(Break, lateTarget(said(12), func(m record.Message) record.Message {
		return altered(m, noCondition)
	}), rpc(9, txn, 5.5, put(web, 6), said(11)))
}

func dropTwin() record.Log {
	return conditionalAfter(Twin, lateTarget(refused(11), func(m record.Message) record.Message {
		m.Did = record.DidHeld
		return m
	}), rpc(9, txn, 5.5, put(web, 6), said(11)))
}

func dropClean() record.Log {
	return conditionalAfter(Clean, rpc(8, txn, 5, put(web, 6), said(11)),
		rpc(9, txn, 5.5, put(web, 11), said(12)))
}

var goodAfter = map[int]map[Variant]func() record.Log{
	1: {Break: skipBreak, Twin: skipTwin, Clean: skipClean},
	5: {Break: dropBreak, Twin: dropTwin, Clean: dropClean},
}
