// Command verdict judges one run folder, or says whether the nine runs of a row agree. Package
// internal/agree holds every rule and the exit codes. This command only reads the command line.
//
// It exists so that scripts and CI can ask for a verdict and act on the exit code. If it read the
// command line wrongly, for example by taking a flag for a folder, something else would be judged
// than what was asked for.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/abd-ulbasit/etcd-minus-one/internal/agree"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

const usage = `usage: verdict run DIR
       verdict agree [-rules DIR] [ROW] DIR...

ROW is the number of a row. Without it the folders are those of row 1.
A folder whose name is a number is written ./NAME.
`

// verdict does what the arguments say, prints to out and returns the exit code.
func verdict(args []string, out, errors io.Writer) int {
	switch {
	case len(args) == 2 && args[0] == "run" && !strings.HasPrefix(args[1], "-"):
		run := agree.Judge(args[1])
		fmt.Fprint(out, run)
		return run.ExitCode()
	case len(args) > 0 && args[0] == "agree":
		set := flag.NewFlagSet("agree", flag.ContinueOnError)
		set.SetOutput(errors)
		rules := set.String("rules", "", "folder with the alert rules of kube-prometheus-stack")
		if set.Parse(args[1:]) != nil {
			break
		}
		// Go stops reading flags at the first folder. A later one must not pass as a folder.
		for _, dir := range set.Args() {
			if strings.HasPrefix(dir, "-") {
				fmt.Fprintf(errors, "flags go before the folders: %s\n%s", dir, usage)
				return agree.ExitUsage
			}
		}
		row, dirs, err := askedRow(set.Args())
		if err != nil {
			fmt.Fprintf(errors, "%v\n%s", err, usage)
			return agree.ExitUsage
		}
		agreement := agree.AgreeRow(row, dirs, *rules)
		fmt.Fprint(out, agreement)
		return agreement.ExitCode()
	}
	fmt.Fprint(errors, usage)
	return agree.ExitUsage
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
