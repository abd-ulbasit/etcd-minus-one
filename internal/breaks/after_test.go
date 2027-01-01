package breaks

import (
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/mvccpb"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const (
	mark   = "/registry/configmaps/default/go"
	markAt = 10 // the revision etcd gives the create of the mark
)

func marked(name, typ string, late time.Duration) *Break {
	return New(Flag{Name: name, Type: typ, Key: ghost, Late: late, After: mark})
}

func createOf(t testing.TB, key string) []byte { return write(t, key, onMod(key, 0)) }

func refusedAt(t testing.TB, rev int64) []byte {
	return marshalled(t, &pb.TxnResponse{Header: &pb.ResponseHeader{Revision: rev}})
}

// sendMark is a create of the mark that is on its way. Its answer is for the test to give.
func sendMark(t testing.TB, b *Break) Call {
	t.Helper()
	call := b.Call(methodTxn)
	if v := asks(t, call, t0, createOf(t, mark)); !untouched(v) {
		t.Fatalf("the create of the mark was touched: %+v", v)
	}
	return call
}

// arm creates the mark at markAt.
func arm(t testing.TB, b *Break) {
	t.Helper()
	answers(t, sendMark(t, b), t0, acceptedAt(t, markAt), nil)
}

func passes(t *testing.T, s *Stream, events ...*mvccpb.Event) {
	t.Helper()
	in := encode(t, events...)
	gives(t, s, ms(1), in, plain(0, in, ms(1)))
}

func hides(t *testing.T, s *Stream, e *mvccpb.Event) {
	t.Helper()
	if out, err := s.Step(ms(1), encode(t, e)); err != nil || len(out) != 0 {
		t.Fatalf("revision %d was not hidden: %+v %v", e.Kv.ModRevision, out, err)
	}
}

func TestAfterHidesTheFirstChangeAboveTheMarkOnly(t *testing.T) {
	b := marked(record.FlagSkipChange, "UPDATE", 0)
	s := b.NewStream()
	passes(t, s, updated(ghost, 3)) // no create of the mark has been seen
	arm(t, b)
	passes(t, s, updated(ghost, 7))
	passes(t, s, updated(ghost, markAt)) // "above", not "at or above"
	passes(t, s, created(mark, markAt), updated(keep, 11))
	in := encode(t, updated(keep, 11), updated(ghost, 12), updated(ghost, 13))
	gives(t, s, ms(1), in, Out{Bytes: encode(t, updated(keep, 11), updated(ghost, 13)), At: ms(1), Did: record.DidHid})
	passes(t, s, updated(ghost, 14))
	hides(t, b.NewStream(), updated(ghost, 12)) // the same change on another watch
}

// A mark seen on a watch arms nothing: it has no order with the changes on another watch.
func TestAfterIsNotArmedByAWatch(t *testing.T) {
	b := marked(record.FlagSkipChange, "UPDATE", 0)
	s := b.NewStream()
	passes(t, s, created(mark, markAt))
	passes(t, s, updated(ghost, 12))
}

func TestAfterIsNotArmedByARefusedCreate(t *testing.T) {
	for name, c := range map[string]struct {
		answer  []byte
		refused error
	}{
		"condition failed": {refusedAt(t, markAt), nil},
		"an error":         {nil, status.Error(codes.Unavailable, "no leader")},
	} {
		t.Run(name, func(t *testing.T) {
			b := marked(record.FlagSkipChange, "UPDATE", 0)
			answers(t, sendMark(t, b), t0, c.answer, c.refused)
			passes(t, b.NewStream(), updated(ghost, 12))
			arm(t, b) // and a later one that is accepted does arm it
			hides(t, b.NewStream(), updated(ghost, 13))
		})
	}
}

// The mark may be deleted and created again. The first accepted create counts.
func TestAfterKeepsTheFirstAcceptedCreate(t *testing.T) {
	b := marked(record.FlagSkipChange, "UPDATE", 0)
	arm(t, b)
	answers(t, b.Call(methodTxn), t0, acceptedAt(t, 50), nil)
	second := sendMark(t, b)
	answers(t, second, t0, acceptedAt(t, 60), nil)
	hides(t, b.NewStream(), updated(ghost, 12))
}

// waiting starts a Step and wants it to wait. The channel gives what it said.
func waiting(t *testing.T, s *Stream, in []byte) <-chan []Out {
	t.Helper()
	said := make(chan []Out, 1)
	go func() {
		out, err := s.Step(ms(1), in)
		if err != nil {
			t.Error(err)
		}
		said <- out
	}()
	select {
	case out := <-said:
		t.Fatalf("did not wait for etcd's answer to the create of the mark: %+v", out)
	case <-time.After(20 * time.Millisecond):
	}
	return said
}

// The target can be on a watch before etcd's answer to the create of the mark is at minus.
func TestAfterWaitsForTheAnswerWhileTheCreateIsOnItsWay(t *testing.T) {
	for name, c := range map[string]struct {
		revision int64
		answer   []byte
		hidden   bool
	}{
		"above the mark": {12, acceptedAt(t, markAt), true},
		"below the mark": {8, acceptedAt(t, markAt), false},
		"create refused": {12, refusedAt(t, markAt), false},
	} {
		t.Run(name, func(t *testing.T) {
			b := marked(record.FlagSkipChange, "UPDATE", 0)
			create := sendMark(t, b)
			passes(t, b.NewStream(), updated(keep, 12), created(ghost, 13)) // not the target: no wait
			in := encode(t, updated(ghost, c.revision))
			said := waiting(t, b.NewStream(), in)
			answers(t, create, t0, c.answer, nil)
			out := <-said
			if hidden := len(out) == 0; hidden != c.hidden {
				t.Errorf("hidden %v, want %v: %+v", hidden, c.hidden, out)
			}
		})
	}
}

func TestAfterGivesUpOnAnAnswerThatNeverComes(t *testing.T) {
	b := marked(record.FlagSkipChange, "UPDATE", 0)
	b.lost.limit = time.Millisecond
	sendMark(t, b)
	_, err := b.NewStream().Step(ms(1), encode(t, updated(ghost, 12)))
	if err == nil || !strings.Contains(err.Error(), mark) {
		t.Fatalf("got %v", err)
	}
}

// For every flag of watches: up to the mark all passes, and from there the flag does just what it
// does without -after. With and without -late.
func TestAfterLeavesEveryWatchFlagAsItWasFromTheMarkOn(t *testing.T) {
	for name, c := range map[string]struct {
		typ    string
		change func(rev int64) *mvccpb.Event
	}{
		record.FlagSkipChange:    {"UPDATE", func(r int64) *mvccpb.Event { return updated(ghost, r) }},
		record.FlagSwapChange:    {"UPDATE", func(r int64) *mvccpb.Event { return updated(ghost, r) }},
		record.FlagDoubleChange:  {"CREATE", func(r int64) *mvccpb.Event { return created(ghost, r) }},
		record.FlagEarlyProgress: {"CREATE", func(r int64) *mvccpb.Event { return created(ghost, r) }},
	} {
		for _, late := range []time.Duration{0, 2 * time.Second} {
			t.Run(name+" "+late.String(), func(t *testing.T) {
				b := marked(name, c.typ, late)
				before, after := b.NewStream(), New(Flag{Name: name, Type: c.typ, Key: ghost, Late: late}).NewStream()
				for _, rev := range []int64{3, 5, 7} {
					passes(t, before, c.change(rev))
					passes(t, after, updated(keep, rev)) // so that both count their responses alike
				}
				arm(t, b)
				same := func(events ...*mvccpb.Event) {
					t.Helper()
					in := encode(t, events...)
					want, err := after.Step(ms(2), in)
					if err != nil {
						t.Fatal(err)
					}
					gives(t, before, ms(2), in, want...)
				}
				same(c.change(11))
				same()
				same(c.change(12))
				same(updated(keep, 13))
				same(c.change(14))
			})
		}
	}
}

// Random orders of the two streams: the create of the mark and its answer on one, the changes on
// two watches. An update above the mark cannot be sent before the create left, and nothing else is
// fixed. Each watch must lose the first update above the mark and no other.
func TestAfterInRandomOrdersOfTheTwoStreams(t *testing.T) {
	seed := rand.Uint64()
	t.Logf("seed %d", seed)
	r := rand.New(rand.NewPCG(seed, 0))
	for range 300 {
		afterInOneOrder(t, r, seed)
	}
}

func afterInOneOrder(t *testing.T, r *rand.Rand, seed uint64) {
	t.Helper()
	revisions := []int64{3, 5, 7, 11, 12, 13}
	var history [][]byte
	for _, rev := range revisions {
		history = append(history, encode(t, updated(ghost, rev)))
	}
	b := marked(record.FlagSkipChange, "UPDATE", 0)
	sent := r.IntN(4) // before which change the create leaves: never after the first one above
	answered := sent + r.IntN(len(history)-sent+1)
	var feeds [2]chan []byte
	var hidden [2][]int64
	var done sync.WaitGroup
	for w := range feeds {
		feeds[w] = make(chan []byte, len(history))
		s := b.NewStream()
		done.Add(1)
		go func() {
			defer done.Done()
			i := 0
			for in := range feeds[w] {
				out, err := s.Step(ms(1), in)
				if err != nil {
					t.Error(err)
				}
				if len(out) == 0 {
					hidden[w] = append(hidden[w], revisions[i])
				}
				i++
			}
		}()
	}
	var create Call
	for i := 0; i <= len(history); i++ {
		if i == sent {
			create = sendMark(t, b)
		}
		if i == answered {
			answers(t, create, t0, acceptedAt(t, markAt), nil)
		}
		for _, w := range r.Perm(2) {
			if i < len(history) {
				feeds[w] <- history[i]
			}
		}
	}
	for _, feed := range feeds {
		close(feed)
	}
	done.Wait()
	for w, got := range hidden {
		if !slices.Equal(got, []int64{11}) {
			t.Errorf("seed %d, sent %d, answered %d: watch %d lost %v, want 11", seed, sent, answered, w, got)
		}
	}
}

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

func TestAfterRefusesWhatCouldNeverBeMeant(t *testing.T) {
	skip := Flag{Name: record.FlagSkipChange, Type: "UPDATE", Key: ghost}
	if f, err := WithAfter(skip, mark); err != nil || f.After != mark {
		t.Errorf("got %+v %v", f, err)
	}
	for name, c := range map[string]struct {
		flag Flag
		key  string
		says string
	}{
		"no key":          {skip, "", "starting with /"},
		"a TYPE:KEY":      {skip, "CREATE:" + mark, "starting with /"},
		"acts every time": {Flag{Name: record.FlagAnswerCompacted, Key: "/registry/"}, mark, "every time"},
	} {
		if _, err := WithAfter(c.flag, c.key); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

// A flag of watches takes no part in other calls, and what cannot be read ends the run.
func TestAfterLooksAtTxnOnly(t *testing.T) {
	b := marked(record.FlagSkipChange, "UPDATE", 0)
	if c := b.Call(methodRange); c.Request != nil || c.Answer != nil {
		t.Error("skip-change has no say about a read")
	}
	if _, err := b.Call(methodTxn).Request(t0, []byte{0xff}); err == nil {
		t.Error("a Txn that cannot be read gave no error")
	}
	if _, err := sendMark(t, b).Answer(t0, []byte{0xff}, nil); err == nil {
		t.Error("an answer to the create that cannot be read gave no error")
	}
}

// Hiding an update is for -after only: without it the flag is refused, as it always was.
func TestHidingAnUpdateNeedsAfter(t *testing.T) {
	for value, alone := range map[string]bool{"UPDATE:" + ghost: false, "PUT:" + ghost: true, "DELETE:" + ghost: true} {
		flag, err := Parse(value, 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := flag.Alone(); (err == nil) != alone {
			t.Errorf("%s alone: %v", value, err)
		}
		if _, err := WithAfter(flag, mark); err != nil {
			t.Errorf("%s with -after: %v", value, err)
		}
	}
}
