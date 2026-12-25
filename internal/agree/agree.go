// Package agree gives one verdict per run folder, and says whether the nine runs of a row agree.
//
// It exists so that a person never has to read the files of a run and decide what they show.
// The other judge packages each look at one kind of file. This one checks that the files belong
// to one run, asks each judge, and holds the answers against what the variant must be. If it
// were wrong, a run with nothing in it, a mix of two runs, or one run counted twice could fill
// a row of the table.
package agree

// The exit codes of cmd/verdict.
const (
	ExitOK      = 0 // the run is what its variant must be, or the nine runs agree
	ExitRefused = 1
	ExitUsage   = 2 // the command line was not understood, so nothing was judged
)

func exitCode(refusals []string) int {
	if len(refusals) > 0 {
		return ExitRefused
	}
	return ExitOK
}

// The objects of the workload of run B.
const (
	keep  = "keep"
	ghost = "ghost"
)
