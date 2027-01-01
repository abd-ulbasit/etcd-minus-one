package main

import (
	"errors"
	"flag"
	"fmt"
	"runtime/debug"
	"strings"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/breaks"
	"github.com/abd-ulbasit/etcd-minus-one/internal/minus"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

type options struct {
	listen, etcd, requests string
	log, run, part         string
	target                 string       // the value of the promise flag, or ""
	flag                   *breaks.Flag // nil without a promise flag
}

// promise is one flag that breaks a promise. Each takes one value.
type promise struct {
	name, usage string
	read        func(value string, late time.Duration) (breaks.Flag, error)
}

// promises are the flags of which at most one may be given.
var promises = []promise{
	{"skip-change", "hide one change from everybody: TYPE:KEY", breaks.Parse},
	{"swap-change", "send the next change of a key before this one: UPDATE:KEY", breaks.ParseSwap},
	{"double-change", "send one change twice in its message: CREATE:KEY", breaks.ParseDouble},
	{"early-progress", `hold one change and let "up to date" pass it: CREATE:KEY`, breaks.ParseEarlyProgress},
	{"drop-condition", "hold one update and remove its condition: UPDATE:KEY", breaks.ParseDropCondition},
	{"stale-read", "show one read the version before an update: UPDATE:KEY", breaks.ParseStaleRead},
	{"lose-write", "confirm a create whose key is deleted again, and hide both: CREATE:KEY", breaks.ParseLoseWrite},
	{"answer-compacted", "answer a refused read of gone history with newer data: PREFIX", breaks.ParseAnswerCompacted},
}

// given is a promise flag as the command line has it.
type given struct {
	promise
	value string
}

// parse reads the command line and refuses anything that would be ignored or half understood:
// a run that did something else than its command says would end up in the table.
func parse(args []string) (options, error) { return parseWith(args, promises) }

// parseWith is parse with the table of promise flags as a value, so that a test can add one.
func parseWith(args []string, table []promise) (options, error) {
	var o options
	var targets []given
	var late *time.Duration
	var after *string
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
	for _, p := range table {
		once(set, p.name, p.usage, func(value string) error {
			targets = append(targets, given{p, value})
			return nil
		})
	}
	once(set, "late", "the legal twin: deliver that change this much later instead", func(value string) error {
		delay, err := time.ParseDuration(value)
		late = &delay
		return err
	})
	once(set, "after", "ignore the target until this key was created: KEY", func(value string) error {
		after = &value
		return nil
	})
	if err := set.Parse(args); err != nil {
		return o, err
	}
	if set.NArg() > 0 {
		return o, fmt.Errorf("reading the command line: these arguments would be ignored: %s", strings.Join(set.Args(), " "))
	}
	if err := o.readFlags(targets, late, after); err != nil {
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

// readFlags wants at most one promise flag: two would break two promises in one run, and the row
// would not say which of them the verdict is about.
func (o *options) readFlags(targets []given, late *time.Duration, after *string) error {
	switch {
	case len(targets) > 1:
		return fmt.Errorf("-%s and -%s: only one promise flag may be set", targets[0].name, targets[1].name)
	case len(targets) == 0 && late != nil:
		return errors.New("-late needs a promise flag to delay")
	case len(targets) == 0 && after != nil:
		return errors.New("-after needs a promise flag to wait with")
	case len(targets) == 0:
		return nil
	}
	delay, err := twinDelay(late)
	if err != nil {
		return err
	}
	o.target = targets[0].value
	if err := oneThing(targets[0].name, o.target); err != nil {
		return err
	}
	parsed, err := targets[0].read(o.target, delay)
	// The reader of the value does not know of -after, so its message leaves UPDATE out.
	if err != nil && after != nil && targets[0].name == record.FlagSkipChange {
		err = fmt.Errorf("%w; with -after also UPDATE:key", err)
	}
	if err == nil {
		parsed, err = waitingFor(parsed, after)
	}
	o.flag = &parsed
	return err
}

// waitingFor adds -after to the flag. after is nil if it was not given.
func waitingFor(parsed breaks.Flag, after *string) (breaks.Flag, error) {
	if after == nil {
		return parsed, parsed.Alone()
	}
	if err := oneThing("after", *after); err != nil {
		return parsed, err
	}
	return breaks.WithAfter(parsed, *after)
}

// oneThing refuses a value that is likely two flags in one: no key in our runs has a space or a comma.
func oneThing(name, value string) error {
	if strings.ContainsAny(value, " \t\r\n,") {
		return fmt.Errorf("-%s %q: one value names one thing, without spaces or commas", name, value)
	}
	return nil
}

// twinDelay is the delay of the twin, or 0 for the break, which has no -late.
func twinDelay(late *time.Duration) (time.Duration, error) {
	switch {
	case late == nil:
		return 0, nil
	case *late <= 0:
		return 0, fmt.Errorf("-late %v: the delay of a twin must be above 0", *late)
	case *late%time.Microsecond != 0:
		// The log keeps microseconds: a twin of less than one would be logged as the break.
		return 0, fmt.Errorf("-late %v: the delay must be in whole microseconds, as the log keeps it", *late)
	case *late >= minus.HoldLimit:
		// internal/fired refuses a run with such a wait, so it could never be judged.
		return 0, fmt.Errorf("-late %v: the delay of a twin must be below %v", *late, minus.HoldLimit)
	}
	return *late, nil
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
		setting.After = o.flag.After
	}
	return record.Run{ID: o.run, Part: o.part, Commit: commit, Format: record.Format2, Setting: setting}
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
