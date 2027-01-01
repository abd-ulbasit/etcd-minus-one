package questions

import (
	"errors"
	"fmt"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const (
	// quietTime is how long after a write question 2 starts to ask. From the PRD.
	quietTime = int64(30 * time.Second / time.Microsecond)
	// longestGap is how long the rounds may stop. The slowest pace is one every 10 seconds.
	longestGap = int64(30 * time.Second / time.Microsecond)
)

// round is one get of keep, one get of ghost and one list under one number.
type round struct {
	number     int
	answers    []record.Answer
	start, end int64
}

// groupRounds makes the rounds. Answers of round 0 are those outside the rounds: the list each
// watch begins from, the one right after the delete, the gets of the second client, the get of ghost
// and the list that end an outage, the get of row 9 and page one of row 8.
func (r *run) groupRounds() error {
	for _, a := range r.answers {
		if a.Round == 0 {
			continue
		}
		last := len(r.rounds) - 1
		if last < 0 || a.Round > r.rounds[last].number {
			r.rounds = append(r.rounds, round{number: a.Round, start: a.Start})
			last++
		}
		now := &r.rounds[last]
		if a.Round < now.number {
			return fmt.Errorf("times go back: round %d comes after round %d", a.Round, now.number)
		}
		if a.Start < now.end || (last > 0 && a.Start < r.rounds[last-1].end) {
			return fmt.Errorf("times go back in round %d", a.Round)
		}
		now.answers, now.end = append(now.answers, a), a.End
	}
	for _, rd := range r.rounds {
		if err := rd.whole(); err != nil {
			return err
		}
	}
	if len(r.rounds) == 0 {
		return errors.New("there are no rounds")
	}
	return nil
}

func (rd round) whole() error {
	count := map[string]int{}
	for _, a := range rd.answers {
		count[a.How+" "+a.Name]++
	}
	for _, wanted := range []string{record.HowGet + " " + keep, record.HowGet + " " + ghost, record.HowList + " "} {
		if count[wanted] != 1 {
			return fmt.Errorf("round %d has %d of %q, not 1", rd.number, count[wanted], wanted)
		}
	}
	return nil
}

// checkRounds wants rounds everywhere there is something to see, each with its watch open.
func (r *run) checkRounds() error {
	for _, a := range r.answers {
		if a.End > r.restart.Start && a.Start < r.restart.Ready {
			return fmt.Errorf("a %s at %d was asked during the restart", a.How, a.Start)
		}
	}
	var before, after, restarted []round
	for _, rd := range r.rounds {
		if open := r.opens[r.watchAt(rd)].T; rd.start < open {
			return fmt.Errorf("round %d began before watch %d opened", rd.number, r.watchAt(rd))
		}
		switch {
		case rd.start >= r.restart.Ready:
			restarted = append(restarted, rd)
		case rd.end <= r.change.Start:
			before = append(before, rd)
		case rd.start >= r.lastStep:
			after = append(after, rd)
		}
	}
	switch {
	case !r.anyQuiet(before):
		return fmt.Errorf("no full round in a quiet time before the %s", r.change.Op)
	case !r.anyQuiet(after):
		return fmt.Errorf("no full round in the quiet time after the %s", r.change.Op)
	case !r.anyQuiet(restarted):
		return errors.New("no full round in a quiet time after the restart")
	}
	return r.checkGaps()
}

// checkGaps looks at the time without a round. An outage and the restart are pauses: the time on
// both sides of each counts, not the time inside.
func (r *run) checkGaps() error {
	var pauses []record.Restart
	for _, o := range r.outages {
		pauses = append(pauses, record.Restart{Start: o.Start, Ready: o.Ready})
	}
	pauses = append(pauses, r.restart)
	last := r.rounds[0].end
	for _, rd := range r.rounds {
		for len(pauses) > 0 && rd.start >= pauses[0].Ready {
			if pauses[0].Start-last > longestGap {
				what := "the restart"
				if len(pauses) > 1 {
					what = "etcd was stopped"
				}
				return fmt.Errorf("more than 30 seconds without a round before %s", what)
			}
			last, pauses = max(last, pauses[0].Ready), pauses[1:]
		}
		if rd.start-last > longestGap {
			return fmt.Errorf("more than 30 seconds without a round before round %d", rd.number)
		}
		last = rd.end
	}
	return nil
}

// watchAt is the watch whose copy belongs to a round.
func (r *run) watchAt(rd round) int {
	if rd.start >= r.restart.Ready {
		return 2
	}
	return 1
}

// quiet says whether the last write ended 30 seconds or more before the round, and no other
// began before the round was over.
func (r *run) quiet(rd round) bool {
	written := false
	for _, w := range r.writes {
		if w.Start >= rd.end {
			continue
		}
		if w.End+quietTime > rd.start {
			return false
		}
		written = true
	}
	return written
}

func (r *run) anyQuiet(rounds []round) bool {
	for _, rd := range rounds {
		if r.quiet(rd) {
			return true
		}
	}
	return false
}
