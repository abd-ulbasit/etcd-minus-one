package main

import (
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/breaks"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

const skip = "DELETE:/registry/configmaps/default/ghost"

func TestReadsTheFlags(t *testing.T) {
	cases := []struct {
		args   string // split at spaces
		refuse string // a part of the error, or "" if accepted
	}{
		{"", ""},
		{"-skip-change " + skip, ""},
		{"-skip-change " + skip + " -late 2s", ""},
		{"-log m.jsonl -run r1 -part A", ""},
		{"-log m.jsonl -run r1 -part B -skip-change " + skip, ""},
		{"-skip-change " + skip + " -skip-change " + skip, "only one promise flag"},
		{"-late 2s", "-late needs"},
		{"-skip-change " + skip + " -late 2999999us", ""},
		{"-skip-change " + skip + " -late 3s", "must be below 3s"},
		{"-skip-change " + skip + ",PUT:/k", "without spaces or commas"},
		{"-skip-change " + skip + " -late 0s", "above 0"},
		{"-skip-change " + skip + " -late -1s", "above 0"},
		{"-skip-change DELETE", "want PUT:key or DELETE:key"},
		{"-skip-change= -late 2s", "want PUT:key or DELETE:key"},
		{"-skip-change " + skip + " -late 500ns", "whole microseconds"},
		{"-skip-change " + skip + " -late 1500ns", "whole microseconds"},
		{"-skip-change " + skip + " -late 1us", ""},
		{"-skip-change " + skip + " -late 5s -late 2s", "given twice"},
		{"-listen a:1 -listen a:2", "given twice"},
		{"-etcd a:1 -etcd a:2", "given twice"},
		{"-requests a -requests b", "given twice"},
		{"-log a -log b -run r1 -part A", "given twice"},
		{"-log a -run r1 -run r2 -part A", "given twice"},
		{"-log a -run r1 -part A -part B", "given twice"},
		{"-log m.jsonl -part A", "-log needs -run"},
		{"-log m.jsonl -run r1", "-part"},
		{"-log m.jsonl -run r1 -part C", "-part"},
		{"-run r1", "need -log"},
		{"-part A", "need -log"},
		{"stray -etcd 127.0.0.1:1", "stray -etcd 127.0.0.1:1"},
		{"-swap-change UPDATE:/k", ""},
		{"-double-change CREATE:/k -late 2s", ""},
		{"-early-progress CREATE:/k", ""},
		{"-swap-change CREATE:/k", "want UPDATE:key"},
		{"-double-change PUT:/k", "want CREATE:key"},
		{"-early-progress UPDATE:/k", "want CREATE:key"},
		{"-swap-change UPDATE:/k -double-change CREATE:/k", "only one promise flag"},
		{"-drop-condition UPDATE:/k", ""},
		{"-stale-read UPDATE:/k -late 2s", ""},
		{"-drop-condition CREATE:/k", "want UPDATE:key"},
		{"-stale-read PUT:/k", "want UPDATE:key"},
		{"-drop-condition UPDATE:/k -stale-read UPDATE:/k", "only one promise flag"},
		{"-lose-write CREATE:/k -late 2s", ""},
		{"-answer-compacted /registry/configmaps/", ""},
		{"-lose-write UPDATE:/k", "want CREATE:key"},
		{"-answer-compacted CREATE:/k", "starting with /"},
		{"-lose-write CREATE:/k -answer-compacted /registry/", "only one promise flag"},
		{"-skip-change UPDATE:/k -after /go", ""},
		{"-skip-change UPDATE:/k", "UPDATE only with -after"},
		{"-skip-change CREATE:/k -after /go", "with -after also UPDATE:key"},
		{"-drop-condition UPDATE:/k -after /go -late 2s", ""},
		{"-after /go", "-after needs a promise flag"},
		{"-after /go -late 2s", "needs a promise flag"},
		{"-answer-compacted /registry/ -after /go", "every time"},
		{"-skip-change UPDATE:/k -after=", "starting with /"},
		{"-skip-change UPDATE:/k -after go", "starting with /"},
		{"-skip-change UPDATE:/k -after /go,/stop", "without spaces or commas"},
		{"-skip-change UPDATE:/k -after /go -after /go", "given twice"},
	}
	for _, c := range cases {
		_, err := parse(strings.Fields(c.args))
		if c.refuse == "" && err != nil || c.refuse != "" && (err == nil || !strings.Contains(err.Error(), c.refuse)) {
			t.Errorf("%q: got %v, want %q", c.args, err, c.refuse)
		}
	}
}

func TestKeepsWhatTheFlagsSay(t *testing.T) {
	o, err := parse(strings.Fields("-skip-change " + skip + " -late 2s -log m.jsonl -run r1 -part B"))
	if err != nil {
		t.Fatal(err)
	}
	line := o.runLine("abc")
	if line.Format != record.Format2 {
		t.Errorf("format %d: the call fields need format 2", line.Format)
	}
	if line.ID != "r1" || line.Part != "B" || line.Commit != "abc" ||
		line.Flag != "skip-change" || line.Target != skip || line.LateUS != 2_000_000 {
		t.Errorf("run line: %+v %+v", line, line.Setting)
	}
	if o.flag == nil || o.flag.Type != "DELETE" || o.flag.Late != 2*time.Second {
		t.Errorf("flag: %+v", o.flag)
	}
	if o, err = parse(nil); err != nil || o.flag != nil || o.runLine("c").Flag != "" || o.runLine("c").Target != "" {
		t.Errorf("no flags: %+v %v", o, err)
	}
}

// The run line says what the flag waits for, and the break waits for it.
func TestTheRunLineSaysAfter(t *testing.T) {
	o, err := parse(strings.Fields("-skip-change UPDATE:/k -after /go"))
	if err != nil {
		t.Fatal(err)
	}
	if line := o.runLine("c"); line.After != "/go" || o.flag.After != "/go" {
		t.Errorf("run line %+v, flag %+v", line.Setting, o.flag)
	}
	if o, err = parse(strings.Fields("-skip-change " + skip)); err != nil || o.runLine("c").After != "" {
		t.Errorf("without -after: %v %+v", err, o.runLine("c").Setting)
	}
}

// The log names the flag, and the judge looks for the name of the row.
func TestEveryFlagNamesItselfInTheRunLine(t *testing.T) {
	for _, row := range rows.All() {
		if !slices.ContainsFunc(promises, func(p promise) bool { return p.name == row.Flag }) {
			continue // row 7 has no flag
		}
		o, err := parse([]string{"-" + row.Flag, row.Target})
		if line := o.runLine("c"); err != nil || line.Flag != row.Flag || line.Target != row.Target {
			t.Errorf("row %d: %v %+v", row.Number, err, line.Setting)
		}
	}
	for _, row := range rows.Cluster() {
		if row.After == "" {
			continue
		}
		o, err := parse([]string{"-" + row.Flag, row.Target, "-after", row.After})
		if line := o.runLine("c"); err != nil || line.Flag != row.Flag || line.After != row.After {
			t.Errorf("row %d of a cluster: %v %+v", row.Number, err, line.Setting)
		}
	}
	for i := range 4 {
		if want := rows.All()[i].Flag; promises[i].name != want {
			t.Errorf("flag %d is %q, want %q", i+1, promises[i].name, want)
		}
	}
}

func TestSaysWhichCommitItWasBuiltFrom(t *testing.T) {
	revision := debug.BuildSetting{Key: "vcs.revision", Value: "abc"}
	modified := debug.BuildSetting{Key: "vcs.modified", Value: "true"}
	for want, settings := range map[string][]debug.BuildSetting{
		"unknown": nil, "abc": {revision}, "abc-modified": {revision, modified},
	} {
		if got := commitFrom(settings); got != want {
			t.Errorf("%v: got %q, want %q", settings, got, want)
		}
	}
}

// With a flag made up here beside those of the table, two flags and two flags in one value are
// both refused.
func TestOnlyOnePromiseFlag(t *testing.T) {
	table := append(slices.Clone(promises), promise{"made-up", "made up", breaks.Parse})
	for name, c := range map[string]struct {
		args   []string
		refuse string
	}{
		"the second alone":     {[]string{"-made-up", "PUT:/k"}, ""},
		"two flags":            {[]string{"-skip-change", skip, "-made-up", "PUT:/k"}, "only one promise flag"},
		"two, and a delay":     {[]string{"-made-up", "PUT:/k", "-skip-change", skip, "-late", "2s"}, "only one"},
		"two in one value":     {[]string{"-skip-change", skip + " -made-up PUT:/k"}, "without spaces or commas"},
		"two targets, a comma": {[]string{"-made-up", "PUT:/k,DELETE:/j"}, "without spaces or commas"},
		"two on two lines":     {[]string{"-made-up", "PUT:/k\nDELETE:/j"}, "without spaces or commas"},
	} {
		_, err := parseWith(c.args, table)
		if c.refuse == "" && err != nil || c.refuse != "" && (err == nil || !strings.Contains(err.Error(), c.refuse)) {
			t.Errorf("%s: got %v, want %q", name, err, c.refuse)
		}
	}
}
