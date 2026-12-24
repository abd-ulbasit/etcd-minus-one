package questions

import (
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// The limits of format 2 to the microsecond. Most cannot be reached with a whole run, so the parts
// are asked directly.

// A round that begins as watch 3 opens has its copy, and one that also ends as the restart starts
// is a round in which it was seen.
func TestSecondClientOnTheLimit(t *testing.T) {
	r := &run{v2: true, restart: record.Restart{Start: at(100), Ready: at(110)}, later: record.Write{Start: at(99)},
		writes: []record.Write{write(record.OpCreate, "keep", "10", 1, 2)}}
	r.opens[2], r.opens[3] = open(2, "1", 120, state{}), open(3, "1", 50, state{keep: "10"})
	r.watches[1] = []record.Watch{open(1, "1", 3, state{keep: "10"})}
	r.opens[1] = r.watches[1][0]
	r.watches[3] = []record.Watch{r.opens[3], event(3, record.TypeClosed, "", "", 110)}
	rd := round{number: 1, start: at(50), end: at(100)}
	r.rounds = []round{rd}
	if err := r.checkSecond(); err != nil {
		t.Error(err)
	}
	if _, list, err := r.shown(rd); err != nil || len(list.copies) != 2 {
		t.Errorf("got %+v, %v", list, err)
	}
}

// A write that only the OPEN of watch 3 shows has reached it. A delete cannot be seen there.
func TestWhatTheOpenOfTheSecondClientReached(t *testing.T) {
	r := &run{writes: []record.Write{
		write(record.OpCreate, "keep", "10", 1, 2), write(record.OpCreate, "ghost", "11", 3, 4),
		write(record.OpDelete, "ghost", "", 5, 6), write(record.OpUpdate, "keep", "13", 7, 8),
	}}
	r.opens[3] = open(3, "1", 6.5, state{keep: "10"})
	r.watches[3] = []record.Watch{r.opens[3]}
	if got := r.missedBySecond(); got != at(3) {
		t.Errorf("got %d", got)
	}
}

// The round that begins as the last step ends is one after it.
func TestRoundAsTheLastStepEnds(t *testing.T) {
	at1 := func(s float64) round { return round{start: at(s), end: at(s)} }
	r := &run{writes: []record.Write{write(record.OpCreate, "keep", "10", 1, 2)},
		change: record.Write{Start: at(40)}, lastStep: at(62),
		restart: record.Restart{Start: at(80), Ready: at(90)}, rounds: []round{at1(32), at1(62), at1(100)}}
	r.opens[1], r.opens[2] = open(1, "1", 3, state{}), open(2, "1", 95, state{})
	if err := r.checkRounds(); err != nil {
		t.Error(err)
	}
}

// The put-back may begin in the microsecond the create ended.
func TestPutBackAsTheCreateEnds(t *testing.T) {
	r := &run{lastStep: 10, outages: []record.Outage{{Start: 10, Ready: 20}}}
	if err := r.putBack(); err != nil || r.lastStep != 20 {
		t.Error(err, r.lastStep)
	}
}
