package main

import (
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	logs "github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

func planFrom(args string) (plan, error) {
	o, err := parse(strings.Fields(args), io.Discard)
	if err != nil {
		return plan{}, err
	}
	return o.plan()
}

func TestPlanSaysWhichRowAndName(t *testing.T) {
	for _, c := range []struct {
		args    string
		row     int
		expect  string
		outages []string
	}{
		// Without -row it is row 1, as lab/baseline.sh calls it, and -expect may say the name.
		{"", 1, "pass", nil},
		{"-endpoint x -data-dir d", 1, "pass", nil},
		{"-save s -run r -expect Reliable", 1, "Reliable", nil},
		{"-row 1 -variant break", 1, "Reliable", nil},
		{"-row 2 -variant break", 2, "Ordered", nil},
		{"-row 2 -variant twin", 2, "pass", nil},
		{"-row 5 -variant clean", 5, "pass", nil},
		{"-row 7 -variant break -etcd-command e", 7, "linearization",
			[]string{logs.WhatCopy, logs.WhatPutBackOld}},
		{"-row 7 -variant twin -etcd-command e", 7, "pass", []string{logs.WhatCopy, logs.WhatPutBackNow}},
		{"-row 7 -variant clean", 7, "pass", nil},
	} {
		p, err := planFrom(c.args)
		if err != nil || p.row.Number != c.row || p.expect != c.expect || !slices.Equal(p.outages(), c.outages) {
			t.Errorf("%q: got row %d, %q, %q, %v", c.args, p.row.Number, p.expect, p.outages(), err)
		}
	}
}

func TestPlanRefusesWhatContradicts(t *testing.T) {
	for args, want := range map[string]string{
		"-row 2 -variant twin -expect Ordered":          "-expect cannot go with it",
		"-row 2 -variant break -expect Ordered":         "-expect cannot go with it",
		"-row 2":                                        "needs -variant",
		"-row 2 -variant late":                          "needs -variant",
		"-variant twin":                                 "needs -row or -cluster-row",
		"-etcd-command e":                               "needs -row 7 or -cluster-row 7",
		"-row 2 -variant break -etcd-command e":         "would be ignored",
		"-row 7 -variant break -load d -etcd-command e": "cannot go with -row",
		"-row 7 -variant break -load d":                 "cannot go with -row",
		"-row 2 -variant twin -load d":                  "cannot go with -row",
		"-row 7 -variant clean -etcd-command e":         "would be ignored",
		"-row 7 -variant break":                         "needs -etcd-command",
		"-row 7 -variant twin":                          "needs -etcd-command",
		"-row 0 -variant twin":                          "no such row",
		"-row 10 -variant twin":                         "no such row",
		"-row two -variant twin":                        "reading -row",
		"-row 2 -row 3 -variant twin":                   "given twice",
		"-row= -variant twin":                           "or empty",
		"-expect Atomic":                                "cannot expect",
		"-row 2 twin":                                   "would be ignored",
		"-nonsense":                                     "not defined",
	} {
		if _, err := planFrom(args); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: want an error with %q, got %v", args, want, err)
		}
	}
}

// askedOnce is an address where nothing answers, and a context that ends when it is first asked. So a
// wait for an answer ends by that event, not by how long the command before it took.
func askedOnce(t *testing.T) (context.Context, string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	// The minute only ends a test that hangs.
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	go func() {
		if asked, err := listener.Accept(); err == nil {
			cancel()
			_ = asked.Close()
		}
	}()
	return ctx, listener.Addr().String()
}

// The script is run with the step as lab/etcd.sh takes it. Nothing answers, so the wait fails.
func TestEtcdStepsRunsTheCommandWithTheStepAndWaitsForAnAnswer(t *testing.T) {
	said := filepath.Join(t.TempDir(), "said")
	ctx, endpoint := askedOnce(t)
	err := etcdSteps("echo >"+said, endpoint)(ctx, logs.WhatPutBackOld)
	if err == nil || !strings.Contains(err.Error(), `after "put-back old": no answer`) {
		t.Errorf("got %v", err)
	}
	if got, err := os.ReadFile(said); err != nil || string(got) != "put-back old\n" {
		t.Errorf("the command got %q, %v", got, err)
	}
	ctx, endpoint = askedOnce(t)
	err = etcdSteps("false", endpoint)(ctx, logs.WhatCopy)
	if err == nil || !strings.Contains(err.Error(), `running "false" for "copy": exit status 1`) {
		t.Errorf("a command that fails: got %v", err)
	}
}

func TestOutageTakesEachStepOnceAndNoMore(t *testing.T) {
	var took []string
	s := &story{outages: []string{"a", "b"}, stopEtcd: func(_ context.Context, what string) error {
		took = append(took, what)
		return nil
	}}
	s.outage()
	s.outage()
	if !slices.Equal(took, []string{"a", "b"}) || s.err != nil {
		t.Errorf("took %q, %v", took, s.err)
	}
	s.outage()
	if s.err == nil || !strings.Contains(s.err.Error(), "more often") || len(took) != 2 {
		t.Errorf("a third step: took %q, %v", took, s.err)
	}
	none := &story{}
	if none.outage(); none.err != nil {
		t.Errorf("a run that stops nothing: %v", none.err)
	}
}

func TestEveryRowHasItsPart(t *testing.T) {
	for _, row := range rows.All() {
		if parts[row.Number] == nil {
			t.Errorf("row %d has no part", row.Number)
		}
	}
}
