package agree

// Did the client of a twin, and of the break of row 4, meet the delay? Without that, a twin shows that nothing happens when
// nobody looks. The rows 1 to 4 have their rule in answers.go.

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func listWhileLate(o record.Observation, change record.Write, _ time.Duration) error {
	return listedWhileLate(o, change)
}

// listWhileHeld is for the break of row 4. minus got the change after the client began to ask for it, so
// it held the change until late after that at least. The watch is not asked: whether it was ever told is
// what the break is run for.
func listWhileHeld(o record.Observation, change record.Write, late time.Duration) error {
	for _, a := range o.Answers() {
		if a.OK && a.How == record.HowList && a.Start >= change.End && took(change.Start, a.Start) < late {
			return nil
		}
	}
	return fmt.Errorf("no list began while minus held the %s", change.Op)
}

func took(start, end int64) time.Duration { return time.Duration(end-start) * time.Microsecond }

// slowUpdateAroundAnother is for row 5: one update was late, and the other came and went inside it.
func slowUpdateAroundAnother(o record.Observation, _ record.Write, late time.Duration) error {
	updates := ghostUpdates(o)
	for i, slow := range updates {
		if took(slow.Start, slow.End) < late {
			continue
		}
		for j, other := range updates {
			if i != j && other.Start >= slow.Start && other.End <= slow.End {
				return nil
			}
		}
	}
	return fmt.Errorf("no update of ghost took %s or more with the other one begun and ended inside it", late)
}

// slowCreate is for row 6, where the change is the create.
func slowCreate(_ record.Observation, change record.Write, late time.Duration) error {
	if got := took(change.Start, change.End); got < late {
		return fmt.Errorf("the create of ghost took %s, want %s or more", got, late)
	}
	return nil
}

// watchGotCreate is for row 7, where nothing is late: the two outages are what a twin has to meet,
// and checkOutages wants them.
func watchGotCreate(o record.Observation, change record.Write, _ time.Duration) error {
	if arrival(o, change) == 0 {
		return fmt.Errorf("the %s of ghost never arrived on the watch", change.Op)
	}
	return nil
}

// slowRefusedPages is for row 8. With no refused page at all the twin was never in the situation.
func slowRefusedPages(o record.Observation, _ record.Write, late time.Duration) error {
	refused := false
	for _, a := range o.Answers() {
		if !refusedAsExpired(a) {
			continue
		}
		refused = true
		if got := took(a.Start, a.End); got < late {
			return fmt.Errorf("a refused page two took %s, want %s or more", got, late)
		}
	}
	if !refused {
		return errors.New("no page two was refused")
	}
	return nil
}

// slowGet is for row 9. The read that counts is the next request after the update: the second client
// asks for ghost too, later.
func slowGet(o record.Observation, change record.Write, late time.Duration) error {
	after := slices.DeleteFunc(o.Answers(), func(a record.Answer) bool { return a.Start < change.End })
	byStart := func(a, b record.Answer) int { return cmp.Compare(a.Start, b.Start) }
	// Only a get has a name.
	if len(after) == 0 || slices.MinFunc(after, byStart).Name != ghost {
		return errors.New("there is no get of ghost right after the update")
	}
	next := slices.MinFunc(after, byStart)
	if got := took(next.Start, next.End); got < late {
		return fmt.Errorf("the get of ghost right after the update took %s, want %s or more", got, late)
	}
	return nil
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
