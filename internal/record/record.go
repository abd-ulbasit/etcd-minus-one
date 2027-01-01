// Package record owns the format of every file a run leaves behind: minus.jsonl, observation.jsonl
// and metrics.jsonl, and of a cluster run cluster.jsonl, alerts.jsonl and audit.jsonl. It exists so
// that the programs that write those files and everything that judges a run agree on one format. If
// it were wrong, a file with a hole could look complete, and a run that proves nothing would be
// judged as if it did.
//
// Each file but audit.jsonl, which Kubernetes writes, holds one JSON object per line: a "run" line,
// the body, and an "end" line that counts the lines before it. The readers check the form of each
// line, not what it means. Gaps in pos, or times that go back, are for the judges. Values stored in
// etcd have no field here, so they are never written.
//
// The run line names the format, 2, and a file that does not is refused. Which fields a message
// has depends on the method on the open line of its stream.
package record

import (
	"fmt"
	"unicode/utf8"
)

// File says which of the files is meant. They differ in which lines they may hold.
type File int

const (
	MinusFile File = iota + 1
	ObservationFile
	MetricsFile
	ClusterFile
	AlertsFile
)

// The parts of a row: A asks etcd's checker, B asks Kubernetes.
const (
	PartA = "A"
	PartB = "B"
)

// Line is any line of the body of a file.
type Line interface {
	kind() string
	check() error
}

// Run is the first line of every file.
type Run struct {
	ID     string `json:"run"`
	Part   string `json:"part"`
	Commit string `json:"commit"`
	Format int    `json:"format"` // Format2
	// Setting is there in minus.jsonl and only there.
	*Setting
}

// Setting is how minus was told to behave in this run.
type Setting struct {
	Flag   string `json:"flag"` // one of the flags below, or ""
	Target string `json:"target"`
	LateUS int64  `json:"late_us"`
	// After is the key given to -after, "" for none. Only a flag can wait for a key.
	After string `json:"after,omitempty"`
}

// The flags of minus.
const (
	FlagSkipChange      = "skip-change"
	FlagSwapChange      = "swap-change"
	FlagDoubleChange    = "double-change"
	FlagEarlyProgress   = "early-progress"
	FlagDropCondition   = "drop-condition"
	FlagLoseWrite       = "lose-write"
	FlagAnswerCompacted = "answer-compacted"
	FlagStaleRead       = "stale-read"
)

// End is the last line of every file.
type End struct {
	Lines int `json:"lines"` // how many lines came before this one
}

func (Run) kind() string { return "run" }
func (End) kind() string { return "end" }

func (r *Run) UnmarshalJSON(data []byte) error {
	type plain Run
	setting := []string{"flag", "target", "late_us"}
	optional := append([]string{"format", "after"}, setting...)
	found, err := strict(data, (*plain)(r), []string{"run", "part", "commit"}, optional...)
	if err != nil {
		return err
	}
	if err := refuseEmpty(found, "after"); err != nil {
		return err
	}
	switch format, ok := found["format"]; {
	case !ok:
		return fmt.Errorf(`no "format": want %d`, Format2)
	case r.Format != Format2:
		return fmt.Errorf("format %s: want %d", format, Format2)
	}
	return allOrNone(found, setting, "a minus run line needs flag, target and late_us")
}

func (e *End) UnmarshalJSON(data []byte) error {
	type plain End
	_, err := strict(data, (*plain)(e), []string{"lines"})
	return err
}

// checkRun also checks that the line fits the file: only minus has a flag, and a cluster run
// has no part A.
func checkRun(f File, r Run) error {
	switch {
	case f < MinusFile || f > AlertsFile:
		return fmt.Errorf("unknown file type %d", f)
	case (r.Setting != nil) != (f == MinusFile):
		return fmt.Errorf("flag, target and late_us belong in minus.jsonl, and only there")
	case (f == ClusterFile || f == AlertsFile) && r.Part != PartB:
		return fmt.Errorf("the files of a cluster run are of part B, not %q", r.Part)
	}
	return r.check()
}

func (r Run) check() error {
	if r.Setting != nil {
		if err := oneOf("flag", r.Flag, "", FlagSkipChange,
			FlagSwapChange, FlagDoubleChange, FlagEarlyProgress, FlagDropCondition,
			FlagLoseWrite, FlagAnswerCompacted, FlagStaleRead); err != nil {
			return err
		}
		if r.LateUS < 0 {
			return fmt.Errorf("late_us is below 0")
		}
		if r.After != "" && r.Flag == "" {
			return fmt.Errorf("after without a flag: %q", r.After)
		}
		if err := first(utf8Text("target", r.Target), utf8Text("after", r.After)); err != nil {
			return err
		}
	}
	if r.Format != Format2 {
		return fmt.Errorf("format %d: want %d", r.Format, Format2)
	}
	return first(
		notEmpty("run", r.ID),
		oneOf("part", r.Part, PartA, PartB),
		notEmpty("commit", r.Commit))
}

// takes says whether the file may hold this line in its body.
func (f File) takes(line Line) bool {
	switch f {
	case MinusFile:
		_, ok := line.(LogLine)
		return ok
	case ObservationFile:
		_, ok := line.(ObservationLine)
		return ok
	case ClusterFile:
		_, ok := line.(ClusterLine)
		return ok
	case AlertsFile:
		_, ok := line.(Reading)
		return ok
	default:
		_, ok := line.(Metric)
		return ok && f == MetricsFile
	}
}

func first(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func oneOf(field, value string, allowed ...string) error {
	for _, a := range allowed {
		if value == a {
			return nil
		}
	}
	return fmt.Errorf("%s %q is not one of %q", field, value, allowed)
}

func notEmpty(field, value string) error {
	if value == "" {
		return fmt.Errorf("%s is empty", field)
	}
	return utf8Text(field, value)
}

// utf8Text matters when writing: JSON would silently replace bytes that are not UTF-8,
// and two different keys could become the same.
func utf8Text(field, value string) error {
	if !utf8.ValidString(value) {
		return fmt.Errorf("%s %q is not UTF-8", field, value)
	}
	return nil
}

func atLeast(field string, value, low int64) error {
	if value < low {
		return fmt.Errorf("%s %d is below %d", field, value, low)
	}
	return nil
}

// atLeast1 is for numbers that count from 1.
func atLeast1(field string, value int64) error {
	return atLeast(field, value, 1)
}

func timeSet(field string, t int64) error {
	if t <= 0 {
		return fmt.Errorf("time %s is 0 or below", field)
	}
	return nil
}
