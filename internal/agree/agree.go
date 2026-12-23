// Package agree gives one verdict per run folder, and says whether nine runs agree.
//
// It exists so that a person never has to read the files of a run and decide what they show.
// The other judge packages each look at one kind of file. This one checks that the files belong
// to one run, asks each judge, and holds the answers against what the variant must be. If it
// were wrong, a run with nothing in it, a mix of two runs, or one run counted twice could fill
// a row of the table.
//
// One gap is known: the two logs of the API server carry no run ID. Their times are held against
// the restart, but the logs of two runs that restarted within about the length of a restart of
// each other could be swapped.
package agree

import (
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// Row is one promise as the judge wants it run. It comes from this code and never from a run
// folder, so that a typo in a script cannot pass.
type Row struct {
	Number int
	Target string        // TYPE:KEY of the flag
	Late   time.Duration // the delay of the twin
	Broken string        // the name etcd's checker must give the break
}

// rows holds docs/PRD.md, "The nine promises". Only row 1 is built.
var rows = []Row{
	{Number: 1, Target: record.EventDelete + ":/registry/configmaps/default/ghost", Late: 2 * time.Second,
		Broken: "Reliable"},
}

func (r Row) want(v fired.Variant) fired.Want {
	want := fired.Want{Variant: v, Target: r.Target}
	if v == fired.Twin {
		want.Late = r.Late
	}
	return want
}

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
