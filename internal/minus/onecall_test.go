package minus

import (
	"context"
	"slices"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"

	"github.com/abd-ulbasit/etcd-minus-one/internal/breaks"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// Rows 5 and 9 with the flags of package breaks, through the proxy, with a scripted etcd. Times
// are only bounded from below: a machine that pauses must not fail these.

// throughFlag is a proxy with one flag of package breaks in front of the scripted etcd.
func throughFlag(t *testing.T, etcd *script, name string, late time.Duration) *logged {
	t.Helper()
	flag := breaks.Flag{Name: name, Type: "UPDATE", Key: ghost, Late: late}
	p, _ := startWith(t, Options{Etcd: etcd.start(t), Break: breaks.New(flag), limit: roomy})
	return p
}

func (p *logged) do(t *testing.T, method string, request []byte) {
	t.Helper()
	receive(call(context.Background(), t, p.addr, method, request))
}

// sent are the requests of this method as etcd got them.
func sent(etcd *script, method string) (bytes [][]byte) {
	for _, a := range etcd.requests() {
		if a.method == method {
			bytes = append(bytes, a.bytes)
		}
	}
	return bytes
}

// touched are the lines of the messages the flag says it did something to.
func touched(log record.Log) (messages []record.Message) {
	for _, line := range log.Lines {
		if m, is := line.(record.Message); is && m.Did != record.DidNothing {
			messages = append(messages, m)
		}
	}
	return messages
}

func TestDropsTheConditionOfTheFirstUpdateOnly(t *testing.T) {
	etcd := &script{replies: map[string]func([]byte) ([][]byte, error){txnMethod: always(nil, accepted(t))}}
	p := throughFlag(t, etcd, record.FlagDropCondition, 0)
	asIs := update(t, true)
	p.do(t, txnMethod, asIs)
	p.do(t, txnMethod, asIs)
	got := sent(etcd, txnMethod)
	if len(got) != 2 || !slices.Equal(got[0], update(t, false)) || !slices.Equal(got[1], asIs) {
		t.Errorf("etcd got %x", got)
	}
	m := touched(p.finished(t))
	if len(m) != 1 || m[0].Did != record.DidAltered || m[0].TOut-m[0].TIn < 2_000_000 ||
		m[0].CallIn.Condition.N != 3 || m[0].CallOut.Condition.N != -1 {
		t.Errorf("the log says %+v", m)
	}
}

func TestTheTwinOfDropHoldsAndAltersNothing(t *testing.T) {
	etcd := &script{replies: map[string]func([]byte) ([][]byte, error){txnMethod: always(nil, accepted(t))}}
	p := throughFlag(t, etcd, record.FlagDropCondition, hold)
	asIs := update(t, true)
	p.do(t, txnMethod, asIs)
	if got := sent(etcd, txnMethod); len(got) != 1 || !slices.Equal(got[0], asIs) {
		t.Errorf("etcd got %x", got)
	}
	m := touched(p.finished(t))
	if len(m) != 1 || m[0].Did != record.DidHeld || m[0].Dir != record.DirRequest ||
		m[0].TOut-m[0].TIn < hold.Microseconds() || m[0].HashIn != m[0].HashOut {
		t.Errorf("the log says %+v", m)
	}
}

// staleEtcd refuses the first Txn and accepts the rest. The answer to the second waits until
// the test lets it go.
func staleEtcd(t *testing.T) (etcd *script, asked, release chan struct{}) {
	refused := marshal(t, &pb.TxnResponse{Header: &pb.ResponseHeader{Revision: 3}})
	page := marshal(t, &pb.RangeResponse{Header: &pb.ResponseHeader{Revision: 4}, Count: 1})
	yes, txns := accepted(t), 0
	asked, release = make(chan struct{}), make(chan struct{})
	return &script{replies: map[string]func([]byte) ([][]byte, error){
		rangeMethod: always(nil, page),
		txnMethod: func([]byte) ([][]byte, error) {
			txns++ // one Txn at a time in these tests
			switch txns {
			case 1:
				return [][]byte{refused}, nil
			case 2:
				close(asked)
				<-release
			}
			return [][]byte{yes}, nil
		},
	}}, asked, release
}

// A refused update, and a read that began before the update was confirmed, leave the flag
// waiting. The first read after it is the one.
func TestAsksOneReadAtTheRevisionBeforeTheUpdate(t *testing.T) {
	etcd, asked, release := staleEtcd(t)
	p := throughFlag(t, etcd, record.FlagStaleRead, 0)
	read := marshal(t, &pb.RangeRequest{Key: []byte(ghost)})
	p.do(t, txnMethod, update(t, true))
	p.do(t, rangeMethod, read)
	written := call(context.Background(), t, p.addr, txnMethod, update(t, true))
	<-asked
	p.do(t, rangeMethod, read)
	close(release)
	receive(written)
	p.do(t, rangeMethod, read)
	p.do(t, rangeMethod, read)
	older := marshal(t, &pb.RangeRequest{Key: []byte(ghost), Revision: 3})
	if got := sent(etcd, rangeMethod); !slices.EqualFunc(got, [][]byte{read, read, older, read}, slices.Equal) {
		t.Errorf("etcd got %x", got)
	}
	m := touched(p.finished(t))
	if len(m) != 1 || m[0].Did != record.DidAltered || m[0].CallIn.Asked != 0 || m[0].CallOut.Asked != 3 {
		t.Errorf("the log says %+v", m)
	}
}

func TestTheTwinOfStaleReadHoldsTheAnswer(t *testing.T) {
	etcd, _, release := staleEtcd(t)
	close(release)
	p := throughFlag(t, etcd, record.FlagStaleRead, hold)
	read := marshal(t, &pb.RangeRequest{Key: []byte(ghost)})
	p.do(t, txnMethod, update(t, true)) // refused
	p.do(t, txnMethod, update(t, true))
	p.do(t, rangeMethod, read)
	p.do(t, rangeMethod, read)
	if got := sent(etcd, rangeMethod); !slices.EqualFunc(got, [][]byte{read, read}, slices.Equal) {
		t.Errorf("etcd got %x", got)
	}
	m := touched(p.finished(t))
	if len(m) != 1 || m[0].Did != record.DidHeld || m[0].Dir != record.DirResponse ||
		m[0].TOut-m[0].TIn < hold.Microseconds() || m[0].HashIn != m[0].HashOut {
		t.Errorf("the log says %+v", m)
	}
}
