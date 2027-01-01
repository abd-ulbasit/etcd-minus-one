package runshape

import (
	"errors"
	"fmt"
	"slices"

	"go.etcd.io/etcd/tests/v3/robustness/model"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
)

// shapes is one rule for each row: what its part of the traffic must have come out as. Rows 3 and 4
// have the same traffic, so the same rule.
var shapes = map[int]func(view) error{
	1: deletedOnce,
	2: updatedThenDeleted,
	3: createdOnly,
	4: createdOnly,
	5: twoFromOneRevision,
	6: createdThenRead,
	7: func(h view) error { return restored(h, Ghost) },
	8: oldListAfterCompaction,
	9: updatedThenReadTwice,
}

func deletedOnce(h view) error {
	before, deletes := 0, 0
	for _, event := range h.changes {
		switch {
		case event.Key == Ghost && event.Type == model.DeleteOperation:
			deletes++
		case deletes == 0:
			before++
		}
	}
	switch {
	case deletes != 1:
		return fmt.Errorf("%s was deleted %d times, want once", Ghost, deletes)
	case before < 2:
		return fmt.Errorf("%d changes before the delete of %s, want at least 2", before, Ghost)
	}
	return nil
}

// kinds names the changes of ghost in order.
func kinds(changes []model.PersistedEvent) []string {
	var names []string
	for _, event := range changes {
		switch {
		case event.Type == model.DeleteOperation:
			names = append(names, "delete")
		case event.IsCreate:
			names = append(names, "create")
		default:
			names = append(names, "update")
		}
	}
	return names
}

func (h view) wantChanges(want ...string) error { return h.wantChangesOf(Ghost, want...) }

func (h view) wantChangesOf(key string, want ...string) error {
	if got := kinds(h.changesOf(key)); !slices.Equal(got, want) {
		return fmt.Errorf("the changes of %s are %q, want %q", key, got, want)
	}
	return nil
}

func updatedThenDeleted(h view) error {
	if err := h.wantChanges("create", "update", "delete"); err != nil {
		return err
	}
	of := h.changesOf(Ghost)
	update := slices.Index(h.changes, of[1])
	if h.changes[update+1] != of[2] {
		return fmt.Errorf("another change came between the update of %s and its delete", Ghost)
	}
	return nil
}

func createdOnly(h view) error { return h.wantChanges("create") }

// createdThenRead is row 6. In the break minus deletes the key it has just confirmed.
func createdThenRead(h view) error {
	want := []string{"create"}
	if h.variant == fired.Break {
		want = []string{"create", "delete"}
	}
	if err := h.wantChanges(want...); err != nil {
		return err
	}
	created := slices.IndexFunc(h.requests, func(r request) bool { return r.wrote(Ghost) })
	if created < 0 {
		return fmt.Errorf("no client was told that %s was created", Ghost)
	}
	after := func(r request) bool { return r.got(Ghost) && r.call > h.requests[created].ret }
	if !slices.ContainsFunc(h.requests, after) {
		return fmt.Errorf("no read of %s after its create came back", Ghost)
	}
	return nil
}

// updatedThenReadTwice is row 9: the get is the next request of all after the update, because minus
// picks the first one, and the second get follows it.
func updatedThenReadTwice(h view) error {
	update := slices.IndexFunc(h.requests, func(r request) bool { return r.wrote(Ghost) && r.from() > 0 })
	if update < 0 {
		return fmt.Errorf("no client was told that %s was updated", Ghost)
	}
	next := h.requests[update+1:]
	for i := range 2 {
		if len(next) <= i || !next[i].got(Ghost) || next[i].call <= h.requests[update].ret {
			return errors.New("the two requests after the update are not two reads of " + Ghost)
		}
	}
	// The reads alone would pass an update that was confirmed and never stored, which reads as stale.
	return h.wantChanges("create", "update")
}
