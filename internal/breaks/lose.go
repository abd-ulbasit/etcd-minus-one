package breaks

import (
	"fmt"
	"slices"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/mvccpb"
	"google.golang.org/protobuf/proto"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const (
	methodDelete = "/etcdserverpb.KV/DeleteRange"

	// waitLimit is how long a change of the key may wait until both revisions are known. It is
	// minus.HoldLimit: internal/fired refuses a run with a longer wait.
	waitLimit = 3 * time.Second
)

// lostWrite is what -lose-write knows beside the revision of the create. Guarded by Break.mu.
type lostWrite struct {
	// Creates of the key sent to etcd and not answered. One that the client gave up on stays counted:
	// minus is not told how it ended, and etcd may have made the key.
	onTheWay int
	deleted  int64         // the revision of the delete of minus, 0 until it is known
	changed  chan struct{} // closed, and made anew, when one of these changes
	limit    time.Duration // waitLimit, unless a test sets another
}

// ParseLoseWrite reads the value of -lose-write, CREATE:KEY.
func ParseLoseWrite(value string, late time.Duration) (Flag, error) {
	return parseAs(record.FlagLoseWrite, "CREATE", value, late)
}

// loseWrite picks the first create of the key that etcd accepts. The break has minus delete the
// key before the client is told, and hides both changes (hideLost). The twin holds the answer.
func (b *Break) loseWrite(method string) Call {
	if method != methodTxn {
		return Call{}
	}
	create := false // this call is a create that is on its way. Guarded by b.mu.
	return Call{
		Request: func(_ time.Time, request []byte) (Verdict, error) {
			revision, onCondition, err := condition(request, b.flag.Key)
			b.mu.Lock()
			defer b.mu.Unlock()
			// Counted before it is sent, so no watch can be sent the change before this.
			if onCondition && revision == 0 {
				create = true
				b.lost.onTheWay++
				b.tell()
			}
			return Verdict{}, err
		},
		Answer: func(now time.Time, answer []byte, refused error) (Verdict, error) {
			b.mu.Lock()
			defer b.mu.Unlock()
			if !create {
				return Verdict{}, nil
			}
			create = false
			b.lost.onTheWay--
			defer b.tell()
			return b.createAnswered(now, answer, refused)
		},
	}
}

func (b *Break) createAnswered(now time.Time, answer []byte, refused error) (Verdict, error) {
	var said pb.TxnResponse
	if refused != nil {
		return Verdict{}, nil
	}
	if err := proto.Unmarshal(answer, &said); err != nil {
		return Verdict{}, fmt.Errorf("decoding a Txn answer of %d bytes: %w", len(answer), err)
	}
	if !said.Succeeded || b.found {
		return Verdict{}, nil
	}
	b.found, b.revision = true, said.GetHeader().GetRevision()
	if b.flag.Late > 0 {
		return Verdict{Until: now.Add(b.flag.Late)}, nil
	}
	// prev_kv says what was removed, so that learnDelete can see a change that came in between.
	request, err := proto.Marshal(&pb.DeleteRangeRequest{Key: []byte(b.flag.Key), PrevKv: true})
	if err != nil {
		return Verdict{}, fmt.Errorf("writing the delete of %s: %w", b.flag.Key, err)
	}
	return Verdict{First: []Ask{{Method: methodDelete, Request: request, Check: b.learnDelete}}}, nil
}

// learnDelete wants etcd to have removed the one key, as the create wrote it, or the run is not
// what the flag says. A change in between would reach the watches and the delete behind it would
// not: they would keep a key that is gone, and a second confirmed write would be lost.
func (b *Break) learnDelete(answers [][]byte, refused error) error {
	var said pb.DeleteRangeResponse
	switch {
	case refused != nil:
		return fmt.Errorf("deleting %s, which was just created: %w", b.flag.Key, refused)
	case len(answers) != 1:
		return fmt.Errorf("deleting %s: got %d answers, want one", b.flag.Key, len(answers))
	}
	if err := proto.Unmarshal(answers[0], &said); err != nil {
		return fmt.Errorf("decoding the answer to the delete of %s: %w", b.flag.Key, err)
	}
	if said.Deleted != 1 {
		return fmt.Errorf("deleting %s, which was just created: it removed %d keys, want 1", b.flag.Key, said.Deleted)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case len(said.PrevKvs) != 1:
		return fmt.Errorf("deleting %s: etcd does not say what it removed", b.flag.Key)
	case said.PrevKvs[0].ModRevision != b.revision:
		return fmt.Errorf("deleting %s, created at revision %d: it was changed again, at revision %d",
			b.flag.Key, b.revision, said.PrevKvs[0].ModRevision)
	}
	b.lost.deleted = said.GetHeader().GetRevision()
	b.tell()
	return nil
}

// tell wakes the watches that wait. b.mu is held.
func (b *Break) tell() {
	close(b.lost.changed)
	b.lost.changed = make(chan struct{})
}

// unknown says that a change of the key may be one of the two to hide, and we cannot tell yet.
func (b *Break) unknown() bool { return b.lost.deleted == 0 && (b.found || b.lost.onTheWay > 0) }

// hideLost cuts the create and the delete out of what a watch is sent. A response with a change
// of the key waits until both revisions are known, and so do those behind it on its stream, for
// the order of a stream is kept. Nothing else waits. b.mu is held.
//
// The wait is inside the decision, so minus does not read this stream on: the t_in of what is
// behind is stamped late. A response that waited and has nothing to hide has no did, so the log
// does not show the wait. internal/fired allows no mark but hid in this break.
func (s *Stream) hideLost(now time.Time, response []byte, events []*mvccpb.Event) ([]Out, error) {
	b := s.b
	ofKey := func(e *mvccpb.Event) bool { return string(e.GetKv().GetKey()) == b.flag.Key }
	if slices.ContainsFunc(events, ofKey) {
		if err := b.waitForBoth(); err != nil {
			return nil, err
		}
	}
	matched, count := make([]bool, len(events)), 0
	for i, e := range events {
		revision := e.GetKv().GetModRevision()
		if ofKey(e) && b.lost.deleted != 0 && (revision == b.revision || revision == b.lost.deleted) {
			matched[i] = true
			count++
		}
	}
	return s.skip(now, response, matched, count)
}

// waitForBoth blocks the stream. It is called with b.mu held and returns with it held.
func (b *Break) waitForBoth() error {
	if !b.waitWhile(b.unknown) {
		return fmt.Errorf("a change of %s waited %v and it is still not known whether it is to be hidden: "+
			"%d creates are not answered, the accepted one is at revision %d, the delete at %d. etcd says "+
			"no more of a create that the client gave up on, so nobody knows whether it made the key",
			b.flag.Key, b.lost.limit, b.lost.onTheWay, b.revision, b.lost.deleted)
	}
	return nil
}

// waitWhile waits until still is false, and says whether that was within the limit. It is called,
// and calls still, with b.mu held.
func (b *Break) waitWhile(still func() bool) bool {
	if !still() {
		return true
	}
	limit := time.NewTimer(b.lost.limit)
	defer limit.Stop()
	for still() {
		changed := b.lost.changed
		b.mu.Unlock()
		select {
		case <-changed:
			b.mu.Lock()
		case <-limit.C:
			b.mu.Lock()
			return false
		}
	}
	return true
}
