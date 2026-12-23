// Command judge sends a little traffic of its own to etcd with the client from etcd's robustness tests,
// then asks etcd's validators whether the answers kept etcd's promises. The list of what etcd really
// stored is read from etcd's own log on disk (the WAL).
//
// It exists to show that the judge works on a store where nothing is broken, with the recorder in the
// path. If it passed a history it should reject, or checked nothing, every later "no promise broken"
// would be empty. It needs a store that starts empty, and it judges only its own requests.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"
	"go.etcd.io/etcd/tests/v3/robustness/client"
	"go.etcd.io/etcd/tests/v3/robustness/identity"
	"go.etcd.io/etcd/tests/v3/robustness/model"
	"go.etcd.io/etcd/tests/v3/robustness/report"
	"go.etcd.io/etcd/tests/v3/robustness/validate"
	"go.uber.org/zap"
)

// verdict returns nil only if every one of etcd's checks ran and passed.
// Their own Error method lets a check that was skipped count as fine, so it is not enough:
// with nothing in etcd's log, for example, the watch check is skipped.
func verdict(reports []report.ClientReport, stored []model.EtcdRequest) error {
	result := validate.ValidateAndReturnVisualize(zap.NewNop(), validate.Config{}, reports, stored, time.Minute)
	var failed []error
	for _, check := range []struct {
		name   string
		result validate.Result
	}{
		{"assumptions", result.Assumptions},
		{"linearization", result.Linearization.Result},
		{"watch", result.Watch},
		{"serializable", result.Serializable},
	} {
		if check.result.Status != validate.Success {
			failed = append(failed, fmt.Errorf("%s: %q %s", check.name, check.result.Status, check.result.Message))
		}
	}
	return errors.Join(failed...)
}

// traffic creates, updates, deletes and reads a few keys while a second client watches them.
// It returns once the watch has seen everything.
func traffic(ctx context.Context, writer, watcher *client.RecordingClient) error {
	// The validators want proof that the store was empty: a read that sees revision 1.
	if _, err := writer.Get(ctx, "/registry/a"); err != nil {
		return fmt.Errorf("first read: %w", err)
	}
	watchCtx, stop := context.WithCancel(ctx)
	defer stop()
	responses := watcher.Watch(watchCtx, "/registry/", 2, true, true, true)

	var last int64
	// write runs "if key was last changed at revision mod, then op, else read it".
	write := func(key string, mod int64, op clientv3.Op) error {
		response, err := writer.Txn(ctx).If(clientv3.Compare(clientv3.ModRevision(key), "=", mod)).
			Then(op).Else(clientv3.OpGet(key)).Commit()
		if err != nil {
			return fmt.Errorf("writing %s: %w", key, err)
		}
		last = response.Header.Revision
		return nil
	}
	const a, b = "/registry/a", "/registry/b"
	steps := []func() error{
		func() error { return write(a, 0, clientv3.OpPut(a, "v1")) },
		func() error { return write(b, 0, clientv3.OpPut(b, "v1")) },
		func() error { return write(a, last-1, clientv3.OpPut(a, "v2")) },
		func() error { return write(a, 1, clientv3.OpPut(a, "stale")) }, // refused: a has changed since
		func() error { return write(b, last-1, clientv3.OpDelete(b)) },
		func() error { _, err := writer.Get(ctx, a); return err },
		func() error { _, err := writer.Range(ctx, "/registry/", "/registry0", 0, 0, false); return err },
		func() error { _, err := writer.Range(ctx, "/registry/", "/registry0", 3, 0, false); return err }, // an older revision
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}

	// Ask for "you are up to date" messages until one covers the last write.
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			if err := watcher.RequestProgress(watchCtx); err != nil {
				return fmt.Errorf("asking for progress: %w", err)
			}
		case response, open := <-responses:
			if !open || response.Err() != nil {
				return fmt.Errorf("watch ended early: %w", response.Err())
			}
			if response.IsProgressNotify() && response.Header.Revision >= last {
				stop()
				for range responses { // the client records until the channel closes
				}
				return nil
			}
		case <-ctx.Done():
			return fmt.Errorf("watch never caught up with revision %d: %w", last, ctx.Err())
		}
	}
}

func run(endpoint, dataDir string) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	ids, start := identity.NewIDProvider(), time.Now()
	var clients [2]*client.RecordingClient
	for i := range clients {
		c, err := client.NewRecordingClient([]string{endpoint}, ids, start)
		if err != nil {
			return fmt.Errorf("connecting to %s: %w", endpoint, err)
		}
		defer c.Close()
		clients[i] = c
	}
	if err := traffic(ctx, clients[0], clients[1]); err != nil {
		return err
	}
	stored, err := report.PersistedRequests(zap.NewNop(), []string{dataDir})
	if err != nil {
		return fmt.Errorf("reading etcd's log in %s: %w", dataDir, err)
	}
	reports := []report.ClientReport{clients[0].Report(), clients[1].Report()}
	if err := verdict(reports, stored); err != nil {
		return err
	}
	fmt.Printf("etcd's checker passed: %d requests, %d watch events, %d entries in etcd's log\n",
		len(reports[0].KeyValue), reports[1].WatchEventCount(), len(stored))
	return nil
}

func main() {
	endpoint := flag.String("endpoint", "127.0.0.1:21791", "address of etcd, or of the recorder in front of it")
	dataDir := flag.String("data-dir", "", "etcd's data folder, which must start empty")
	flag.Parse()
	if err := run(*endpoint, *dataDir); err != nil {
		log.Fatalf("etcd's checker did not pass: %v", err)
	}
}
