package questions

import (
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// These limits cannot be reached through Judge with a whole run, so the parts are asked directly.

// The copy at a time has every change up to and including that time. A line about the watch
// itself changes nothing and does not end it.
func TestCopyAtTheVeryTimeOfAChange(t *testing.T) {
	r := &run{}
	r.opens[1] = open(1, "1", 1, state{})
	r.watches[1] = []record.Watch{r.opens[1], event(1, record.TypeError, "", "", 2),
		event(1, record.TypeAdded, "keep", "10", 2)}
	got, err := r.copyAt(1, at(2))
	if err != nil || got["keep"] != "10" {
		t.Errorf("got %v, %v", got, err)
	}
}

// A round of no length, asked in the microsecond the missing write began, is excused too.
func TestStalledAsTheRoundBegins(t *testing.T) {
	r := &run{writes: []record.Write{write(record.OpCreate, "keep", "10", 1, 2),
		write(record.OpUpdate, "keep", "13", 100, 101)}}
	r.opens[1] = open(1, "1", 3, state{keep: "10"})
	r.watches[1] = []record.Watch{r.opens[1]}
	list := record.Answer{Start: at(100), End: at(100), How: record.HowList, Objects: state{keep: "13"}.list()}
	get := record.Answer{Start: at(100), End: at(100), How: record.HowGet, Name: "keep", Objects: get("keep", "13")}
	r.restart.Ready = at(200)
	r.rounds = []round{{number: 1, start: at(100), end: at(100), answers: []record.Answer{get, list}}}
	if got := r.agreement(at(100)); got.Verdict != CannotJudge {
		t.Errorf("got %+v", got)
	}
}

// The first write of all is held to the same rule as the others.
func TestAChangeBeforeTheFirstWrite(t *testing.T) {
	r := &run{writes: []record.Write{write(record.OpCreate, "keep", "10", 5, 6)}}
	r.watches[1] = []record.Watch{event(1, record.TypeAdded, "keep", "10", 4)}
	if err := r.checkCauses(); err == nil {
		t.Error("accepted")
	}
}
