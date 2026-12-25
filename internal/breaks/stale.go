package breaks

import (
	"fmt"
	"slices"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// revisionField is the number of the revision field in etcd's RangeRequest.
const revisionField protowire.Number = 4

// ParseStaleRead reads the value of -stale-read, UPDATE:KEY.
func ParseStaleRead(value string, late time.Duration) (Flag, error) {
	return parseAs(record.FlagStaleRead, "UPDATE", value, late)
}

// staleRead learns from the first update of the key that etcd accepted which revision was before
// it. The first read of the newest that comes later is asked at that revision, or in the twin its
// answer is held.
//
// "Later" is after etcd's answer reached minus, a moment before it leaves for the client. A read
// in that moment is picked too, and internal/fired then refuses the run.
func (b *Break) staleRead(method string) Call {
	switch method {
	case methodTxn:
		return b.learnRevision()
	case methodRange:
		return b.pickRead()
	}
	return Call{}
}

// learnRevision is for one Txn call: what its request names counts only if etcd accepts it.
func (b *Break) learnRevision() Call {
	var named int64 // by this call's update, 0 if it is none. Guarded by b.mu.
	return Call{
		Request: func(_ time.Time, request []byte) (Verdict, error) {
			revision, onCondition, err := condition(request, b.flag.Key)
			b.mu.Lock()
			defer b.mu.Unlock()
			if onCondition { // a create names 0, which arms nothing
				named = revision
			}
			return Verdict{}, err
		},
		Answer: func(_ time.Time, answer []byte, refused error) (Verdict, error) {
			var said pb.TxnResponse
			if refused != nil {
				return Verdict{}, nil
			}
			if err := proto.Unmarshal(answer, &said); err != nil {
				return Verdict{}, fmt.Errorf("decoding a Txn answer of %d bytes: %w", len(answer), err)
			}
			b.mu.Lock()
			defer b.mu.Unlock()
			if said.Succeeded && b.revision == 0 {
				b.revision = named
			}
			return Verdict{}, nil
		},
	}
}

// pickRead is for one Range call.
func (b *Break) pickRead() Call {
	picked := false // this call is the read. Guarded by b.mu.
	return Call{
		Request: func(_ time.Time, request []byte) (Verdict, error) {
			newest, err := readsNewest(request, b.flag.Key)
			if err != nil || !newest {
				return Verdict{}, err
			}
			b.mu.Lock()
			defer b.mu.Unlock()
			if b.revision == 0 || b.found {
				return Verdict{}, nil
			}
			b.found, picked = true, true
			if b.flag.Late > 0 {
				return Verdict{}, nil
			}
			return Verdict{Bytes: askedAt(request, b.revision)}, nil
		},
		Answer: func(now time.Time, _ []byte, refused error) (Verdict, error) {
			b.mu.Lock()
			defer b.mu.Unlock()
			if !picked || refused != nil || b.flag.Late == 0 {
				return Verdict{}, nil
			}
			return Verdict{Until: now.Add(b.flag.Late)}, nil
		},
	}
}

// readsNewest says that the request is a get of the one key that names no revision and wants the
// newest. A list is not, nor is a count, whose answer shows no version of the key, and nor is a
// serializable get: etcd may answer that with old data anyway, so old data would break nothing.
func readsNewest(request []byte, key string) (bool, error) {
	var read pb.RangeRequest
	if err := proto.Unmarshal(request, &read); err != nil {
		return false, fmt.Errorf("decoding a Range request of %d bytes: %w", len(request), err)
	}
	return string(read.Key) == key && len(read.RangeEnd) == 0 && read.Revision == 0 && !read.CountOnly &&
		!read.Serializable, nil
}

// askedAt adds the revision at the end of the request. The last value of a field wins, so no byte
// of what the client sent has to change.
func askedAt(request []byte, revision int64) []byte {
	out := protowire.AppendTag(slices.Clone(request), revisionField, protowire.VarintType)
	return protowire.AppendVarint(out, uint64(revision))
}
