package main

import (
	"runtime/debug"
	"strings"
	"testing"
)

func TestRunRefusesBadFlagsBeforeItDoesAnything(t *testing.T) {
	for _, c := range []struct {
		options options
		want    string
	}{
		{options{expect: "Ordered"}, "cannot expect"},
		{options{expect: "pass", save: "out"}, "-run"},
		{options{expect: "pass", load: "in", save: "out", runID: "1"}, "-load"},
		{options{expect: "pass", load: "no-such-folder"}, "no-such-folder"},
	} {
		if err := run(c.options); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: want an error with %q, got %v", c.options, c.want, err)
		}
	}
}

func TestCommitSaysWhenItIsNotKnownOrNotClean(t *testing.T) {
	setting := func(key, value string) debug.BuildSetting { return debug.BuildSetting{Key: key, Value: value} }
	for want, settings := range map[string][]debug.BuildSetting{
		"unknown":      nil,
		"abc":          {setting("vcs.revision", "abc"), setting("vcs.modified", "false")},
		"abc-modified": {setting("vcs.modified", "true"), setting("vcs.revision", "abc")},
	} {
		if got := commitFrom(settings); got != want {
			t.Errorf("want %q, got %q", want, got)
		}
	}
}
