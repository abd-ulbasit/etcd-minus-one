package fired

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// checkStale is for row 9. One get, begun after an update of the key was confirmed, is asked at
// an older revision in the break, and held in the twin.
func checkStale(x index, variant Variant, key string, late int64) (Report, error) {
	if variant == Clean {
		return checkReadAfter(x, key)
	}
	get, err := x.theMarkedCall()
	if err != nil {
		return Report{}, err
	}
	if !get.gets(key) {
		return Report{}, fmt.Errorf("rule: the marked call is a get of the key: stream %d asks %+v",
			get.stream, get.asks())
	}
	update, found := x.lastConfirmed(key, get.request.TIn)
	if !found {
		return Report{}, fmt.Errorf("rule: the read began after the update was confirmed: stream %d, t_in %d",
			get.stream, get.request.TIn)
	}
	if variant == Break {
		err = checkOlder(get, update)
	} else {
		err = checkHeldRead(get, update, late)
	}
	if err != nil {
		return Report{}, err
	}
	return reportOf(x, update), nil
}

// lastConfirmed is the newest update of the key that was confirmed before the time.
func (x index) lastConfirmed(key string, before int64) (unary, bool) {
	var confirmed []unary
	for _, c := range x.clientCalls() {
		if c.updates(key) && c.accepted() && c.answer.TOut < before {
			confirmed = append(confirmed, c)
		}
	}
	if len(confirmed) == 0 {
		return unary{}, false
	}
	return slices.MaxFunc(confirmed, func(a, b unary) int {
		return cmp.Compare(a.told().Revision, b.told().Revision)
	}), true
}

// shows says that the client got the key as it was at this revision of it.
func (c unary) shows(revision int64) bool {
	return c.answered() && c.told().Newest == revision
}

func checkOlder(get, update unary) error {
	in := get.request.CallIn.CallRequest
	out := get.request.CallOut
	older := func(r *record.CallRequest) { r.Asked = out.Asked }
	// A read that asked for a revision of its own never asked for the latest confirmed write.
	if in.Asked != 0 || out == nil || out.Asked == 0 || !sameBut(get.request, older) {
		return fmt.Errorf("rule: a read of the newest is altered, and only the asked revision differs: "+
			"stream %d", get.stream)
	}
	// The version before an update is the one its condition names.
	if version := update.asks().Condition.N; !get.shows(version) {
		return fmt.Errorf("rule: the answer shows the version before the update, %d: stream %d told %+v",
			version, get.stream, get.told())
	}
	return nil
}

func checkHeldRead(get, update unary, late int64) error {
	if err := heldFor(get.answer, late); err != nil {
		return err
	}
	if !get.shows(update.told().Revision) {
		return fmt.Errorf("rule: the held read shows the update, revision %d: stream %d told %+v",
			update.told().Revision, get.stream, get.told())
	}
	return nil
}

func checkReadAfter(x index, key string) (Report, error) {
	if err := x.checkNoMark(); err != nil {
		return Report{}, err
	}
	for _, get := range x.clientCalls() {
		if !get.gets(key) || !get.answered() {
			continue
		}
		if update, found := x.lastConfirmed(key, get.request.TIn); found {
			return reportOf(x, update), nil
		}
	}
	return Report{}, fmt.Errorf("rule: a get of the key began after the update was confirmed: %s", key)
}
