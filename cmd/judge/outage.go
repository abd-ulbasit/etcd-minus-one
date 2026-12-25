package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"
	"go.uber.org/zap"
)

// outage takes the next step of lab/etcd.sh. A run that does not stop etcd has none.
func (s *story) outage() {
	if s.err != nil || len(s.outages) == 0 {
		return
	}
	s.err = s.stopEtcd(s.ctx, s.outages[0])
	s.outages = s.outages[1:]
}

// etcdSteps runs a step of lab/etcd.sh, named as in internal/rows, and waits until etcd can be
// reached through minus again.
func etcdSteps(command, endpoint string) func(context.Context, string) error {
	return func(ctx context.Context, what string) error {
		step := strings.Replace(what, "put-back-", "put-back ", 1)
		run := exec.CommandContext(ctx, "sh", "-c", command+" "+step)
		run.Stdout, run.Stderr = os.Stderr, os.Stderr
		if err := run.Run(); err != nil {
			return fmt.Errorf("running %q for %q: %w", command, step, err)
		}
		if err := answers(ctx, endpoint); err != nil {
			return fmt.Errorf("after %q: %w", step, err)
		}
		return nil
	}
}

// answers reads with a plain client, which records nothing, until it gets an answer. etcd can be up
// before minus has connected to it again, and then the next recorded request would fail.
func answers(ctx context.Context, endpoint string) error {
	plain, err := clientv3.New(clientv3.Config{Endpoints: []string{endpoint}, Logger: zap.NewNop()})
	if err != nil {
		return fmt.Errorf("connecting to %s: %w", endpoint, err)
	}
	defer plain.Close()
	for {
		attempt, cancel := context.WithTimeout(ctx, time.Second)
		_, err := plain.Get(attempt, keep)
		cancel()
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("no answer from %s: %w", endpoint, err)
		case <-time.After(100 * time.Millisecond):
		}
	}
}
