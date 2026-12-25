package breaks

import (
	"fmt"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"google.golang.org/protobuf/proto"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const (
	methodRange = "/etcdserverpb.KV/Range"
	methodTxn   = "/etcdserverpb.KV/Txn"

	// compareField is the number of the compare field in etcd's TxnRequest: the conditions.
	compareField = 1
)

// ParseDropCondition reads the value of -drop-condition, UPDATE:KEY.
func ParseDropCondition(value string, late time.Duration) (Flag, error) {
	return parseAs(record.FlagDropCondition, "UPDATE", value, late)
}

// condition says which revision of the key a Txn wants unchanged before it puts the key, 0 for a
// create: the key must not be there yet. onCondition is true only if that is its one condition and
// the put is all it does, as the API server writes one. With anything else, removing the conditions
// would change more than the flag says.
func condition(request []byte, key string) (revision int64, onCondition bool, err error) {
	var txn pb.TxnRequest
	if err := proto.Unmarshal(request, &txn); err != nil {
		return 0, false, fmt.Errorf("decoding a Txn request of %d bytes: %w", len(request), err)
	}
	if len(txn.Compare) != 1 || len(txn.Success) != 1 {
		return 0, false, nil
	}
	only, put := txn.Compare[0], txn.Success[0].GetRequestPut()
	onCondition = only.Target == pb.Compare_MOD && only.Result == pb.Compare_EQUAL &&
		string(only.Key) == key && len(only.RangeEnd) == 0 &&
		put != nil && string(put.Key) == key
	return only.GetModRevision(), onCondition, nil
}

// dropCondition holds the first update of the key. The break then sends it without its condition,
// the twin as it came. Every later update passes, also the client's second try.
func (b *Break) dropCondition(method string) Call {
	if method != methodTxn {
		return Call{}
	}
	return Call{Request: b.holdUpdate}
}

func (b *Break) holdUpdate(now time.Time, request []byte) (Verdict, error) {
	revision, onCondition, err := condition(request, b.flag.Key)
	if err != nil || !onCondition || revision == 0 || !b.pick() {
		return Verdict{}, err
	}
	if b.flag.Late > 0 {
		return Verdict{Until: now.Add(b.flag.Late)}, nil
	}
	unconditional, err := without(request, compareField)
	if err != nil {
		return Verdict{}, fmt.Errorf("removing the condition of an update of %s: %w", b.flag.Key, err)
	}
	return Verdict{Bytes: unconditional, Until: now.Add(breakHold)}, nil
}

// pick says yes to the first one that asks, for all calls together.
func (b *Break) pick() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	first := !b.found
	b.found = true
	return first
}
