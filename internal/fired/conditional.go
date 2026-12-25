package fired

import (
	"fmt"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// checkConditional is for row 5. One update of the key is late. While it waits, another update
// of the same version is confirmed. The break removes the late one's condition and etcd accepts
// it. The twin keeps it and etcd refuses it.
func checkConditional(x index, variant Variant, key string, late int64) (Report, error) {
	if variant == Clean {
		return checkTwoUpdates(x, key)
	}
	held, err := x.theMarkedCall()
	if err != nil {
		return Report{}, err
	}
	if !held.updates(key) {
		return Report{}, fmt.Errorf("rule: the late request is an update of the key: stream %d asks %+v",
			held.stream, held.asks())
	}
	if err := heldFor(held.request, late); err != nil {
		return Report{}, err
	}
	if variant == Break {
		err = checkDropped(held)
	} else if !held.answered() || held.told().Accepted {
		err = fmt.Errorf("rule: etcd refused the late one and the client was told: stream %d", held.stream)
	}
	if err != nil {
		return Report{}, err
	}
	other, err := x.overtaker(key, held)
	if err != nil {
		return Report{}, err
	}
	return reportOf(x, other), nil
}

func checkDropped(held unary) error {
	if !sameBut(held.request, func(r *record.CallRequest) { r.Condition.N = -1 }) {
		return fmt.Errorf("rule: the altered request differs from what came in only in that the condition is gone: "+
			"stream %d", held.stream)
	}
	if !held.accepted() {
		return fmt.Errorf("rule: etcd accepted the late one and the client was told: stream %d", held.stream)
	}
	return nil
}

// overtaker is the update that was confirmed during the hold. Its revision is above the one the
// late update names, so the object really had changed when the late one reached etcd.
func (x index) overtaker(key string, held unary) (unary, error) {
	for _, c := range x.clientCalls() {
		during := c.answer.TOut > held.request.TIn && c.answer.TOut < held.request.TOut
		if c.updates(key) && c.accepted() && during && c.told().Revision > held.asks().Condition.N {
			return c, nil
		}
	}
	return unary{}, fmt.Errorf("rule: while the late update was held, another update of the key was confirmed, "+
		"at a revision above %d, which the late one names", held.asks().Condition.N)
}

// checkTwoUpdates wants what the two clients of the row do, without minus in their way.
func checkTwoUpdates(x index, key string) (Report, error) {
	if err := x.checkNoMark(); err != nil {
		return Report{}, err
	}
	for _, create := range x.clientCalls() {
		if !create.creates(key) || !create.accepted() {
			continue
		}
		var after []unary
		for _, c := range x.clientCalls() {
			if c.updates(key) && c.accepted() && c.told().Revision > create.told().Revision {
				after = append(after, c)
			}
		}
		if len(after) >= 2 {
			return reportOf(x, after[0]), nil
		}
	}
	return Report{}, fmt.Errorf("rule: two updates of the key were accepted after its create: %s", key)
}
