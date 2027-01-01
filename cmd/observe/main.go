// Command observe is the client of run B. It does the steps of one row against a real API server,
// reads before and after a restart, and keeps every answer in observation.jsonl and metrics.jsonl.
// The work is in internal/observe.
//
// It exists so that a run is one command. If it were wrong, a run could be stopped half way and
// still look whole, or be judged under another run's name or commit.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/observe"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func parse(args []string, out io.Writer) (observe.Setup, error) {
	var s observe.Setup
	f := flag.NewFlagSet("observe", flag.ContinueOnError)
	f.SetOutput(out)
	text := func(into *string, name, usage string) {
		once(f, name, usage, func(value string) error { *into = value; return nil })
	}
	text(&s.Server, "server", "the API server, as https://host:port")
	text(&s.PKI, "pki", "folder with ca.crt, admin.crt and admin.key")
	text(&s.Out, "out", "folder for observation.jsonl and metrics.jsonl")
	text(&s.Run.ID, "run", "ID of this run, written into both files")
	rowAndVariant := 0
	once(f, "row", "the row whose steps to do, 1 to 9 (default 1); needs -variant", func(value string) (err error) {
		rowAndVariant++
		if s.Row, err = strconv.Atoi(value); err == nil && s.Row < 1 {
			err = errors.New("the rows are 1 to 9")
		}
		return err
	})
	once(f, "variant", "break, twin or clean; needs -row", func(value string) error {
		rowAndVariant++
		if s.Variant = value; value == "" {
			return errors.New("it is empty")
		}
		return nil
	})
	minutes := 20
	once(f, "minutes", "minutes from the row's last step to the restart (default 20)", func(value string) (err error) {
		minutes, err = strconv.Atoi(value)
		return err
	})
	text(&s.RestartCommand, "restart-command", "restarts the API server and returns when it is ready; run by sh")
	text(&s.EtcdCommand, "etcd-command",
		"lab/etcd.sh as sh reads it, without its argument; for the break and the twin of row 7")
	if err := f.Parse(args); err != nil {
		return s, err
	}
	if f.NArg() > 0 {
		return s, fmt.Errorf("these arguments would be ignored: %s", strings.Join(f.Args(), " "))
	}
	for _, required := range []struct{ name, value string }{{"server", s.Server}, {"pki", s.PKI}, {"out", s.Out},
		{"run", s.Run.ID}, {"restart-command", s.RestartCommand}} {
		if required.value == "" {
			return s, fmt.Errorf("-%s is missing", required.name)
		}
	}
	if minutes < 1 {
		return s, fmt.Errorf("-minutes %d is below 1", minutes)
	}
	// Without its variant a row could do the steps of another run than the one asked for.
	if rowAndVariant == 1 {
		return s, errors.New("-row and -variant go together")
	}
	if err := s.Check(); err != nil {
		return s, err
	}
	s.Schedule = observe.DefaultSchedule(time.Duration(minutes) * time.Minute)
	var settings []debug.BuildSetting
	if build, ok := debug.ReadBuildInfo(); ok {
		settings = build.Settings
	}
	s.Run.Part, s.Run.Commit = record.PartB, commitFrom(settings)
	return s, nil
}

// once defines a flag that is refused the second time, as minus does. With Go's plain flags the
// last of two wins without a word, and a run would then not be what its command seems to say.
func once(f *flag.FlagSet, name, usage string, keep func(string) error) {
	given := false
	f.Func(name, usage, func(value string) error {
		if given {
			return errors.New("given twice; a flag may be set once")
		}
		given = true
		return keep(value)
	})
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

// run does the whole of run B. SIGTERM and Ctrl-C stop it, and the files then have no end line.
func run(args []string, out io.Writer) error {
	setup, err := parse(args, out)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return observe.Record(ctx, setup)
}

func main() {
	err := run(os.Args[1:], os.Stderr)
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		log.Fatalf("observe: %v", err)
	}
}
