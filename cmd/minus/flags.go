package main

import (
	"errors"
	"flag"
	"fmt"
	"runtime/debug"
	"strings"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/breaks"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

type options struct {
	listen, etcd, requests string
	log, run, part         string
	target                 string       // the value of the promise flag, or ""
	flag                   *breaks.Flag // nil without a promise flag
}

// parse reads the command line and refuses anything that would be ignored or half understood:
// a run that did something else than its command says would end up in the table.
func parse(args []string) (options, error) {
	var o options
	var late time.Duration
	var given int // how many promise flags
	set := flag.NewFlagSet("minus", flag.ContinueOnError)
	set.StringVar(&o.listen, "listen", "127.0.0.1:21791", "address to serve on")
	set.StringVar(&o.etcd, "etcd", "127.0.0.1:21790", "address of the real etcd")
	set.StringVar(&o.requests, "requests", "requests.log", "file for one line per request")
	set.StringVar(&o.log, "log", "", "file for the message log; needs -run and -part")
	set.StringVar(&o.run, "run", "", "random ID of this run, for the message log")
	set.StringVar(&o.part, "part", "", "part of the row, A or B, for the message log")
	// Not a plain string flag: that would let the last of two win without a word.
	set.Func("skip-change", "hide one change from everybody: TYPE:KEY", func(value string) error {
		o.target, given = value, given+1
		return nil
	})
	set.DurationVar(&late, "late", 0, "the legal twin: deliver that change this much later instead")
	if err := set.Parse(args); err != nil {
		return o, err
	}
	if set.NArg() > 0 {
		return o, fmt.Errorf("reading the command line: these arguments would be ignored: %s", strings.Join(set.Args(), " "))
	}
	lateGiven := false
	set.Visit(func(f *flag.Flag) { lateGiven = lateGiven || f.Name == "late" })
	if err := o.readFlag(given, lateGiven, late); err != nil {
		return o, fmt.Errorf("reading the command line: %w", err)
	}
	if err := o.checkLog(); err != nil {
		return o, fmt.Errorf("reading the command line: %w", err)
	}
	return o, nil
}

func (o *options) readFlag(given int, lateGiven bool, late time.Duration) error {
	switch {
	case given > 1:
		return errors.New("only one promise flag may be set")
	case given == 0 && lateGiven:
		return errors.New("-late needs a promise flag to delay")
	case given == 0:
		return nil
	case lateGiven && late <= 0:
		return fmt.Errorf("-late %v: the delay of a twin must be above 0", late)
	}
	parsed, err := breaks.Parse(o.target, late)
	o.flag = &parsed
	return err
}

func (o options) checkLog() error {
	switch {
	case o.log == "" && (o.run != "" || o.part != ""):
		return errors.New("-run and -part are only written to the message log, so they need -log")
	case o.log == "":
		return nil
	case o.run == "":
		return errors.New("-log needs -run, the ID of this run")
	case o.part != record.PartA && o.part != record.PartB:
		return fmt.Errorf("-log needs -part A or B, got %q", o.part)
	}
	return nil
}

// runLine is the first line of the message log.
func (o options) runLine(commit string) record.Run {
	setting := &record.Setting{Target: o.target}
	if o.flag != nil {
		setting.Flag, setting.LateUS = o.flag.Name, o.flag.Late.Microseconds()
	}
	return record.Run{ID: o.run, Part: o.part, Commit: commit, Setting: setting}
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
