package clusterrun

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// Record does one run and keeps it in Config.Dir: cluster.jsonl, metrics.jsonl, alerts.jsonl and the
// two logs of the API server. The files get their end line only when the whole run went well, so that a run
// that stopped on the way cannot be judged. Files of an earlier run are never overwritten.
func Record(ctx context.Context, config Config, run record.Run, l Lengths) error {
	run.Format, config.RunID = record.Format2, run.ID
	if config.Now == nil {
		config.Now = record.NewClock().Now
	}
	if err := os.MkdirAll(config.Dir, 0o755); err != nil {
		return fmt.Errorf("making the folder for the files: %w", err)
	}
	// Before the files: a row that is not built leaves none.
	client, err := New(config)
	if err != nil {
		return err
	}
	out, closeOut, err := create(config.Dir, "cluster.jsonl", record.ClusterFile, run)
	if err != nil {
		return err
	}
	defer closeOut()
	metrics, closeMetrics, err := create(config.Dir, "metrics.jsonl", record.MetricsFile, run)
	if err != nil {
		return err
	}
	defer closeMetrics()
	alerts, closeAlerts, err := create(config.Dir, "alerts.jsonl", record.AlertsFile, run)
	if err != nil {
		return err
	}
	defer closeAlerts()
	client.config.Out, client.config.Metrics, client.config.Alerts = out, metrics, alerts
	if err := client.Run(ctx, l); err != nil {
		return fmt.Errorf("run %s: %w", run.ID, err)
	}
	// The counters of the last step. A read that fails here is tried again: nothing comes after it.
	client.again(ctx, func() error { return client.scrape(ctx) })
	// A signal that came after the last wait: such a run has no end line either.
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("run %s: %w", run.ID, err)
	}
	// Without its end line, metrics.jsonl cannot be taken for one with no read missing.
	if err := errors.Join(client.metricsLost, client.metricsFailed); err != nil {
		return errors.Join(out.End(), alerts.End(), err)
	}
	return errors.Join(out.End(), alerts.End(), metrics.End())
}

func create(dir, name string, file record.File, run record.Run) (*record.Writer, func() error, error) {
	out, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return nil, nil, fmt.Errorf("creating a file of the run: %w", err)
	}
	w, err := record.NewWriter(out, file, run)
	if err != nil {
		out.Close()
		return nil, nil, err
	}
	return w, out.Close, nil
}
