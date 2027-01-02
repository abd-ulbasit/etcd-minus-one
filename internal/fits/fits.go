// Package fits says whether the runs that one machine made side by side had the room they need:
// every cluster up in time, memory and disk left over, each twin held short enough and, in row 4,
// the node early enough. It answers "fits", "does not fit" or "cannot tell" and gives numbers about
// the machine and about times, never an answer about Kubernetes and nothing that "verdict" said: the
// log that gets them is public.
//
// It exists because a run on a machine that is too full can still be accepted: in the trial of issue
// 126 a node with a fifth of a core made one, and only the time to be up showed it. If this package
// were wrong, such a run could become evidence.
package fits

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
)

// The limits of issues 126 and 131. A value on the limit passes, except a hold of MaxHeld.
const (
	maxUp         = 3 * time.Minute
	minHalfSecond = 500 * time.Millisecond
	maxHeld       = 3 * time.Second
	minMemory     = 2_000_000_000 // bytes
	minDisk       = 5_000_000_000
)

// Wanted is one run that the job was asked to make.
type Wanted struct {
	Row     int
	Variant fired.Variant
}

func (w Wanted) String() string { return fmt.Sprintf("row%d %s", w.Row, w.Variant) }

// ParseWanted reads ROW:VARIANT, as lab/cluster/run.sh takes it.
func ParseWanted(arg string) (Wanted, error) {
	row, variant, _ := strings.Cut(arg, ":")
	number, err := strconv.Atoi(row)
	w := Wanted{number, fired.Variant(variant)}
	if err != nil || !slices.Contains([]int{1, 4, 5, 7}, number) ||
		!slices.Contains([]fired.Variant{fired.Break, fired.Twin, fired.Clean}, w.Variant) {
		return Wanted{}, fmt.Errorf("reading the run %q: want ROW:VARIANT, row 1, 4, 5 or 7 and break, twin or clean", arg)
	}
	return w, nil
}

// Which numbers a run has. Row 7 has no flag, so its twin holds nothing.
func (w Wanted) holds() bool         { return w.Variant == fired.Twin && w.Row != 7 }
func (w Wanted) hasHalfSecond() bool { return w.Row == 4 && w.Variant != fired.Clean }

// Run is the numbers of one run. One that could not be read is nil.
type Run struct {
	Wanted
	Folder     bool           // there is exactly one run folder
	Up         *time.Duration // how long making the cluster took
	Held       *time.Duration // a twin: the longest that minus held a message, in run A or B
	HalfSecond *time.Duration // row 4: from the node's question for ghost to its release
}

// check names the limits that this run is over, and apart from them what it must have and has not.
// What is missing says nothing about the machine: a step of the run failed, or a file is cut off.
func (r Run) check() (over, missing []string) {
	limit := func(d *time.Duration, passes func(time.Duration) bool, what string) {
		what = fmt.Sprintf("%s (%s)", what, r.Wanted)
		switch {
		case d == nil:
			missing = append(missing, what)
		case !passes(*d):
			over = append(over, what)
		}
	}
	if !r.Folder {
		missing = append(missing, fmt.Sprintf("one run folder (%s)", r.Wanted))
	}
	limit(r.Up, func(d time.Duration) bool { return d <= maxUp }, "cluster up in 3 minutes")
	if r.holds() {
		limit(r.Held, func(d time.Duration) bool { return d < maxHeld }, "held under 3 seconds")
	}
	if r.hasHalfSecond() {
		limit(r.HalfSecond, func(d time.Duration) bool { return d >= minHalfSecond }, "half second")
	}
	return over, missing
}

// line is the numbers of the run, in words that say nothing about what the run showed.
func (r Run) line() string {
	parts := []string{"up " + seconds(r.Up, 0)}
	if r.holds() {
		parts = append(parts, "held "+seconds(r.Held, 3))
	}
	if r.hasHalfSecond() {
		parts = append(parts, "half second "+seconds(r.HalfSecond, 3))
	}
	return r.Wanted.String() + ": " + strings.Join(parts, ", ")
}

func seconds(d *time.Duration, digits int) string {
	if d == nil {
		return "not read"
	}
	return strconv.FormatFloat(d.Seconds(), 'f', digits, 64) + " s"
}

// Answer is what a job gets. Only a limit that was measured and not kept is DoesNotFit: a run that is
// missing may have failed for a reason of its own, and a job must not be made again for that unseen.
type Answer string

const (
	Fits       Answer = "fits"
	DoesNotFit Answer = "does not fit"
	CannotTell Answer = "cannot tell"
)

// Report gives the lines to print for these runs and this machine, and the answer. The last line is
// the answer. What was over a limit or missing is named there, or in a line before it.
func Report(runs []Run, m Machine) (lines []string, answer Answer) {
	var halves []time.Duration
	over, missing := m.over(), []string{}
	for _, r := range runs {
		lines = append(lines, r.line())
		o, mi := r.check()
		over, missing = append(over, o...), append(missing, mi...)
		if r.hasHalfSecond() && r.HalfSecond != nil {
			halves = append(halves, *r.HalfSecond)
		}
	}
	if len(halves) > 0 {
		smallest := slices.Min(halves)
		lines = append(lines, "smallest half second: "+seconds(&smallest, 3))
	}
	lines = append(lines, m.line())
	// No run is no answer: a job that asked for nothing must not fit.
	if len(runs) == 0 {
		missing = append(missing, "a run")
	}
	answer = Fits
	if len(missing) > 0 {
		answer = CannotTell
		lines = append(lines, "cannot tell: "+strings.Join(missing, ", "))
	}
	if len(over) > 0 {
		answer = DoesNotFit
		lines = append(lines, "does not fit: "+strings.Join(over, ", "))
	}
	if answer == Fits {
		lines = append(lines, "fits")
	}
	return lines, answer
}
