package fired

import (
	"fmt"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// checkLost is for row 6. The break deletes the key that was just created, then confirms the
// create, and hides both changes. The twin only holds the confirmation.
func checkLost(x index, variant Variant, key string, late int64) (Report, error) {
	var create unary
	var err error
	switch variant {
	case Break:
		create, err = x.lost(key)
	case Twin:
		create, err = x.lateConfirmation(key, late)
	default:
		create, err = x.confirmedCreate(key)
	}
	if err != nil {
		return Report{}, err
	}
	return reportOf(x, create), nil
}

func (x index) confirmedCreate(key string) (unary, error) {
	if err := x.checkNoMark(); err != nil {
		return unary{}, err
	}
	for _, c := range x.clientCalls() {
		if c.creates(key) && c.accepted() {
			return c, nil
		}
	}
	return unary{}, notACreate(key)
}

func notACreate(key string) error {
	return fmt.Errorf("rule: what is confirmed is the call of a create of the key, and etcd accepted it: %s", key)
}

func (x index) lateConfirmation(key string, late int64) (unary, error) {
	create, err := x.theMarkedCall()
	if err != nil {
		return unary{}, err
	}
	if !create.creates(key) || !create.accepted() {
		return unary{}, notACreate(key)
	}
	if err := heldFor(create.answer, late); err != nil {
		return unary{}, err
	}
	sent := func(e record.Event) bool {
		return e.Key == key && e.Type == record.EventPut && e.Revision == create.told().Revision
	}
	for _, f := range x.order {
		for _, m := range x.flows[f] {
			if m.WatchResponse != nil && m.TOut != 0 && slices.ContainsFunc(m.EventsOut, sent) {
				return create, nil
			}
		}
	}
	return unary{}, fmt.Errorf("rule: a watch was sent the create, revision %d", create.told().Revision)
}

// lost is the create that the break of row 6 confirms although its key is deleted again.
func (x index) lost(key string) (unary, error) {
	for _, m := range x.marked() {
		if m.Did != record.DidHid {
			return unary{}, fmt.Errorf("rule: this break only hides changes: stream %d, pos %d has %q",
				m.Stream, m.Pos, m.Did)
		}
	}
	create, own, err := x.ownDelete(key)
	if err != nil {
		return unary{}, err
	}
	// The log has no line for "the client was told" but the answer of the create leaving.
	if !own.answered() || own.answer.TOut > create.answer.TOut {
		return unary{}, fmt.Errorf("rule: the key was deleted before the client was told: "+
			"delete answered at %d, confirmation left at %d", own.answer.TOut, create.answer.TOut)
	}
	// A delete from before the create removed an older object, and the new one is still stored.
	if own.told().Revision <= create.told().Revision {
		return unary{}, fmt.Errorf("rule: minus deleted what the create wrote: the delete is at revision %d, "+
			"the create at %d", own.told().Revision, create.told().Revision)
	}
	return create, x.checkBothHidden(key, create.told().Revision, own.told().Revision)
}

// ownDelete is the one call that minus made, and the create it made it for.
func (x index) ownDelete(key string) (create, own unary, err error) {
	var owns []unary
	for _, c := range x.calls() {
		if x.opens[c.stream].For != 0 {
			owns = append(owns, c)
		}
	}
	if len(owns) != 1 {
		return create, own, fmt.Errorf("rule: minus makes one call of its own: it made %d", len(owns))
	}
	own = owns[0]
	if own.asks().Op != record.CallDelete || !own.on(key) {
		return create, own, fmt.Errorf("rule: the call minus makes is one delete of exactly the key: %+v",
			own.asks())
	}
	if own.told().Count != 1 {
		return create, own, fmt.Errorf("rule: the delete of minus removed one key: it removed %d", own.told().Count)
	}
	for _, c := range x.clientCalls() {
		if c.stream == x.opens[own.stream].For && c.creates(key) && c.accepted() {
			return c, own, nil
		}
	}
	return create, own, notACreate(key)
}

// checkBothHidden wants the create and the delete cut from what a watch was to get, nothing else
// cut, and neither sent to any watch.
func (x index) checkBothHidden(key string, created, deleted int64) error {
	hidden := map[int64]bool{}
	for _, m := range x.marked() {
		// Only a watch response can be marked in this break.
		cut, _ := removed(m.EventsIn, m.EventsOut)
		for _, e := range cut {
			if e.Key != key || (e.Revision != created && e.Revision != deleted) {
				return fmt.Errorf("rule: the flag hides only the two changes: stream %d, pos %d hid %+v",
					m.Stream, m.Pos, e)
			}
			hidden[e.Revision] = true
		}
	}
	for _, revision := range []int64{created, deleted} {
		if err := checkNobodyGotIt(x, revision); err != nil {
			return err
		}
	}
	if !hidden[created] || !hidden[deleted] {
		return fmt.Errorf("rule: each of the two changes was hidden from a watch: revisions %d and %d",
			created, deleted)
	}
	return nil
}
