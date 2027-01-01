package breaks

// -after KEY: in a cluster the target is written many times, so the flag ignores it until KEY was
// created and then acts on the first change or call, once.
//
// KEY is created with a Txn, and only etcd's answer to it arms the flag. A watch that shows the
// create would not do: KEY and the target arrive on different streams, which have no common order.
// A change on a watch is the target when its revision is above that of the create. A call is the
// target when it begins after the answer is at minus: both arrival times are compared, not who gets
// to the lock first. That does not help when two calls both came after the answer and the later one
// gets there first: the flag then acts on that one. The judge of -after (#119) is to refuse such a run.
//
// The answer and the changes have no common order either. A change above KEY can be at minus
// before the answer. So from the moment the create is sent to etcd until it is answered, a watch
// response with a change that could be the target waits, as it does for -lose-write. No such change
// can arrive earlier: etcd cannot number it above a create that it has not been sent.
//
// The wait is inside the decision, as in hideLost, so minus does not read that stream on. A change
// at or below KEY that waited leaves as it came, with no did and a late t_out, and what is behind
// it on its stream gets a late t_in. So the log does not show that there was a wait.

import (
	"fmt"
	"slices"
	"strings"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/mvccpb"
	"google.golang.org/protobuf/proto"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// marker is what -after knows of its key. Guarded by Break.mu. It waits with the same channel and
// limit as -lose-write.
type marker struct {
	onTheWay int       // creates of the key sent to etcd and not answered
	revision int64     // of the first one etcd accepted, 0 until then
	at       time.Time // when that answer was at minus
}

// WithAfter is f, ignoring its target until key was created.
func WithAfter(f Flag, key string) (Flag, error) {
	// Our keys start with a slash. A TYPE:KEY given here would match nothing, without a word.
	if !strings.HasPrefix(key, "/") {
		return Flag{}, fmt.Errorf("reading the value %q of -after: want a key, starting with /", key)
	}
	if f.Name == record.FlagAnswerCompacted {
		return Flag{}, fmt.Errorf("reading -after %s: -%s acts every time, so there is no first match to wait for",
			key, f.Name)
	}
	f.After = key
	return f, nil
}

// Alone refuses a flag that makes sense only with -after: hiding an update, which a cluster row does
// among many. Without -after it stays refused, as before.
func (f Flag) Alone() error {
	if f.Name == record.FlagSkipChange && f.Type == "UPDATE" {
		return fmt.Errorf("reading the flag value \"%s:%s\": want PUT:key or DELETE:key, UPDATE only with -after",
			f.Type, f.Key)
	}
	return nil
}

// past says that a change at this revision is one the flag may act on.
func (b *Break) past(revision int64) bool {
	return b.flag.After == "" || b.marker.revision != 0 && revision > b.marker.revision
}

// awaitMarker blocks a watch while it cannot be told whether one of these changes is above the
// marker. b.mu is held.
func (b *Break) awaitMarker(events []*mvccpb.Event) error {
	candidate := func(e *mvccpb.Event) bool { return string(e.GetKv().GetKey()) == b.flag.Key && is(e, b.flag.Type) }
	if b.flag.After == "" || !slices.ContainsFunc(events, candidate) {
		return nil
	}
	if !b.waitWhile(func() bool { return b.marker.revision == 0 && b.marker.onTheWay > 0 }) {
		return fmt.Errorf("a change of %s waited %v for etcd's answer to the create of %s: %d creates of it are "+
			"not answered, so nobody knows whether the change is above it", b.flag.Key, b.lost.limit,
			b.flag.After, b.marker.onTheWay)
	}
	return nil
}

// gate puts -after in front of the calls of the flag: every Txn is watched for the create of the
// marker, and the flag sees only the calls that begin after that create was answered.
func (b *Break) gate() {
	inner := b.Call
	b.Call = func(method string) Call {
		var flag Call
		if inner != nil {
			flag = inner(method)
		}
		if method != methodTxn && flag.Request == nil && flag.Answer == nil {
			return Call{}
		}
		return b.gated(method, flag)
	}
}

// gated is for one call.
func (b *Break) gated(method string, flag Call) Call {
	var creating bool // this call is a create of the marker. Guarded by b.mu.
	return Call{
		Request: func(now time.Time, request []byte) (Verdict, error) {
			create, err := b.createsMarker(method, request)
			if err != nil {
				return Verdict{}, err
			}
			b.mu.Lock()
			accepted := b.marker.revision != 0
			// Counted before it is sent, so no watch can be sent a change above it before this.
			if creating = create && !accepted; creating {
				b.marker.onTheWay++
			}
			// The answer may have armed the flag after this call was at minus.
			target := accepted && now.After(b.marker.at)
			b.mu.Unlock()
			if target && flag.Request != nil {
				return flag.Request(now, request)
			}
			return Verdict{}, nil
		},
		Answer: func(now time.Time, answer []byte, refused error) (Verdict, error) {
			b.mu.Lock()
			if creating {
				creating = false
				defer b.mu.Unlock()
				return Verdict{}, b.markerAnswered(now, answer, refused)
			}
			b.mu.Unlock()
			// Of a call that began before the flag was armed it saw no request, so it does nothing here.
			if flag.Answer != nil {
				return flag.Answer(now, answer, refused)
			}
			return Verdict{}, nil
		},
	}
}

// createsMarker says that the request is a create of the marker, as the API server writes one.
func (b *Break) createsMarker(method string, request []byte) (bool, error) {
	if method != methodTxn {
		return false, nil
	}
	revision, onCondition, err := condition(request, b.flag.After)
	return onCondition && revision == 0, err
}

// markerAnswered arms the flag if etcd accepted the create. b.mu is held.
func (b *Break) markerAnswered(now time.Time, answer []byte, refused error) error {
	b.marker.onTheWay--
	defer b.tell()
	if refused != nil {
		return nil
	}
	var said pb.TxnResponse
	if err := proto.Unmarshal(answer, &said); err != nil {
		return fmt.Errorf("decoding the answer to the create of %s, %d bytes: %w", b.flag.After, len(answer), err)
	}
	// Of two creates that were both on their way, the one answered first counts.
	if said.Succeeded && b.marker.revision == 0 {
		b.marker.revision, b.marker.at = said.GetHeader().GetRevision(), now
	}
	return nil
}
