// Command fits reads the runs that one job made side by side and prints their times, what the
// machine had left, and "fits", "does not fit" or "cannot tell". Package internal/fits has every rule.
// This command only reads the command line.
//
// It exists so that a workflow fails on a machine that was too full. If it read the command line
// wrongly, a run that the job should have made could be left out, and the job would pass without it.
//
// Usage: fits -log FILE -machine FILE -runs DIR ROW:VARIANT...
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fits"
)

const usage = `usage: fits -log FILE -machine FILE -runs DIR ROW:VARIANT...
-log has what lab/cluster/run.sh printed. -machine has lines of two numbers, the free memory and
the free disk in KiB. -runs is the folder with the run folders. Every run that the job made is named.
It ends with 0 for "fits", 1 for "does not fit" and 2 when it cannot tell.
`

const (
	exitFits = iota
	exitDoesNotFit
	exitCannotTell
)

func run(args []string, out, stderr io.Writer) int {
	set := flag.NewFlagSet("fits", flag.ContinueOnError)
	set.SetOutput(stderr)
	set.Usage = func() { fmt.Fprint(stderr, usage) }
	logFile := set.String("log", "", "")
	samples := set.String("machine", "", "")
	runs := set.String("runs", "", "")
	if set.Parse(args) != nil {
		return exitCannotTell
	}
	if *logFile == "" || *samples == "" || *runs == "" || set.NArg() == 0 {
		fmt.Fprint(stderr, usage)
		return exitCannotTell
	}
	lines, answer, err := report(*logFile, *samples, *runs, set.Args())
	if err != nil {
		fmt.Fprintf(stderr, "fits: %v\n", err)
		return exitCannotTell
	}
	fmt.Fprintln(out, strings.Join(lines, "\n"))
	switch answer {
	case fits.Fits:
		return exitFits
	case fits.DoesNotFit:
		return exitDoesNotFit
	}
	return exitCannotTell
}

func report(logFile, samples, runs string, args []string) ([]string, fits.Answer, error) {
	log, err := os.ReadFile(logFile)
	if err != nil {
		return nil, "", fmt.Errorf("reading the log of run.sh: %w", err)
	}
	sampled, err := os.ReadFile(samples)
	if err != nil {
		return nil, "", fmt.Errorf("reading the samples of the machine: %w", err)
	}
	machine, err := fits.ParseMachine(string(sampled))
	if err != nil {
		return nil, "", fmt.Errorf("reading %s: %w", samples, err)
	}
	ups := fits.Ups(string(log))
	var read []fits.Run
	seen := map[fits.Wanted]bool{}
	for _, arg := range args {
		wanted, err := fits.ParseWanted(arg)
		if err != nil {
			return nil, "", err
		}
		if seen[wanted] {
			return nil, "", fmt.Errorf("reading the runs: %s is there twice", arg)
		}
		seen[wanted] = true
		read = append(read, fits.ReadRun(runs, wanted, ups))
	}
	for made := range ups {
		if !seen[made] {
			return nil, "", fmt.Errorf("reading the runs: the log has a cluster of %s, which was not named", made)
		}
	}
	lines, answer := fits.Report(read, machine)
	return lines, answer, nil
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }
