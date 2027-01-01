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
		v := asks(t, b.Call(methodTxn), ms(1), update(t, 11))
		if v.Until != ms(1).Add(breakHold) || (v.Bytes == nil) != (late > 0) {
			t.Errorf("late %v, the first update after: %+v", late, v)
		}
		if v := asks(t, b.Call(methodTxn), ms(1), update(t, 12)); !untouched(v) {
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
	asks(t, later, ms(1), update(t, 11))
	answers(t, later, t0, acceptedAt(t, 12), nil)
	if v := asks(t, b.Call(methodRange), ms(1), read); string(v.Bytes) != string(askedAt(read, 11)) {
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
	asks(t, later, ms(1), createOf(t, ghost))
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
				asks(t, watches.Call(methodTxn), ms(1), update(t, 11))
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
				altered[i] = !untouched(asks(t, calls.Call(methodTxn), ms(1), update(t, 11)))
			}()
		}
		answers(t, create, t0, acceptedAt(t, markAt), nil)
		done.Wait()
		if altered[0] == altered[1] || hidden[0] == hidden[1] {
			t.Fatalf("want one of each: calls %v, watches %v", altered, hidden)
		}
	}
}

// A call can be at minus before the answer to the create of the mark and reach the lock after that
// answer armed the flag. It did not begin after the answer, so it is not the target.
func TestAfterTakesNoCallThatWasAtMinusBeforeTheAnswer(t *testing.T) {
	b := marked(record.FlagDropCondition, "UPDATE", 0)
	answers(t, sendMark(t, b), ms(2), acceptedAt(t, markAt), nil)
	for _, at := range []int{1, 2} { // before the answer, and in the same instant
		if v := asks(t, b.Call(methodTxn), ms(at), update(t, 3)); !untouched(v) {
			t.Errorf("a call at %d ms, the answer at 2 ms: %+v", at, v)
		}
	}
	if v := asks(t, b.Call(methodTxn), ms(3), update(t, 11)); v.Bytes == nil {
		t.Errorf("the first call after the answer: %+v", v)
	}
}

// Of two creates of the mark that were both on their way, the one answered first counts: its
// revision for the watches, and the time of its answer for the calls.
func TestAfterTakesTheFirstOfTwoAcceptedAnswers(t *testing.T) {
	watches, calls := marked(record.FlagSkipChange, "UPDATE", 0), marked(record.FlagDropCondition, "UPDATE", 0)
	for _, b := range []*Break{watches, calls} {
		first, second := sendMark(t, b), sendMark(t, b)
		answers(t, first, ms(1), acceptedAt(t, markAt), nil)
		answers(t, second, ms(3), acceptedAt(t, 20), nil)
	}
	hides(t, watches.NewStream(), updated(ghost, 12))
	if v := asks(t, calls.Call(methodTxn), ms(2), update(t, 11)); v.Bytes == nil {
		t.Errorf("a call between the two answers: %+v", v)
	}
}
