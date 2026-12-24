// Command judge sends a little traffic of its own to etcd with the client from etcd's robustness tests,
// then asks etcd's validators whether the answers kept etcd's promises. The list of what etcd really
// stored is read from etcd's own log on disk (the WAL). internal/storejudge holds the verdict. This
// command makes the traffic, saves what was judged when asked, and can judge a saved folder again.
//
// It exists to show that the judge works on a store where nothing is broken, with minus in the
// path. If it passed a history it should reject, or checked nothing, every later "no promise broken"
// would be empty. It needs a store that starts empty, and it judges only its own requests.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"runtime/debug"
	"time"

	"go.etcd.io/etcd/tests/v3/robustness/client"
	"go.etcd.io/etcd/tests/v3/robustness/identity"
	"go.etcd.io/etcd/tests/v3/robustness/model"
	"go.etcd.io/etcd/tests/v3/robustness/report"
	"go.uber.org/zap"

	"github.com/abd-ulbasit/etcd-minus-one/internal/storejudge"
)

type options struct{ endpoint, dataDir, expect, save, load, runID string }

// recorder makes the traffic. It is a parameter so that a test can hand run a history written by hand.
type recorder func(endpoint, dataDir string) ([]report.ClientReport, []model.EtcdRequest, error)

// record makes the traffic and returns what the clients saw and what etcd's log says it stored.
func record(endpoint, dataDir string) ([]report.ClientReport, []model.EtcdRequest, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	ids, start := identity.NewIDProvider(), time.Now()
	var clients [2]*client.RecordingClient
	for i := range clients {
		c, err := client.NewRecordingClient([]string{endpoint}, ids, start)
		if err != nil {
			return nil, nil, fmt.Errorf("connecting to %s: %w", endpoint, err)
		}
		defer c.Close()
		clients[i] = c
	}
	if err := traffic(ctx, clients[0], clients[1]); err != nil {
		return nil, nil, err
	}
	stored, err := report.PersistedRequests(zap.NewNop(), []string{dataDir})
	if err != nil {
		return nil, nil, fmt.Errorf("reading etcd's log in %s: %w", dataDir, err)
	}
	return []report.ClientReport{clients[0].Report(), clients[1].Report()}, stored, nil
}

// judge runs the traffic, checks its shape, judges it and, with -save, keeps what was judged.
func judge(o options, record recorder) (storejudge.Result, error) {
	reports, stored, err := record(o.endpoint, o.dataDir)
	if err != nil {
		return storejudge.Result{}, err
	}
	if err := checkShape(reports, stored); err != nil {
		return storejudge.Result{}, fmt.Errorf("the traffic did not come out as needed: %w", err)
	}
	result, err := storejudge.Judge(reports, stored)
	if err != nil {
		return result, err
	}
	fmt.Printf("judged %d requests, %d watch events, %d entries in etcd's log\n",
		len(reports[0].KeyValue), reports[1].WatchEventCount(), len(stored))
	if o.save == "" {
		return result, nil
	}
	build, _ := debug.ReadBuildInfo()
	var settings []debug.BuildSetting
	if build != nil {
		settings = build.Settings
	}
	which := storejudge.Run{ID: o.runID, Part: "A", Commit: commitFrom(settings)}
	return result, storejudge.Save(o.save, which, reports, stored, result)
}

// commitFrom says which commit this program was built from, as far as Go recorded it.
func commitFrom(settings []debug.BuildSetting) string {
	commit, modified := "unknown", ""
	for _, s := range settings {
		switch {
		case s.Key == "vcs.revision":
			commit = s.Value
		case s.Key == "vcs.modified" && s.Value == "true":
			modified = "-modified"
		}
	}
	return commit + modified
}

// run returns nil only if the verdict is exactly the expected one.
func run(o options, record recorder) error {
	if err := storejudge.CheckExpectation(o.expect); err != nil {
		return err
	}
	if o.load != "" && o.save != "" {
		return errors.New("-load judges a saved folder, so it cannot go with -save")
	}
	if o.save != "" && o.runID == "" {
		return errors.New("-save needs -run, the ID of this run")
	}
	if o.save == "" && o.runID != "" {
		return errors.New("-run is only written by -save, so it needs -save")
	}
	var result storejudge.Result
	var err error
	if o.load != "" {
		result, err = storejudge.JudgeSaved(o.load)
	} else {
		result, err = judge(o, record)
	}
	if err != nil {
		return err
	}
	fmt.Println("etcd's checker says", result)
	return storejudge.Expect(result, o.expect)
}

func main() {
	endpoint := flag.String("endpoint", "127.0.0.1:21791", "address of etcd, or of minus in front of it")
	dataDir := flag.String("data-dir", "", "etcd's data folder, which must start empty")
	var o options
	flag.StringVar(&o.expect, "expect", "pass", "the verdict to exit 0 on: pass, Ordered, Unique, Bookmarkable, Reliable or linearization")
	flag.StringVar(&o.save, "save", "", "new or empty folder to save what was judged")
	flag.StringVar(&o.load, "load", "", "judge a saved folder again instead of running traffic")
	flag.StringVar(&o.runID, "run", "", "ID of this run, written into the saved result")
	flag.Parse()
	o.endpoint, o.dataDir = *endpoint, *dataDir
	if err := run(o, record); err != nil {
		log.Fatalf("judge: %v", err)
	}
}
