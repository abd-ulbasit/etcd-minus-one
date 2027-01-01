package cluster

import (
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// Row 7's break stops etcd twice: it copies the folder in the first stop and puts the copy back in
// the second. The copy lacks what was written between them, and etcd then gives numbers again.
// Only such a run has anything here to say.

// olderCopy gives the two stops of a run that put an older copy back.
func (r *run) olderCopy() (copied, putBack record.Outage, ok bool) {
	if len(r.outages) != 2 || r.outages[1].What != record.WhatPutBackOld {
		return record.Outage{}, record.Outage{}, false
	}
	return r.outages[0], r.outages[1], true
}

// underWayAtAStop says whether a write overlaps one of the two stops, from its start until etcd
// was called ready, and the answer reaches that far. etcd takes writes until it has really stopped
// and again before we call it ready, so nobody knows on which side of the copy such a write was.
func (r *run) underWayAtAStop(history []written, end int64) bool {
	copied, putBack, ok := r.olderCopy()
	if !ok {
		return false
	}
	return slices.ContainsFunc([]record.Outage{copied, putBack}, func(s record.Outage) bool {
		return end >= s.Start && slices.ContainsFunc(history, func(w written) bool {
			return w.Confirmed >= s.Start && w.Asked <= s.Ready
		})
	})
}

// lacksAWrite says whether the copy that was put back lacks a write of this object. It is only
// asked when no write overlaps a stop, so each is clearly before, between or after.
func (r *run) lacksAWrite(history []written) bool {
	copied, putBack, ok := r.olderCopy()
	return ok && slices.ContainsFunc(history, func(w written) bool {
		return w.Asked > copied.Start && w.Asked < putBack.Start
	})
}

// afterPutBack says whether w was written once the older copy was back.
func (r *run) afterPutBack(w written) bool {
	_, putBack, ok := r.olderCopy()
	return ok && w.Asked > putBack.Start
}
