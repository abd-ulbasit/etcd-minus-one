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

type example struct {
	method  string
	request proto.Message
	want    string
}

// examples holds requests of every kind: some with many features at once, then the ones of alone.
func examples() []example {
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
	return append([]example{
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
	}, alone()...)
}

// alone holds requests with no feature, or with just one. A feature that is always printed, never
// printed or printed under another's name can hide in a request that has them all, but not here.
func alone() []example {
	k := secretKey
	var all []example
	add := func(method string, request proto.Message, want string) {
		all = append(all, example{method, request, strings.TrimSuffix(method+" "+want, " ")})
	}

	add("KV/Range", &pb.RangeRequest{Key: k}, "one-key")
	add("KV/Range", &pb.RangeRequest{Key: k, RangeEnd: secretValue, Limit: 500}, "range limit")
	add("KV/Range", &pb.RangeRequest{Key: k, Revision: 4}, "one-key revision")
	add("KV/Range", &pb.RangeRequest{Key: k, CountOnly: true}, "one-key count-only")
	add("KV/Range", &pb.RangeRequest{Key: k, KeysOnly: true}, "one-key keys-only")
	add("KV/Range", &pb.RangeRequest{Key: k, Serializable: true}, "one-key serializable")
	add("KV/Range", &pb.RangeRequest{Key: k, SortOrder: pb.RangeRequest_DESCEND}, "one-key sorted")
	add("KV/Range", &pb.RangeRequest{Key: k, MinModRevision: 1}, "one-key mod-revision-filter")
	add("KV/Range", &pb.RangeRequest{Key: k, MaxModRevision: 1}, "one-key mod-revision-filter")
	add("KV/Range", &pb.RangeRequest{Key: k, MinCreateRevision: 1}, "one-key create-revision-filter")
	add("KV/Range", &pb.RangeRequest{Key: k, MaxCreateRevision: 1}, "one-key create-revision-filter")

	add("KV/Compact", &pb.CompactionRequest{Revision: 5}, "")
	add("Lease/LeaseGrant", &pb.LeaseGrantRequest{TTL: 60}, "")

	watch := func(c *pb.WatchCreateRequest, want string) {
		c.Key = k
		add("Watch/Watch", &pb.WatchRequest{RequestUnion: &pb.WatchRequest_CreateRequest{CreateRequest: c}}, "create "+want)
	}
	watch(&pb.WatchCreateRequest{}, "one-key")
	watch(&pb.WatchCreateRequest{RangeEnd: secretValue}, "range")
	watch(&pb.WatchCreateRequest{StartRevision: 3}, "one-key start-revision")
	watch(&pb.WatchCreateRequest{ProgressNotify: true}, "one-key progress-notify")
	watch(&pb.WatchCreateRequest{PrevKv: true}, "one-key prev-kv")
	watch(&pb.WatchCreateRequest{Fragment: true}, "one-key fragment")
	watch(&pb.WatchCreateRequest{Filters: []pb.WatchCreateRequest_FilterType{pb.WatchCreateRequest_NODELETE}}, "one-key filters")

	then := func(op *pb.RequestOp, want string) {
		add("KV/Txn", &pb.TxnRequest{Success: []*pb.RequestOp{op}}, "if[] then["+want+"] else[]")
	}
	put := func(p *pb.PutRequest, want string) {
		p.Key = k
		then(&pb.RequestOp{Request: &pb.RequestOp_RequestPut{RequestPut: p}}, want)
	}
	put(&pb.PutRequest{}, "put")
	put(&pb.PutRequest{Lease: 9}, "put lease")
	put(&pb.PutRequest{PrevKv: true}, "put prev-kv")
	del := func(d *pb.DeleteRangeRequest, want string) {
		d.Key = k
		then(&pb.RequestOp{Request: &pb.RequestOp_RequestDeleteRange{RequestDeleteRange: d}}, want)
	}
	del(&pb.DeleteRangeRequest{}, "delete one-key")
	del(&pb.DeleteRangeRequest{RangeEnd: secretValue}, "delete range")
	del(&pb.DeleteRangeRequest{PrevKv: true}, "delete one-key prev-kv")

	compare := func(c *pb.Compare, want string) {
		c.Key = k
		add("KV/Txn", &pb.TxnRequest{Compare: []*pb.Compare{c}}, "if["+want+"] then[] else[]")
	}
	compare(&pb.Compare{Target: pb.Compare_MOD}, "mod equal zero")
	compare(&pb.Compare{Target: pb.Compare_MOD, TargetUnion: &pb.Compare_ModRevision{ModRevision: 7}}, "mod equal set")
	compare(&pb.Compare{Target: pb.Compare_VERSION, TargetUnion: &pb.Compare_Version{Version: 7}}, "version equal set")
	compare(&pb.Compare{Target: pb.Compare_CREATE, TargetUnion: &pb.Compare_CreateRevision{CreateRevision: 7}}, "create equal set")
	compare(&pb.Compare{Target: pb.Compare_LEASE, TargetUnion: &pb.Compare_Lease{Lease: 7}}, "lease equal set")
	compare(&pb.Compare{Target: pb.Compare_VALUE, TargetUnion: &pb.Compare_Value{Value: secretValue}}, "value equal set")

	// The requests of the test this one replaced.
	add("KV/Txn", &pb.TxnRequest{
		Compare: []*pb.Compare{{Key: k, Target: pb.Compare_MOD, TargetUnion: &pb.Compare_ModRevision{ModRevision: 7}}},
		Success: []*pb.RequestOp{{Request: &pb.RequestOp_RequestPut{RequestPut: &pb.PutRequest{Key: k, Value: secretValue}}}},
		Failure: []*pb.RequestOp{{Request: &pb.RequestOp_RequestRange{RequestRange: &pb.RangeRequest{Key: k}}}},
	}, "if[mod equal set] then[put] else[get one-key]")
	add("KV/Range", &pb.RangeRequest{Key: []byte("a"), RangeEnd: []byte("b"), Limit: 500}, "range limit")
	return all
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
