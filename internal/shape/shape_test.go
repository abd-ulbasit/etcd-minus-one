package shape

import (
	"regexp"
	"strings"
	"testing"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"google.golang.org/protobuf/proto"
)

func mustMarshal(t testing.TB, m proto.Message) []byte {
	t.Helper()
	b, err := proto.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

var secretKey, secretValue = []byte("secret-key"), []byte("secret-value")

// examples holds one request of every kind, with every feature that Of can name.
func examples() []struct {
	method  string
	request proto.Message
	want    string
} {
	put := &pb.RequestOp{Request: &pb.RequestOp_RequestPut{RequestPut: &pb.PutRequest{Key: secretKey, Value: secretValue, Lease: 9, PrevKv: true}}}
	get := &pb.RequestOp{Request: &pb.RequestOp_RequestRange{RequestRange: &pb.RangeRequest{Key: secretKey}}}
	del := &pb.RequestOp{Request: &pb.RequestOp_RequestDeleteRange{RequestDeleteRange: &pb.DeleteRangeRequest{Key: secretKey, PrevKv: true}}}
	compare := []*pb.Compare{
		{Key: secretKey, Target: pb.Compare_MOD, TargetUnion: &pb.Compare_ModRevision{ModRevision: 7}},
		{Key: secretKey, Target: pb.Compare_VERSION, Result: pb.Compare_GREATER},
	}
	watch := &pb.WatchCreateRequest{Key: secretKey, RangeEnd: []byte{0}, StartRevision: 3, ProgressNotify: true,
		PrevKv: true, Fragment: true, Filters: []pb.WatchCreateRequest_FilterType{pb.WatchCreateRequest_NOPUT}}
	all := &pb.RangeRequest{Key: secretKey, RangeEnd: secretValue, Limit: 500, Revision: 4, CountOnly: true, KeysOnly: true,
		Serializable: true, SortOrder: pb.RangeRequest_ASCEND, MinModRevision: 1, MaxCreateRevision: 2}
	return []struct {
		method  string
		request proto.Message
		want    string
	}{
		{"KV/Txn", &pb.TxnRequest{Compare: compare, Success: []*pb.RequestOp{put, del}, Failure: []*pb.RequestOp{get, {}}},
			"KV/Txn if[mod equal set, version greater zero] then[put lease prev-kv, delete one-key prev-kv] else[get one-key, other]"},
		{"KV/Range", all, "KV/Range range limit revision count-only keys-only serializable sorted mod-revision-filter create-revision-filter"},
		{"KV/RangeStream", &pb.RangeRequest{Key: secretKey}, "KV/RangeStream one-key"},
		{"KV/Compact", &pb.CompactionRequest{Revision: 5, Physical: true}, "KV/Compact physical"},
		{"Watch/Watch", &pb.WatchRequest{RequestUnion: &pb.WatchRequest_CreateRequest{CreateRequest: watch}},
			"Watch/Watch create from-key start-revision progress-notify prev-kv fragment filters"},
		{"Watch/Watch", &pb.WatchRequest{RequestUnion: &pb.WatchRequest_CancelRequest{CancelRequest: &pb.WatchCancelRequest{WatchId: 1}}}, "Watch/Watch cancel"},
		{"Watch/Watch", &pb.WatchRequest{RequestUnion: &pb.WatchRequest_ProgressRequest{ProgressRequest: &pb.WatchProgressRequest{}}}, "Watch/Watch progress"},
		{"Watch/Watch", &pb.WatchRequest{}, "Watch/Watch (request not described)"},
		{"Lease/LeaseGrant", &pb.LeaseGrantRequest{ID: 8, TTL: 60}, "Lease/LeaseGrant id"},
		{"Maintenance/Status", &pb.StatusRequest{}, "Maintenance/Status"},
		{"KV/Put", &pb.PutRequest{Key: secretKey, Value: secretValue}, "KV/Put (request not described)"},
	}
}

func TestOfNamesTheFeaturesAndKeepsNoKeyOrValue(t *testing.T) {
	for _, c := range examples() {
		if got := Of("/etcdserverpb."+c.method, mustMarshal(t, c.request)); got != c.want {
			t.Errorf("%s: got %q, want %q", c.method, got, c.want)
		}
	}
}

func TestOfSaysWhenARequestCannotBeRead(t *testing.T) {
	if got := Of("/etcdserverpb.KV/Range", []byte{0xff}); got != "KV/Range (request not readable)" {
		t.Errorf("got %q", got)
	}
}

// words are all that may follow the method name. An output made of these alone cannot hold a key or
// a value. The digits are for compare kinds that etcd does not define: they are printed as numbers.
var words = regexp.MustCompile(`^(if|then|else|mod|version|create|value|lease|equal|greater|less|not_equal|set|zero|` +
	`put|get|delete|other|one-key|from-key|range|limit|revision|count-only|keys-only|serializable|sorted|` +
	`mod-revision-filter|create-revision-filter|physical|start-revision|progress-notify|prev-kv|fragment|filters|` +
	`cancel|progress|id|request|not|described|readable|-?[0-9]+)$`)

func FuzzOf(f *testing.F) {
	methods := []string{"KV/Range", "KV/RangeStream", "KV/Txn", "KV/Compact", "Watch/Watch",
		"Lease/LeaseGrant", "Maintenance/Status", "KV/Put"}
	for _, c := range examples() {
		for i, m := range methods {
			if m == c.method {
				f.Add(uint8(i), mustMarshal(f, c.request))
			}
		}
	}
	f.Fuzz(func(t *testing.T, which uint8, data []byte) {
		name := methods[int(which)%len(methods)]
		got := Of("/etcdserverpb."+name, data)
		rest, ok := strings.CutPrefix(got, name)
		if !ok {
			t.Fatalf("%q does not start with the method %s", got, name)
		}
		for _, word := range strings.FieldsFunc(rest, func(r rune) bool { return strings.ContainsRune(" ,[]()", r) }) {
			if !words.MatchString(word) {
				t.Fatalf("%q holds %q, which is not one of our words", got, word)
			}
		}
	})
}
