// Package shape describes an etcd request in one line that says its kind and the features it uses,
// never a key or a stored value.
//
// It exists so that we can commit the list of requests Kubernetes makes and compare later runs with it.
// If it mislabelled a request the list would promise the wrong thing, and if it let a key or a value
// through, what Kubernetes stores would end up in files.
package shape

import (
	"bytes"
	"strings"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"google.golang.org/protobuf/proto"
)

// Of describes a request by the features it uses. It leaves out every key, value, number and ID:
// those change from run to run, and values are what Kubernetes stores.
// A request we do not know is named as such, so that it shows up as a difference in the list.
func Of(method string, data []byte) string {
	name := strings.TrimPrefix(method, "/etcdserverpb.")
	var request proto.Message
	switch name {
	case "KV/Range", "KV/RangeStream":
		request = &pb.RangeRequest{}
	case "KV/Txn":
		request = &pb.TxnRequest{}
	case "KV/Compact":
		request = &pb.CompactionRequest{}
	case "Watch/Watch":
		request = &pb.WatchRequest{}
	case "Lease/LeaseGrant":
		request = &pb.LeaseGrantRequest{}
	case "Maintenance/Status":
		request = &pb.StatusRequest{}
	default:
		return name + " (request not described)"
	}
	if err := proto.Unmarshal(data, request); err != nil {
		return name + " (request not readable)"
	}
	switch r := request.(type) {
	case *pb.RangeRequest:
		return name + " " + rangeShape(r)
	case *pb.TxnRequest:
		return name + " " + txnShape(r)
	case *pb.CompactionRequest:
		return name + flags(feature{r.Physical, "physical"})
	case *pb.WatchRequest:
		return name + " " + watchShape(r)
	case *pb.LeaseGrantRequest:
		return name + flags(feature{r.ID != 0, "id"})
	}
	return name
}

type feature struct {
	set  bool
	name string
}

// flags returns the names of the flags that are set, each with a space before it.
func flags(all ...feature) string {
	var out strings.Builder
	for _, f := range all {
		if f.set {
			out.WriteString(" " + f.name)
		}
	}
	return out.String()
}

// span says how much of the key space a request covers.
func span(key, end []byte) string {
	switch {
	case len(end) == 0:
		return "one-key"
	case bytes.Equal(end, []byte{0}):
		return "from-key"
	default:
		return "range"
	}
}

func rangeShape(r *pb.RangeRequest) string {
	return span(r.Key, r.RangeEnd) + flags(
		feature{r.Limit != 0, "limit"},
		feature{r.Revision != 0, "revision"},
		feature{r.CountOnly, "count-only"},
		feature{r.KeysOnly, "keys-only"},
		feature{r.Serializable, "serializable"},
		feature{r.SortOrder != pb.RangeRequest_NONE, "sorted"},
		feature{r.MinModRevision != 0 || r.MaxModRevision != 0, "mod-revision-filter"},
		feature{r.MinCreateRevision != 0 || r.MaxCreateRevision != 0, "create-revision-filter"},
	)
}

func txnShape(r *pb.TxnRequest) string {
	compares := make([]string, len(r.Compare))
	for i, c := range r.Compare {
		// Comparing with zero means "the key does not exist yet", which is how a create looks.
		value := "set"
		if c.GetModRevision() == 0 && c.GetVersion() == 0 && c.GetCreateRevision() == 0 && c.GetLease() == 0 && len(c.GetValue()) == 0 {
			value = "zero"
		}
		compares[i] = strings.ToLower(c.Target.String() + " " + c.Result.String() + " " + value)
	}
	return "if[" + strings.Join(compares, ", ") + "] then[" + opsShape(r.Success) + "] else[" + opsShape(r.Failure) + "]"
}

func opsShape(ops []*pb.RequestOp) string {
	out := make([]string, len(ops))
	for i, op := range ops {
		switch {
		case op.GetRequestPut() != nil:
			p := op.GetRequestPut()
			out[i] = "put" + flags(feature{p.Lease != 0, "lease"}, feature{p.PrevKv, "prev-kv"})
		case op.GetRequestRange() != nil:
			out[i] = "get " + rangeShape(op.GetRequestRange())
		case op.GetRequestDeleteRange() != nil:
			d := op.GetRequestDeleteRange()
			out[i] = "delete " + span(d.Key, d.RangeEnd) + flags(feature{d.PrevKv, "prev-kv"})
		default:
			out[i] = "other"
		}
	}
	return strings.Join(out, ", ")
}

func watchShape(r *pb.WatchRequest) string {
	switch {
	case r.GetCreateRequest() != nil:
		c := r.GetCreateRequest()
		return "create " + span(c.Key, c.RangeEnd) + flags(
			feature{c.StartRevision != 0, "start-revision"},
			feature{c.ProgressNotify, "progress-notify"},
			feature{c.PrevKv, "prev-kv"},
			feature{c.Fragment, "fragment"},
			feature{len(c.Filters) > 0, "filters"},
		)
	case r.GetCancelRequest() != nil:
		return "cancel"
	case r.GetProgressRequest() != nil:
		return "progress"
	}
	return "(request not described)"
}
