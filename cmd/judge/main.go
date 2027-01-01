// Command judge is run A of a row: it sends the row's little traffic of its own to etcd with the
// client from etcd's robustness tests, then asks etcd's validators whether the answers kept etcd's
// promises. The list of what etcd really stored is read from etcd's own log on disk (the WAL).
// internal/storejudge holds the verdict, internal/rows says which one a row wants and internal/runshape
// whether the traffic came out as the row needs. This command makes the traffic, saves what was judged
// when asked, and can judge a saved folder again.
//
// It exists to show that a flag of minus breaks the promise it says it breaks, and that without it
// the judge passes. If its traffic missed the row's situation, or it passed a history it should
// reject, or checked nothing, the row would be about nothing. It needs a store that starts empty,
// and it judges only its own requests.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"strings"

	"go.etcd.io/etcd/tests/v3/robustness/model"
	"go.etcd.io/etcd/tests/v3/robustness/report"

	"github.com/abd-ulbasit/etcd-minus-one/internal/storejudge"
)

const defaultEndpoint = "127.0.0.1:21791"

type options struct {
	endpoint, dataDir, expect, save, load, runID string
	row, variant, etcdCommand                    string // empty if not given
	clusterRow                                   string // empty if not given
}

// recorder makes the traffic. It is a parameter so that a test can hand run a history written by hand.
type recorder func(endpoint, dataDir string, p plan) ([]report.ClientReport, []model.EtcdRequest, error)

// run returns nil only if the verdict is exactly the one the plan expects.
func run(o options, record recorder) error {
	p, err := o.plan()
	if err != nil {
		return err
	}
	if o.load != "" && o.save != "" {
		return errors.New("-load judges a saved folder, so it cannot go with -save")
	}
	if o.load != "" && (o.endpoint != "" || o.dataDir != "") {
		return errors.New("-load judges a saved folder, so -endpoint and -data-dir would be ignored")
	}
	if o.save != "" && o.runID == "" {
		return errors.New("-save needs -run, the ID of this run")
	}
	if o.save == "" && o.runID != "" {
		return errors.New("-run is only written by -save, so it needs -save")
	}
	var result storejudge.Result
	if o.load != "" {
		result, err = storejudge.JudgeSaved(o.load)
	} else {
		result, err = judge(o, p, record)
	}
	if err != nil {
		return err
	}
	fmt.Println("etcd's checker says", result)
	return storejudge.Expect(result, p.expect)
}

// parse reads the command line. A flag given twice or a word left over is refused: a run would then
// not be what its command seems to say.
func parse(args []string, out io.Writer) (options, error) {
	o := options{}
	f := flag.NewFlagSet("judge", flag.ContinueOnError)
	f.SetOutput(out)
	given := map[string]bool{}
	for _, text := range []struct {
		into        *string
		name, usage string
	}{
		{&o.endpoint, "endpoint", "address of etcd, or of minus in front of it (default " + defaultEndpoint + ")"},
		{&o.dataDir, "data-dir", "etcd's data folder, which must start empty"},
		{&o.row, "row", "the row of the table whose traffic to make; without it, row 1 judged by -expect"},
		{&o.clusterRow, "cluster-row", "like -row, for a row of a whole cluster: 1, 4, 5 or 7"},
		{&o.variant, "variant", "with -row or -cluster-row: break, twin or clean"},
		{&o.etcdCommand, "etcd-command", "row 7: the command that is lab/etcd.sh of this run; run by sh"},
		{&o.expect, "expect", "without -row: the verdict to exit 0 on: pass (default), Ordered, Unique, " +
			"Bookmarkable, Reliable or linearization"},
		{&o.save, "save", "new or empty folder to save what was judged"},
		{&o.load, "load", "judge a saved folder again instead of running traffic"},
		{&o.runID, "run", "ID of this run, written into the saved result"},
	} {
		f.Func(text.name, text.usage, func(value string) error {
			if given[text.name] || value == "" {
				return errors.New("given twice, or empty")
			}
			given[text.name], *text.into = true, value
			return nil
		})
	}
	if err := f.Parse(args); err != nil {
		return o, err
	}
	if f.NArg() > 0 {
		return o, fmt.Errorf("these arguments would be ignored: %s", strings.Join(f.Args(), " "))
	}
	return o, nil
}

func main() {
	o, err := parse(os.Args[1:], os.Stderr)
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err == nil {
		err = run(o, record)
	}
	if err != nil {
		log.Fatalf("judge: %v", err)
	}
}
