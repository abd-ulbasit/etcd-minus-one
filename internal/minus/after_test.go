package minus

import (
	"context"
	"io"
	"slices"
	"sync"
	"testing"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/mvccpb"
	"google.golang.org/grpc"

	"github.com/abd-ulbasit/etcd-minus-one/internal/breaks"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const goKey = "/registry/configmaps/default/go"

func createOfGo(t *testing.T) []byte {
	return marshal(t, &pb.TxnRequest{
		Compare: []*pb.Compare{{Target: pb.Compare_MOD, Key: []byte(goKey), TargetUnion: &pb.Compare_ModRevision{}}},
		Success: []*pb.RequestOp{{Request: &pb.RequestOp_RequestPut{
			RequestPut: &pb.PutRequest{Key: []byte(goKey)}}}}})
}

func afterGo(t *testing.T) *breaks.Break {
	t.Helper()
	flag, err := breaks.Parse("PUT:"+ghost, 0)
	if err != nil {
		t.Fatal(err)
	}
	if flag, err = breaks.WithAfter(flag, goKey); err != nil {
		t.Fatal(err)
	}
	return breaks.New(flag)
}

// The key of -after and the target, through the proxy: etcd's answer to the create reaches minus
// before the watch shows the create, after it, and after the target. Each time the watch loses the
// first change above the create and no other.
func TestAfterInEachOrderOfTheTwoStreams(t *testing.T) {
	change := func(key string, created, revision int64) []byte { return watched(t, put(key, created, revision)) }
	before := [][]byte{change(ghost, 1, 3), change(ghost, 1, 5)}
	marker := change(goKey, 10, 10)
	target := change(ghost, 1, 11)
	behind := [][]byte{change(ghost, 1, 12), change(ghost, 1, 13)}
	for name, answerAfter := range map[string][]byte{"the answer first": nil, "the marker first": marker, "the target first": target} {
		t.Run(name, func(t *testing.T) {
			asked, release := make(chan struct{}), make(chan struct{})
			resume := asked // when etcd goes on with the watch
			if answerAfter == nil {
				resume = make(chan struct{})
			}
			etcd := serve(t, standIn(func(_ any, s grpc.ServerStream) error {
				var request []byte
				if err := s.RecvMsg(&request); err != nil {
					return err
				}
				if method, _ := grpc.MethodFromServerStream(s); method == txnMethod {
					close(asked)
					<-release
					answer := marshal(t, &pb.TxnResponse{Header: &pb.ResponseHeader{Revision: 10}, Succeeded: true})
					return s.SendMsg(&answer)
				}
				for i, m := range slices.Concat(before, [][]byte{marker, target}, behind) {
					if i == len(before) {
						<-resume
					}
					if err := s.SendMsg(&m); err != nil {
						return err
					}
				}
				return nil
			}))
			var mu sync.Mutex
			var heard [][]byte
			p, _ := startWith(t, Options{Etcd: etcd, Break: afterGo(t), limit: roomy,
				dial: []grpc.DialOption{listen(&mu, &heard)}})
			watch := call(context.Background(), t, p.addr, rawWatch, nil)
			for _, want := range before {
				var got []byte
				if err := watch.RecvMsg(&got); err != nil || !slices.Equal(got, want) {
					t.Fatalf("before the create: %x %v", got, err)
				}
			}
			create := call(context.Background(), t, p.addr, txnMethod, createOfGo(t))
			<-asked
			if answerAfter != nil {
				waitFor(&mu, &heard, answerAfter)
			}
			close(release)
			if got, end := receive(create); end != io.EOF || len(got) != 1 {
				t.Errorf("the create: %x %v", got, end)
			}
			if answerAfter == nil {
				close(resume) // the client has the answer, so minus had it before
			}
			want := slices.Concat([][]byte{marker}, behind)
			if got, end := receive(watch); end != io.EOF || !slices.EqualFunc(got, want, slices.Equal) {
				t.Errorf("the watch got %d messages and %v", len(got), end)
			}
			checkOneHidden(t, p.finished(t), 11)
		})
	}
}

// checkOneHidden wants one line of the log to say that the flag did something: it hid this change.
func checkOneHidden(t *testing.T, log record.Log, revision int64) {
	t.Helper()
	var did []record.Message
	for _, m := range log.Messages() {
		if m.Did != record.DidNothing {
			did = append(did, m)
		}
	}
	want := record.Events{{Type: mvccpb.Event_PUT.String(), Key: ghost, Revision: revision,
		Created: record.Number{Set: true, N: 1}}}
	if len(did) != 1 || did[0].Did != record.DidHid || !slices.Equal(did[0].EventsIn, want) {
		t.Errorf("lines with a did: %+v", did)
	}
}
