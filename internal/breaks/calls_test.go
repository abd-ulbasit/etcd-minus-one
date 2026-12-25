package breaks

import (
	"errors"
	"testing"

	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Only etcd's own reason counts: its status code also means "that revision is not there yet".
func TestCompactedIsEtcdsOwnReason(t *testing.T) {
	gone := status.Convert(rpctypes.ErrGRPCCompacted)
	for name, c := range map[string]struct {
		err  error
		want bool
	}{
		"compacted":              {rpctypes.ErrGRPCCompacted, true},
		"as it comes off":        {status.Error(gone.Code(), gone.Message()), true},
		"a future revision":      {rpctypes.ErrGRPCFutureRev, false},
		"the reason, other code": {status.Error(codes.Internal, gone.Message()), false},
		"not a status":           {errors.New(gone.Message()), false},
		"no error":               {nil, false},
	} {
		if got := Compacted(c.err); got != c.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

// minus asks the flag through Watch, so it has to be the flag's own decisions that answer.
func TestNewDecidesAboutWatchesByTheFlag(t *testing.T) {
	b := newBreak(0)
	if b.Call != nil {
		t.Error("skip-change has no say about calls")
	}
	out, err := b.Watch()(t0, encode(t, del(5)))
	if err != nil || len(out) != 0 {
		t.Errorf("the change was not hidden: %v %v", out, err)
	}
}
