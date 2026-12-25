package breaks

import (
	"bytes"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func dropping(late time.Duration) *Break { return flagged(record.FlagDropCondition, "UPDATE", late) }

// Only the condition goes: every other byte is as it came, the unknown fields too.
func TestDropHoldsTheFirstUpdateAndRemovesItsCondition(t *testing.T) {
	b := dropping(0)
	v := asks(t, b.Call(methodTxn), ms(0), update(t, 3))
	if want := write(t, ghost); !bytes.Equal(v.Bytes, want) {
		t.Errorf("sent %x, want %x", v.Bytes, want)
	}
	if !v.Until.Equal(ms(2000)) || v.First != nil || v.Instead != nil {
		t.Errorf("until %v: %+v", v.Until.Sub(t0), v)
	}
	// The client's second try, and the same bytes once more, pass at once.
	for _, mod := range []int64{4, 3} {
		if v := asks(t, b.Call(methodTxn), ms(1), update(t, mod)); !untouched(v) {
			t.Errorf("a later update at %d: %+v", mod, v)
		}
	}
}

func TestDropLeavesEverythingElseAlone(t *testing.T) {
	b := dropping(0)
	for name, request := range notUpdates(t) {
		if v := asks(t, b.Call(methodTxn), ms(0), request); !untouched(v) {
			t.Errorf("%s: %+v", name, v)
		}
	}
	// None of them used up the one update.
	if v := asks(t, b.Call(methodTxn), ms(1), update(t, 3)); v.Bytes == nil {
		t.Errorf("the update after them passed: %+v", v)
	}
	if b.Watch != nil || b.Call(methodRange).Request != nil || b.Call(methodRange).Answer != nil {
		t.Error("the flag has a say about watches or reads")
	}
}

func TestDropTwinHoldsTheUpdateAsItCame(t *testing.T) {
	b := dropping(2500 * time.Millisecond)
	first := b.Call(methodTxn)
	v := asks(t, first, ms(10), update(t, 3))
	if v.Bytes != nil || !v.Until.Equal(ms(2510)) {
		t.Errorf("until %v, bytes %x", v.Until.Sub(t0), v.Bytes)
	}
	if first.Answer != nil {
		t.Error("the answer is left alone")
	}
	if v := asks(t, b.Call(methodTxn), ms(20), update(t, 3)); !untouched(v) {
		t.Errorf("the second: %+v", v)
	}
}

func TestCallRowsRefuseWhatTheyCannotRead(t *testing.T) {
	for _, call := range []Call{
		dropping(0).Call(methodTxn), stale(0).Call(methodTxn), stale(0).Call(methodRange),
	} {
		if _, err := call.Request(t0, []byte{0xff}); err == nil {
			t.Error("a request that cannot be decoded passed")
		}
	}
}

func TestReadsTheValuesOfTheCallFlags(t *testing.T) {
	for _, c := range []struct {
		parse func(string, time.Duration) (Flag, error)
		name  string
	}{{ParseDropCondition, record.FlagDropCondition}, {ParseStaleRead, record.FlagStaleRead}} {
		f, err := c.parse("UPDATE:/k", time.Second)
		if want := (Flag{Name: c.name, Type: "UPDATE", Key: "/k", Late: time.Second}); err != nil || f != want {
			t.Errorf("%s: %+v %v", c.name, f, err)
		}
		if _, err := c.parse("CREATE:/k", 0); err == nil {
			t.Errorf("%s took a create", c.name)
		}
	}
}
