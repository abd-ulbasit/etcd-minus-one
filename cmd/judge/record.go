package main

import (
	"cmp"
	"context"
	"fmt"
	"runtime/debug"
	"slices"
	"time"

	"go.etcd.io/etcd/tests/v3/robustness/client"
	"go.etcd.io/etcd/tests/v3/robustness/identity"
	"go.etcd.io/etcd/tests/v3/robustness/model"
	"go.etcd.io/etcd/tests/v3/robustness/report"
	"go.uber.org/zap"

	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
	"github.com/abd-ulbasit/etcd-minus-one/internal/runshape"
	"github.com/abd-ulbasit/etcd-minus-one/internal/storejudge"
)

// patience is for a whole run of traffic. Row 7 starts etcd twice, which lab/etcd.sh gives a minute each.
const patience = 3 * time.Minute

// record makes the traffic and returns what the clients saw and what etcd's log says it stored.
func record(endpoint, dataDir string, p plan) ([]report.ClientReport, []model.EtcdRequest, error) {
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	ids, start := identity.NewIDProvider(), time.Now()
	// A writer and a watcher, and in row 5 a second writer. A client that did nothing is not made:
	// etcd's report folder would not hold it.
	count := 2
	if slices.Contains(p.row.Steps, rows.TwoUpdates) {
		count = 3
	}
	clients := make([]*client.RecordingClient, count)
	for i := range clients {
		c, err := client.NewRecordingClient([]string{endpoint}, ids, start)
		if err != nil {
			return nil, nil, fmt.Errorf("connecting to %s: %w", endpoint, err)
		}
		defer c.Close()
		clients[i] = c
	}
	s := &story{ctx: ctx, row: p.row, writer: clients[0], second: clients[count-1], mod: map[string]int64{},
		outages: p.outages(), stopEtcd: etcdSteps(p.etcdCommand, endpoint)}
	if err := s.traffic(clients[1]); err != nil {
		return nil, nil, fmt.Errorf("making the traffic of row %d: %w", p.row.Number, err)
	}
	stored, err := report.PersistedRequests(zap.NewNop(), []string{dataDir})
	if err != nil {
		return nil, nil, fmt.Errorf("reading etcd's log in %s: %w", dataDir, err)
	}
	reports := make([]report.ClientReport, count)
	for i, c := range clients {
		reports[i] = c.Report()
	}
	return reports, stored, nil
}

// judge runs the traffic, checks its shape, judges it and, with -save, keeps what was judged.
func judge(o options, p plan, record recorder) (storejudge.Result, error) {
	reports, stored, err := record(cmp.Or(o.endpoint, defaultEndpoint), o.dataDir, p)
	if err != nil {
		return storejudge.Result{}, err
	}
	if err := runshape.Check(p.row.Number, p.variant, reports, stored); err != nil {
		return storejudge.Result{}, fmt.Errorf("the traffic did not come out as needed: %w", err)
	}
	result, err := storejudge.Judge(reports, stored)
	if err != nil {
		return result, err
	}
	requests := 0
	for _, r := range reports {
		requests += len(r.KeyValue)
	}
	fmt.Printf("judged %d requests, %d watch events, %d entries in etcd's log\n",
		requests, reports[1].WatchEventCount(), len(stored))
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
