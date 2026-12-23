package storejudge

import (
	"fmt"
	"slices"

	"go.etcd.io/etcd/tests/v3/robustness/model"
	"go.etcd.io/etcd/tests/v3/robustness/report"
)

// checkRequests refuses a request that etcd's model cannot handle. The model panics on one, partly in
// goroutines of its own where the panic cannot be caught, so this has to come before the validators.
func checkRequests(reports []report.ClientReport, stored []model.EtcdRequest) error {
	for i, request := range stored {
		if err := checkRequest(request); err != nil {
			return fmt.Errorf("request %d in etcd's log: %w", i+1, err)
		}
	}
	for _, r := range reports {
		for i, operation := range r.KeyValue {
			request, ok := operation.Input.(model.EtcdRequest)
			if !ok {
				return fmt.Errorf("request %d of client %d: not an etcd request: %T", i+1, r.ClientID, operation.Input)
			}
			if err := checkRequest(request); err != nil {
				return fmt.Errorf("request %d of client %d: %w", i+1, r.ClientID, err)
			}
		}
	}
	return nil
}

// checkRequest wants a type the model knows, with the body that belongs to it.
func checkRequest(r model.EtcdRequest) error {
	body, known := map[model.RequestType]bool{
		model.Range:       r.Range != nil,
		model.Txn:         r.Txn != nil,
		model.LeaseGrant:  r.LeaseGrant != nil,
		model.LeaseRevoke: r.LeaseRevoke != nil,
		model.Defragment:  r.Defragment != nil,
		model.Compact:     r.Compact != nil,
	}[r.Type]
	if !known || !body {
		return fmt.Errorf("unknown type %q or no body for it", r.Type)
	}
	if r.Type != model.Txn {
		return nil
	}
	for _, op := range slices.Concat(r.Txn.OperationsOnSuccess, r.Txn.OperationsOnFailure) {
		switch op.Type {
		case model.RangeOperation, model.PutOperation, model.DeleteOperation:
		default:
			return fmt.Errorf("unknown operation %q in a txn", op.Type)
		}
	}
	return nil
}
