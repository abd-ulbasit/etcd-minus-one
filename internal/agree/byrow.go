package agree

// What agree asks of one row and not of every row. It is one table, so that the rows can be read
// beside each other.

import (
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// span is a time, from and to both inside, in microseconds.
type span struct{ from, to int64 }

// rowRule is what one row has of its own.
type rowRule struct {
	// requests are the times in one of which minus must first have seen what its log tells of. That is
	// what says that the log and the observation are of one run. Both clocks are those of one machine.
	requests func(o record.Observation, change record.Write) []span
	// met says why the client of a twin did not meet the delay, or nil. docs/milestones/2.md has the rule.
	met func(o record.Observation, change record.Write, late time.Duration) error
}

var rowRules = map[int]rowRule{
	1: {theChange, listWhileLate},
	2: {theChange, listWhileLate},
	3: {theChange, listWhileLate},
	4: {theChange, listWhileLate},
	5: {anyUpdate, slowUpdateAroundAnother},
	6: {theChange, slowCreate},
	7: {theChange, watchGotCreate},
	8: {pageTwos, slowRefusedPages},
	9: {theChange, slowGet},
}

// seenLate is how long after the answer to a write minus may first see it. etcd sends the change to
// the watch at about the time it answers, so this leaves room for a slow machine only.
const seenLate = 5 * time.Second

func during(w record.Write) span { return span{w.Start, w.End + seenLate.Microseconds()} }

func theChange(_ record.Observation, change record.Write) []span { return []span{during(change)} }

// anyUpdate is for row 5. Its log tells of the update that was confirmed while the other was late,
// which may be either of the two.
func anyUpdate(o record.Observation, _ record.Write) []span {
	var spans []span
	for _, w := range ghostUpdates(o) {
		spans = append(spans, during(w))
	}
	return spans
}

// pageTwos is for row 8. Its log tells of a refusal, long after the update: etcd refuses while a page
// two is out, so there is no time to spare on either side.
func pageTwos(o record.Observation, _ record.Write) []span {
	var spans []span
	for _, a := range o.Answers() {
		if a.Page == 2 {
			spans = append(spans, span{a.Start, a.End})
		}
	}
	return spans
}

func ghostUpdates(o record.Observation) []record.Write {
	var updates []record.Write
	for _, w := range o.Writes() {
		if w.Name == ghost && w.Op == record.OpUpdate {
			updates = append(updates, w)
		}
	}
	return updates
}
