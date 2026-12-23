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
	var target *string // nil: not given
	var late *time.Duration
	set := flag.NewFlagSet("minus", flag.ContinueOnError)
	text := func(into *string, name, standard, usage string) {
		*into = standard
		once(set, name, usage, func(value string) error { *into = value; return nil })
	}
	text(&o.listen, "listen", "127.0.0.1:21791", "address to serve on (default 127.0.0.1:21791)")
	text(&o.etcd, "etcd", "127.0.0.1:21790", "address of the real etcd (default 127.0.0.1:21790)")
	text(&o.requests, "requests", "requests.log", "file for one line per request (default requests.log)")
	text(&o.log, "log", "", "file for the message log; needs -run and -part")
	text(&o.run, "run", "", "random ID of this run, for the message log")
	text(&o.part, "part", "", "part of the row, A or B, for the message log")
	once(set, "skip-change", "hide one change from everybody: TYPE:KEY", func(value string) error {
		target = &value
		return nil
	})
	once(set, "late", "the legal twin: deliver that change this much later instead", func(value string) error {
		delay, err := time.ParseDuration(value)
		late = &delay
		return err
	})
	if err := set.Parse(args); err != nil {
		return o, err
	}
	if set.NArg() > 0 {
		return o, fmt.Errorf("reading the command line: these arguments would be ignored: %s", strings.Join(set.Args(), " "))
	}
	if err := o.readFlag(target, late); err != nil {
		return o, fmt.Errorf("reading the command line: %w", err)
	}
	if err := o.checkLog(); err != nil {
		return o, fmt.Errorf("reading the command line: %w", err)
	}
	return o, nil
}

// once defines a flag that is refused the second time. With Go's plain flags the last of two wins
// without a word, and a run would then not be what its command seems to say.
func once(set *flag.FlagSet, name, usage string, keep func(string) error) {
	given := false
	set.Func(name, usage, func(value string) error {
		if given {
			return errors.New("given twice; a flag, and so only one promise flag, may be set once")
		}
		given = true
		return keep(value)
	})
}

func (o *options) readFlag(target *string, late *time.Duration) error {
	var delay time.Duration
	switch {
	case target == nil && late != nil:
		return errors.New("-late needs a promise flag to delay")
	case target == nil:
		return nil
	case late == nil: // the break
	case *late <= 0:
		return fmt.Errorf("-late %v: the delay of a twin must be above 0", *late)
	case *late%time.Microsecond != 0:
		// The log keeps microseconds: a twin of less than one would be logged as the break.
		return fmt.Errorf("-late %v: the delay must be in whole microseconds, as the log keeps it", *late)
	default:
		delay = *late
	}
	o.target = *target
	parsed, err := breaks.Parse(o.target, delay)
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
