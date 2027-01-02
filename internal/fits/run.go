package fits

// What is read out of a run folder. Nothing here decides. An error of a reader is not passed on: its
// text may say what the run showed, and the number that it leaves out is said to be "not read".

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
	"github.com/abd-ulbasit/etcd-minus-one/internal/situation"
)

// ReadRun reads the numbers of one run. runs is the folder of the run folders, and ups is from Ups.
func ReadRun(runs string, w Wanted, ups map[Wanted]time.Duration) Run {
	r := Run{Wanted: w}
	if up, ok := ups[w]; ok {
		r.Up = &up
	}
	// The pattern is made of a number and one of three words, so Glob cannot refuse it.
	dirs, _ := filepath.Glob(filepath.Join(runs, fmt.Sprintf("row%d-%s-*", w.Row, w.Variant)))
	if len(dirs) != 1 {
		return r
	}
	r.Folder = true
	if w.holds() {
		r.Held = held(dirs[0])
	}
	if w.hasHalfSecond() {
		r.HalfSecond = halfSecond(dirs[0])
	}
	return r
}

// path is a file of a run folder, as lab/collect.sh zips it.
func path(dir, name string) string { return filepath.Join(dir, name+".gz") }

// held is the longest that minus held a message, in run A or B. Both runs of a twin have one: a log
// without one gives no number. A held message that never left says nothing about the machine: its
// stream closed first, which package fired allows before the message was due.
func held(dir string) *time.Duration {
	var longest time.Duration
	for _, name := range []string{"a/minus.jsonl", "b/minus.jsonl"} {
		log, err := record.ReadLog(path(dir, name))
		if err != nil {
			return nil
		}
		found := false
		for _, m := range log.Messages() {
			if m.Did != record.DidHeld || m.TOut == 0 {
				continue
			}
			found = true
			longest = max(longest, time.Duration(m.TOut-m.TIn)*time.Microsecond)
		}
		if !found {
			return nil
		}
	}
	return &longest
}

// halfSecond is the distance of the rule in internal/situation/row4.go: from the node's first
// question for ghost to the first time minus let a watch have it. Package fired is not asked for the
// second: it gives no time when any of its rules refuses the log, and the answer about the machine
// must not follow from that.
func halfSecond(dir string) *time.Duration {
	row, rowErr := rows.ClusterByNumber(4)
	log, logErr := record.ReadLog(path(dir, "b/minus.jsonl"))
	audit, auditErr := record.ReadAudit(path(dir, "b/audit.jsonl"))
	if errors.Join(rowErr, logErr, auditErr) != nil {
		return nil
	}
	_, ghost, _ := strings.Cut(row.Target, ":")
	released := firstSent(log, ghost)
	asked, err := situation.GhostAsked(audit)
	if err != nil || released == 0 {
		return nil
	}
	distance := time.Duration(released-asked) * time.Microsecond
	return &distance
}

// firstSent is when minus first let a watch have a change of this key, 0 if it never did.
func firstSent(log record.Log, key string) int64 {
	var sent []int64
	for _, m := range log.Messages() {
		if m.WatchResponse != nil && m.TOut != 0 &&
			slices.ContainsFunc(m.EventsOut, func(e record.Event) bool { return e.Key == key }) {
			sent = append(sent, m.TOut)
		}
	}
	if len(sent) == 0 {
		return 0
	}
	return slices.Min(sent)
}
