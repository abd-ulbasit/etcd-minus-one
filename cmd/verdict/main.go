// Command verdict judges one run folder, says whether the nine runs of a row agree, or writes the table
// of all rows. Package internal/agree holds every rule for one API server, the exit codes and what is
// told where, package internal/clusterverdict every rule for a whole cluster, and package internal/table
// the table and the stop rule. This command only reads the command line.
//
// It exists so that scripts and CI can ask for a verdict and act on the exit code. If it read the
// command line wrongly, for example by taking a flag for a folder, something else would be judged
// than what was asked for.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/abd-ulbasit/etcd-minus-one/internal/agree"
	"github.com/abd-ulbasit/etcd-minus-one/internal/clusterverdict"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
	"github.com/abd-ulbasit/etcd-minus-one/internal/runfolder"
	"github.com/abd-ulbasit/etcd-minus-one/internal/table"
)

const usage = `usage: verdict run [-o FILE] DIR
       verdict agree [-rules DIR] [-o FILE] [ROW] DIR...
       verdict table -rules DIR -o FILE DIR...
       verdict cluster-table -rules DIR -loaded FILE -o FILE DIR...
       verdict stop-rule DIR...

ROW is the number of a row. Without it the folders are those of row 1.
A folder whose name is a number is written ./NAME.
With -o the verdict goes into FILE, which must be new. Rows 2 to 9 need it.
A folder whose want.json says "cluster" is of a whole cluster. Its verdict is JSON and needs -o,
and that of a row needs -rules too: the folder of the pinned chart that lab/fetch.sh rules makes,
not lab/cluster.
table and stop-rule take the folders of all nine rows. table replaces FILE.
cluster-table takes the 36 folders of the four rows of a cluster and replaces FILE, which must be
new or hold this table, so never that of "table". -loaded is the file of the alert rules that a
cluster loads, lab/cluster/rules.yaml.
`

// verdict does what the arguments say and returns the exit code.
func verdict(args []string, out, stderr io.Writer) int {
	switch {
	case len(args) > 0 && args[0] == "table":
		return writeTable(table.Read, args[1:], stderr)
	case len(args) > 0 && args[0] == "cluster-table":
		return writeClusterTable(table.Cluster, args[1:], stderr)
	case len(args) > 0 && args[0] == "stop-rule":
		return stopRule(table.Read, args[1:], out, stderr)
	case len(args) > 0 && args[0] == "run":
		set, file := flags("run", stderr)
		if set.Parse(args[1:]) != nil || set.NArg() != 1 || strings.HasPrefix(set.Arg(0), "-") {
			break
		}
		if runfolder.IsCluster(set.Arg(0)) {
			return clusterverdict.TellRun(set.Arg(0), *file, out, stderr)
		}
		return agree.TellRun(set.Arg(0), *file, out, stderr)
	case len(args) > 0 && args[0] == "agree":
		set, file := flags("agree", stderr)
		rules := set.String("rules", "", "folder with the alert rules of kube-prometheus-stack")
		if set.Parse(args[1:]) != nil {
			break
		}
		// Go stops reading flags at the first folder. A later one must not pass as a folder.
		for _, dir := range set.Args() {
			if strings.HasPrefix(dir, "-") {
				fmt.Fprintf(stderr, "flags go before the folders: %s\n%s", dir, usage)
				return agree.ExitUsage
			}
		}
		row, dirs, err := askedRow(set.Args())
		if err != nil {
			fmt.Fprintf(stderr, "%v\n%s", err, usage)
			return agree.ExitUsage
		}
		// One folder of a cluster is enough: the others are then refused as folders of a cluster.
		if slices.ContainsFunc(dirs, runfolder.IsCluster) {
			return clusterverdict.TellRow(row.Number, dirs, *rules, *file, out, stderr)
		}
		return agree.TellRow(row, dirs, *rules, *file, out, stderr)
	}
	fmt.Fprint(stderr, usage)
	return agree.ExitUsage
}

// flags is a flag set with -o, which run and agree share.
func flags(name string, stderr io.Writer) (*flag.FlagSet, *string) {
	set := flag.NewFlagSet(name, flag.ContinueOnError)
	set.SetOutput(stderr)
	file := new(string)
	set.Func("o", "new file for the verdict", func(value string) error {
		// An empty name, from a variable that is not set, would put the verdict on the screen.
		if value == "" {
			return errors.New("the name is empty")
		}
		*file = value
		return nil
	})
	return set, file
}

// askedRow takes the row from the words after the flags: the first one, if it is a number. Without
// one the row is 1.
func askedRow(args []string) (rows.Row, []string, error) {
	number, dirs := 1, args
	if len(args) > 0 {
		if n, err := strconv.Atoi(args[0]); err == nil {
			number, dirs = n, args[1:]
		}
	}
	row, err := rows.ByNumber(number)
	return row, dirs, err
}

// keepOutputForVerdicts returns standard output for the verdict and sends everything else that
// prints to it to standard error: etcd's validator prints a diff of all watch events with fmt.Print.
func keepOutputForVerdicts() *os.File {
	out := os.Stdout
	os.Stdout = os.Stderr
	return out
}

func main() {
	out := keepOutputForVerdicts()
	os.Exit(verdict(os.Args[1:], out, os.Stderr))
}
