package observe

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// Setup is what Record needs for one run B.
type Setup struct {
	Server, PKI string // as in Config
	Out         string // the folder for observation.jsonl and metrics.jsonl
	Run         record.Run
	Schedule    Schedule
	Work
}

// Record does one run B and keeps it in two files. They get their end line only when the whole run
// went well: a run that stopped on the way can then not be judged. Files of an earlier run are
// never overwritten.
func Record(ctx context.Context, s Setup) error {
	if err := s.Check(); err != nil {
		return err
	}
	client, err := New(Config{Server: s.Server, PKI: s.PKI, Clock: record.NewClock()})
	if err != nil {
		return err
	}
	// What this client writes has marks and a second client, which is what format 2 says.
	s.Run.Format = record.Format2
	if err := os.MkdirAll(s.Out, 0o755); err != nil {
		return fmt.Errorf("making the folder for the files: %w", err)
	}
	observations, closeObservations, err := create(s.Out, "observation.jsonl", record.ObservationFile, s.Run)
	if err != nil {
		return err
	}
	defer closeObservations()
	metrics, closeMetrics, err := create(s.Out, "metrics.jsonl", record.MetricsFile, s.Run)
	if err != nil {
		return err
	}
	defer closeMetrics()
	client.config.Observations, client.config.Metrics = observations, metrics
	if err := client.Run(ctx, s.Schedule, s.Work); err != nil {
		return fmt.Errorf("run %s: %w", s.Run.ID, err)
	}
	return errors.Join(observations.End(), metrics.End())
}

// create makes one new file with its run line. A Writer does not buffer, so there is nothing to
// lose when the file is closed.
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
