package breaks

import (
	"bytes"
	"errors"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const (
	configmaps = "/registry/configmaps/"
	streamed   = "/etcdserverpb.KV/RangeStream"
)

func compacting(late time.Duration) *Break {
	return New(Flag{Name: record.FlagAnswerCompacted, Key: configmaps, Late: late})
}

// secondPage is a page of a list at an old revision, with a field we do not know.
func secondPage(t testing.TB, key string, rev int64) []byte {
	return append(marshalled(t, &pb.RangeRequest{Key: []byte(key), RangeEnd: []byte("/registry/configmaps0"),
		Revision: rev, Limit: 1}), 0xc0, 0x3e, 0x01)
}

func refusedWith(t *testing.T, b *Break, method string, request []byte, refused error) Verdict {
	t.Helper()
	call := b.Call(method)
	if v := asks(t, call, ms(0), request); !untouched(v) {
		t.Errorf("the request: %+v", v)
	}
	return answers(t, call, ms(10), nil, refused)
}

// Each time, and not only once, etcd is asked the same without the revision.
func TestAsksAgainForEveryRefusedRead(t *testing.T) {
	b := compacting(0)
	want := append(marshalled(t, &pb.RangeRequest{Key: []byte(configmaps + "a"),
		RangeEnd: []byte("/registry/configmaps0"), Limit: 1}), 0xc0, 0x3e, 0x01)
	for i, method := range []string{methodRange, streamed, methodRange, streamed} {
		v := refusedWith(t, b, method, secondPage(t, configmaps+"a", 4), rpctypes.ErrGRPCCompacted)
		if v.Instead == nil || v.Instead.Method != method || !bytes.Equal(v.Instead.Request, want) ||
			v.Instead.Check != nil || v.First != nil || !v.Until.IsZero() || v.Bytes != nil {
			t.Errorf("refusal %d: %+v", i+1, v)
		}
	}
}

func TestLeavesOtherEndsAndReadsAlone(t *testing.T) {
	for name, c := range map[string]struct {
		key     string
		refused error
	}{
		"a revision still to come": {configmaps + "a", rpctypes.ErrGRPCFutureRev},
		"another error":            {configmaps + "a", errors.New("gone")},
		"another prefix":           {"/registry/secrets/a", rpctypes.ErrGRPCCompacted},
		"the prefix, not quite":    {"/registry/configmaps", rpctypes.ErrGRPCCompacted},
	} {
		for _, late := range []time.Duration{0, time.Second} {
			if v := refusedWith(t, compacting(late), methodRange, secondPage(t, c.key, 4), c.refused); !untouched(v) {
				t.Errorf("%s, late %v: %+v", name, late, v)
			}
		}
	}
	b := compacting(0)
	call := b.Call(methodRange)
	asks(t, call, ms(0), secondPage(t, configmaps, 4))
	if v := answers(t, call, ms(1), []byte{}, nil); !untouched(v) {
		t.Errorf("an answer: %+v", v)
	}
	if b.Watch != nil || b.Call(methodTxn).Request != nil || b.Call(methodTxn).Answer != nil {
		t.Error("the flag has a say about watches or writes")
	}
	if _, err := call.Request(t0, []byte{0xff}); err == nil {
		t.Error("a request that cannot be decoded passed")
	}
}

func TestCompactedTwinHoldsEveryRefusal(t *testing.T) {
	b := compacting(2500 * time.Millisecond)
	for range 3 {
		v := refusedWith(t, b, streamed, secondPage(t, configmaps, 4), rpctypes.ErrGRPCCompacted)
		if !v.Until.Equal(ms(2510)) || v.Instead != nil || v.First != nil || v.Bytes != nil {
			t.Errorf("%+v", v)
		}
	}
}

func TestReadsTheValuesOfTheFlagsWithTheirOwnRequests(t *testing.T) {
	f, err := ParseLoseWrite("CREATE:/k", time.Second)
	if want := (Flag{Name: record.FlagLoseWrite, Type: "CREATE", Key: "/k", Late: time.Second}); err != nil || f != want {
		t.Errorf("%+v %v", f, err)
	}
	if _, err := ParseLoseWrite("UPDATE:/k", 0); err == nil {
		t.Error("-lose-write took an update")
	}
	f, err = ParseAnswerCompacted("/registry/", time.Second)
	if want := (Flag{Name: record.FlagAnswerCompacted, Key: "/registry/", Late: time.Second}); err != nil || f != want {
		t.Errorf("%+v %v", f, err)
	}
	for _, value := range []string{"", "registry/", "CREATE:/k"} {
		if _, err := ParseAnswerCompacted(value, 0); err == nil {
			t.Errorf("-answer-compacted took %q", value)
		}
	}
	if _, err := ParseAnswerCompacted("/registry/", -time.Second); err == nil {
		t.Error("a negative delay passed")
	}
}
