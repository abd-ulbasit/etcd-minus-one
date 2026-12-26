package agree

// What agree asks of one row and not of every row. It is one table, so that the rows can be read
// beside each other.

import (
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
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
	// metInBreak is the same for a break, or nil where a break is not asked. Row 4 keeps its change from
	// the watches in the break too, and without a list in that time its answers could be right only
	// because nobody looked.
	metInBreak func(o record.Observation, change record.Write, late time.Duration) error
}

var rowRules = map[int]rowRule{
	1: {theChange, listWhileLate, nil},
	2: {theChange, listWhileLate, nil},
	3: {theChange, listWhileLate, nil},
	4: {theChange, listWhileLate, listWhileHeld},
	// In row 5 the log tells of the other update, which minus saw while the row's change was out.
	5: {theChange, slowUpdateAroundAnother, nil},
	6: {theChange, slowCreate, nil},
	7: {theChange, watchGotCreate, nil},
	8: {pageTwos, slowRefusedPages, nil},
	9: {theChange, slowGet, nil},
}

// seenLate is how long after the answer to a write minus may first see it. etcd sends the change to
// the watch at about the time it answers, so this leaves room for a slow machine only.
const seenLate = 5 * time.Second

func during(w record.Write) span { return span{w.Start, w.End + seenLate.Microseconds()} }

// sawARefusal says that the log of minus does not tell of the change in this row: what it first saw
// is etcd's refusal of a page.
func sawARefusal(row rows.Row) bool { return row.Flag == record.FlagAnswerCompacted }

func theChange(_ record.Observation, change record.Write) []span { return []span{during(change)} }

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
