package breaks

import (
	"sync"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// A call is the target only if it begins after etcd's answer to the create of the mark.
func TestAfterDropsTheConditionOfAnUpdateThatBeginsAfter(t *testing.T) {
	for _, late := range []time.Duration{0, 2 * time.Second} {
		b := marked(record.FlagDropCondition, "UPDATE", late)
		early := b.Call(methodTxn)
		if v := asks(t, early, t0, update(t, 3)); !untouched(v) {
			t.Errorf("before the create: %+v", v)
		}
		create := sendMark(t, b)
		during := b.Call(methodTxn)
		if v := asks(t, during, t0, update(t, 3)); !untouched(v) {
			t.Errorf("while the create was on its way: %+v", v)
		}
		answers(t, create, t0, acceptedAt(t, markAt), nil)
		for _, c := range []Call{early, during} {
			if v := answers(t, c, t0, acceptedAt(t, 11), nil); !untouched(v) {
				t.Errorf("their answers: %+v", v)
			}
		}
		v := asks(t, b.Call(methodTxn), t0, update(t, 11))
		if v.Until != t0.Add(breakHold) || (v.Bytes == nil) != (late > 0) {
			t.Errorf("late %v, the first update after: %+v", late, v)
		}
		if v := asks(t, b.Call(methodTxn), t0, update(t, 12)); !untouched(v) {
			t.Errorf("the second update: %+v", v)
		}
	}
}

func TestAfterTakesTheStaleReadFromAnUpdateThatBeginsAfter(t *testing.T) {
	b := marked(record.FlagStaleRead, "UPDATE", 0)
	early := b.Call(methodTxn)
	asks(t, early, t0, update(t, 3))
	arm(t, b)
	answers(t, early, t0, acceptedAt(t, 11), nil)
	read := marshalled(t, &pb.RangeRequest{Key: []byte(ghost)})
	if v := asks(t, b.Call(methodRange), t0, read); !untouched(v) {
		t.Errorf("armed by an update that began before the mark: %+v", v)
	}
	later := b.Call(methodTxn)
	asks(t, later, t0, update(t, 11))
	answers(t, later, t0, acceptedAt(t, 12), nil)
	if v := asks(t, b.Call(methodRange), t0, read); string(v.Bytes) != string(askedAt(read, 11)) {
		t.Errorf("the read: %+v", v)
	}
}

func TestAfterLosesTheCreateThatBeginsAfter(t *testing.T) {
	b := marked(record.FlagLoseWrite, "CREATE", 0)
	early := b.Call(methodTxn)
	asks(t, early, t0, createOf(t, ghost))
	passes(t, b.NewStream(), created(ghost, 4)) // not on its way for the flag: no wait
	arm(t, b)
	if v := answers(t, early, t0, acceptedAt(t, 4), nil); !untouched(v) {
		t.Errorf("a create that began before the mark: %+v", v)
	}
	later := b.Call(methodTxn)
	asks(t, later, t0, createOf(t, ghost))
	v := answers(t, later, t0, acceptedAt(t, 12), nil)
	if err := ownDelete(t, v).Check(removedAt(t, 13, 1, 12), nil); err != nil {
		t.Fatal(err)
	}
	hides(t, b.NewStream(), created(ghost, 12))
}

// Calls and watches that match at the same moment: one change is picked, and one call.
func TestAfterActsOnceWhenStreamsMatchTogether(t *testing.T) {
	for range 100 {
		watches, calls := marked(record.FlagSkipChange, "UPDATE", 0), marked(record.FlagDropCondition, "UPDATE", 0)
		create := sendMark(t, watches)
		arm(t, calls)
		var altered, hidden [2]bool
		var done sync.WaitGroup
		for i := range 2 {
			done.Add(3)
			go func() { // a call that begins while the answer to the create is taken in
				defer done.Done()
				asks(t, watches.Call(methodTxn), t0, update(t, 11))
			}()
			go func() {
				defer done.Done()
				out, err := watches.NewStream().Step(ms(1), encode(t, updated(ghost, int64(11+i))))
				if err != nil {
					t.Error(err)
				}
				hidden[i] = len(out) == 0
			}()
			go func() {
				defer done.Done()
				altered[i] = !untouched(asks(t, calls.Call(methodTxn), t0, update(t, 11)))
			}()
		}
		answers(t, create, t0, acceptedAt(t, markAt), nil)
		done.Wait()
		if altered[0] == altered[1] || hidden[0] == hidden[1] {
			t.Fatalf("want one of each: calls %v, watches %v", altered, hidden)
		}
	}
}
