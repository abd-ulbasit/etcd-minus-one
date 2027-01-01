package breaks

// These tests run in a synctest bubble: its clock moves only when every goroutine in it is blocked,
// so "it waits" and "the limit is over" are the same on a slow machine as on a fast one.

import (
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"go.etcd.io/etcd/api/v3/mvccpb"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

type result struct {
	out []Out
	err error
}

// waiting starts a Step and wants it to wait. The channel gives what it said.
func waiting(t *testing.T, s *Stream, in []byte) <-chan result {
	t.Helper()
	said := make(chan result, 1)
	go func() {
		out, err := s.Step(ms(1), in)
		said <- result{out, err}
	}()
	synctest.Wait()
	if len(said) != 0 {
		t.Fatalf("did not wait for etcd's answer to the create of the mark: %+v", <-said)
	}
	return said
}

// released wants the Step to be over now, without an error.
func released(t *testing.T, said <-chan result) []Out {
	t.Helper()
	synctest.Wait()
	if len(said) == 0 {
		t.Fatal("still waits")
	}
	r := <-said
	if r.err != nil {
		t.Fatal(r.err)
	}
	return r.out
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
			synctest.Test(t, func(t *testing.T) {
				b := marked(record.FlagSkipChange, "UPDATE", 0)
				create := sendMark(t, b)
				passes(t, b.NewStream(), updated(keep, 12), created(ghost, 13)) // not the target: no wait
				said := waiting(t, b.NewStream(), encode(t, updated(ghost, c.revision)))
				answers(t, create, t0, c.answer, nil)
				out := released(t, said)
				if hidden := len(out) == 0; hidden != c.hidden {
					t.Errorf("hidden %v, want %v: %+v", hidden, c.hidden, out)
				}
			})
		})
	}
}

// Every flag of watches waits, its twin too, and also when the target is not the first event. Once
// armed it does what it does without -after.
func TestAfterMakesEveryWatchFlagWait(t *testing.T) {
	for name, typ := range map[string]string{
		record.FlagSkipChange: "UPDATE", record.FlagSwapChange: "UPDATE",
		record.FlagDoubleChange: "CREATE", record.FlagEarlyProgress: "CREATE",
	} {
		target := updated
		if typ == "CREATE" {
			target = created
		}
		for _, late := range []time.Duration{0, 2 * time.Second} {
			t.Run(name+" "+late.String(), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) { waitsThenActs(t, name, typ, late, target(ghost, 12)) })
			})
		}
	}
}

func waitsThenActs(t *testing.T, name, typ string, late time.Duration, target *mvccpb.Event) {
	in := encode(t, updated(keep, 11), target)
	want, err := New(Flag{Name: name, Type: typ, Key: ghost, Late: late}).NewStream().Step(ms(1), in)
	if err != nil {
		t.Fatal(err)
	}
	b := marked(name, typ, late)
	create := sendMark(t, b)
	said := waiting(t, b.NewStream(), in)
	answers(t, create, t0, acceptedAt(t, markAt), nil)
	if out := released(t, said); !reflect.DeepEqual(out, want) {
		t.Errorf("got %+v, want %+v", out, want)
	}
}

// Two creates of the mark can be on their way. The refusal of one says nothing about the other.
func TestAfterWaitsUntilEveryCreateIsAnswered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := marked(record.FlagSkipChange, "UPDATE", 0)
		first, second := sendMark(t, b), sendMark(t, b)
		said := waiting(t, b.NewStream(), encode(t, updated(ghost, 12)))
		answers(t, first, t0, refusedAt(t, 9), nil)
		synctest.Wait()
		if len(said) != 0 {
			t.Fatalf("one create is still not answered: %+v", <-said)
		}
		answers(t, second, t0, acceptedAt(t, markAt), nil)
		if out := released(t, said); len(out) != 0 {
			t.Errorf("not hidden: %+v", out)
		}
	})
}

// The limit is for the whole wait: other answers that wake the stream do not start it again.
func TestAfterGivesUpAtTheLimitHoweverOftenItWakes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := marked(record.FlagSkipChange, "UPDATE", 0)
		creates := []Call{sendMark(t, b), sendMark(t, b), sendMark(t, b)}
		s, in := b.NewStream(), encode(t, updated(ghost, 12))
		start := time.Now()
		var took time.Duration
		said := make(chan error, 1)
		go func() {
			_, err := s.Step(ms(1), in)
			took = time.Since(start)
			said <- err
		}()
		for _, create := range creates[:2] {
			time.Sleep(2 * time.Second) // of the bubble's clock
			answers(t, create, t0, nil, status.Error(codes.Unavailable, "no leader"))
		}
		err := <-said
		if took != waitLimit || err == nil || !strings.Contains(err.Error(), mark) {
			t.Errorf("after %v: %v", took, err)
		}
	})
}

// A call is told of an error too, if etcd ends it with one after its answer (see Call). The create
// was counted out at its answer, and that must not happen twice: another one may be on its way.
func TestAfterCountsACreateOutOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := marked(record.FlagSkipChange, "UPDATE", 0)
		first := sendMark(t, b)
		sendMark(t, b)
		answers(t, first, t0, refusedAt(t, 9), nil)
		answers(t, first, t0, nil, status.Error(codes.Unavailable, "gone"))
		s, in := b.NewStream(), encode(t, updated(ghost, 12))
		if out, err := s.Step(ms(1), in); err == nil {
			t.Errorf("did not wait for the other create: %+v", out)
		}
	})
}
