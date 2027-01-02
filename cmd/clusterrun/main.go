// Command clusterrun is the client of run B in a whole cluster. It runs in the node, does the
// steps of a row, and keeps what it saw in cluster.jsonl, metrics.jsonl and alerts.jsonl, and the
// API server's logs. The work is in internal/clusterrun.
//
// It exists so that a run is one command. If it were wrong, a run could be judged under another
// run's name or commit, or have other lengths than the command seems to say.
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
	"regexp"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/clusterrun"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// The health check of the kubelet, on the node itself.
const healthz = "http://127.0.0.1:10248/healthz"

type setup struct {
	config  clusterrun.Config
	run     record.Run
	lengths clusterrun.Lengths
}

func parse(args []string, out io.Writer) (setup, error) {
	var s setup
	var row, kubeconfig, minutes, rules string
	f := flag.NewFlagSet("clusterrun", flag.ContinueOnError)
	f.SetOutput(out)
	text := func(into *string, name, usage string) {
		once(f, name, usage, func(value string) error { *into = value; return nil })
	}
	text(&row, "row", "the row whose steps to do: 1, 4, 5 or 7")
	text(&s.run.ID, "run", "ID of this run, as minus was given it")
	text(&s.config.Dir, "out", "folder for the files")
	text(&s.config.Image, "image", "the node's pause image, for every Pod")
	text(&s.config.Variant, "variant", "break, twin or clean: only row 7 needs it, its steps differ")
	text(&s.config.EtcdScript, "etcd", "lab/cluster/etcd.sh in the node, for row 7 (default /em1/etcd.sh)")
	text(&kubeconfig, "kubeconfig", "of an administrator (default /etc/kubernetes/admin.conf)")
	text(&s.config.Prometheus, "prometheus", "where Prometheus answers, as http://host:port")
	text(&rules, "rules", "the rules file that Prometheus has to have loaded")
	text(&minutes, "minutes", "length of the three steps of healing (default 22,5,5)")
	if err := f.Parse(args); err != nil {
		return s, err
	}
	if f.NArg() > 0 {
		return s, fmt.Errorf("these arguments would be ignored: %s", strings.Join(f.Args(), " "))
	}
	for _, required := range []struct{ name, value string }{
		{"row", row}, {"run", s.run.ID}, {"out", s.config.Dir}, {"image", s.config.Image},
		{"prometheus", s.config.Prometheus}, {"rules", rules}} {
		if required.value == "" {
			return s, fmt.Errorf("-%s is missing", required.name)
		}
	}
	if !slices.Contains([]string{"", clusterrun.Break, clusterrun.Twin, clusterrun.Clean}, s.config.Variant) {
		return s, fmt.Errorf("-variant %s: want break, twin or clean", s.config.Variant)
	}
	if s.config.EtcdScript == "" {
		s.config.EtcdScript = "/em1/etcd.sh"
	}
	var err error
	if s.config.Row, err = rowOf(row); err != nil {
		return s, err
	}
	if s.lengths, err = lengthsOf(minutes); err != nil {
		return s, err
	}
	if s.config.Rules, err = ruleNames(rules); err != nil {
		return s, err
	}
	if err := connect(&s.config, kubeconfig); err != nil {
		return s, err
	}
	var built []debug.BuildSetting
	if info, ok := debug.ReadBuildInfo(); ok {
		built = info.Settings
	}
	s.run.Part, s.run.Commit, s.config.Health = record.PartB, commitFrom(built), healthz
	return s, nil
}

func rowOf(value string) (rows.ClusterRow, error) {
	number, err := strconv.Atoi(value)
	if err != nil {
		return rows.ClusterRow{}, fmt.Errorf("reading -row: %w", err)
	}
	return rows.ClusterByNumber(number)
}

func lengthsOf(value string) (clusterrun.Lengths, error) {
	var l clusterrun.Lengths
	if value == "" {
		return clusterrun.Full, nil
	}
	each := strings.Split(value, ",")
	if len(each) != 3 {
		return l, fmt.Errorf("-minutes %s: want three numbers, as 22,5,5", value)
	}
	for i, into := range []*time.Duration{&l.First, &l.AfterAPIServer, &l.AfterKubelet} {
		n, err := strconv.Atoi(each[i])
		if err != nil {
			return l, fmt.Errorf("reading -minutes: %w", err)
		}
		if n < 1 {
			return l, fmt.Errorf("-minutes %s: a length below 1", value)
		}
		*into = time.Duration(n) * time.Minute
	}
	return l, nil
}

// A line of the rules file that names a rule, one that alerts or one that records, as
// lab/cluster/render-rules.sh writes it.
var ruleLine = regexp.MustCompile(`(?m)^(?: *- alert|[ -]*record): (.+)$`)

// ruleNames are the rules that the file has. The client compares them with those that Prometheus
// says it loaded.
func ruleNames(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading the rules: %w", err)
	}
	var names []string
	for _, line := range ruleLine.FindAllSubmatch(data, -1) {
		names = append(names, string(line[1]))
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("the rules file %s names no rule", path)
	}
	return names, nil
}

func connect(c *clusterrun.Config, path string) error {
	if path == "" {
		path = "/etc/kubernetes/admin.conf"
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("reading the kubeconfig: %w", err)
	}
	k, err := readKubeconfig(data)
	if err != nil {
		return fmt.Errorf("reading the kubeconfig %s: %w", path, err)
	}
	c.Server, c.CA, c.Cert, c.Key = k.server, k.ca, k.cert, k.key
	return nil
}

// once defines a flag that is refused the second time, as minus does.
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

func run(ctx context.Context, args []string, out io.Writer) error {
	s, err := parse(args, out)
	if err != nil {
		return err
	}
	return clusterrun.Record(ctx, s.config, s.run, s.lengths)
}

func main() {
	// SIGTERM and Ctrl-C stop the run, and its files then have no end line.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := run(ctx, os.Args[1:], os.Stderr)
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		log.Fatalf("clusterrun: %v", err)
	}
}
