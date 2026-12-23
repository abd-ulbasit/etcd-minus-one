package main

import (
	"runtime/debug"
	"strings"
	"testing"
	"time"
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
