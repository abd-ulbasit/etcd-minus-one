package fired

import (
	"fmt"
	"slices"
	"strings"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// refusal is a call of the client under the prefix that etcd refused because its history is gone.
// The close line says so: the status alone does not.
type refusal struct {
	unary
	end record.Close
}

// checkRefused is for row 8. In the break minus asks again without the revision, each time, and
// the client gets newer data as if it were the old page. The twin holds each refusal and passes
// it on. A clean run has at least one refusal too.
func checkRefused(x index, variant Variant, prefix string, late int64) (Report, error) {
	if err := x.checkNoMark(); err != nil {
		return Report{}, err
	}
	refusals := x.refusals(prefix)
	if len(refusals) == 0 {
		return Report{}, fmt.Errorf("rule: there is at least one refusal of a read under %s as compacted: none", prefix)
	}
	if err := x.checkOnlyRefusalsTouched(refusals); err != nil {
		return Report{}, err
	}
	var err error
	if variant == Break {
		err = x.checkAllAnswered(refusals)
	} else if err = checkAllPassedOn(variant, refusals, late); err == nil {
		err = x.checkWrittenSince(refusals, prefix)
	}
	if err != nil {
		return Report{}, err
	}
	first := refusals[0]
	return Report{Revision: first.asks().Asked, FirstSeen: first.end.Ending.TIn, Compactions: x.compactions()}, nil
}

func (x index) refusals(prefix string) []refusal {
	var refusals []refusal
	for _, c := range x.clientCalls() {
		end := x.closes[c.stream] // a stream that never closed has no Ending
		if end.Ending != nil && end.Ending.Compacted && strings.HasPrefix(c.asks().Key, prefix) {
			refusals = append(refusals, refusal{c, end})
		}
	}
	return refusals
}

// checkOnlyRefusalsTouched refuses a held or answered end on any other call.
func (x index) checkOnlyRefusalsTouched(refusals []refusal) error {
	others := 0
	for _, c := range x.closes {
		if c.Ending != nil && c.Ending.Did != record.DidNothing {
			others++
		}
	}
	for _, r := range refusals {
		if r.end.Ending.Did != record.DidNothing {
			others--
		}
	}
	if others != 0 {
		return fmt.Errorf("rule: only a refusal of gone history under the prefix is held or answered: "+
			"%d other ends are", others)
	}
	return nil
}

func (x index) checkAllAnswered(refusals []refusal) error {
	owns := map[int][]unary{} // by the stream of the client they were made for
	made := 0
	for _, c := range x.calls() {
		if of := x.opens[c.stream].For; of != 0 {
			owns[of] = append(owns[of], c)
			made++
		}
	}
	newer := false
	for _, r := range refusals {
		if r.end.Ending.Did != record.DidAnswered || r.end.Status != "OK" {
			return fmt.Errorf("rule: every refusal was answered, and the call ended OK: stream %d", r.stream)
		}
		own := owns[r.stream]
		// With none left over below, this also says that there is only one.
		if len(own) == 0 {
			return fmt.Errorf("rule: minus makes one request of its own for each refusal: none for stream %d",
				r.stream)
		}
		if err := checkAnswer(r, own[0]); err != nil {
			return err
		}
		newer = newer || r.told().Newest > r.asks().Asked
	}
	if made != len(refusals) {
		return fmt.Errorf("rule: minus makes no other request of its own: %d for %d refusals", made, len(refusals))
	}
	if !newer {
		return fmt.Errorf("rule: at least one answer has a change newer than the asked revision")
	}
	return nil
}

func checkAnswer(r refusal, own unary) error {
	want := r.asks()
	want.Asked = 0
	if own.method != r.method || own.asks() != want {
		return fmt.Errorf("rule: the own request is the same but for the revision: stream %d asks %+v, "+
			"stream %d asked %+v", own.stream, own.asks(), r.stream, r.asks())
	}
	sameBytes := func(a, b record.Message) bool { return a.HashIn == b.HashIn }
	if !r.answered() || !own.answered() || !slices.EqualFunc(r.answers, own.answers, sameBytes) {
		return fmt.Errorf("rule: the client was sent what etcd answered to the own request, which ended OK: "+
			"stream %d", r.stream)
	}
	return nil
}

// checkAllPassedOn wants each refusal to leave as etcd sent it: after the delay of the row in the
// twin, and sooner than that in a clean run.
func checkAllPassedOn(variant Variant, refusals []refusal, late int64) error {
	for _, r := range refusals {
		wait := r.end.T - r.end.Ending.TIn
		held := r.end.Ending.Did == record.DidHeld && wait >= late && wait < blockTimeout.Microseconds()
		switch {
		case variant == Twin && !held:
			return fmt.Errorf("rule: every refusal was held, %d us or more and less than %v: stream %d, "+
				"did %q after %d us", late, blockTimeout, r.stream, r.end.Ending.Did, wait)
		case variant == Clean && wait >= late:
			return fmt.Errorf("rule: in a clean run every refusal left at once: stream %d after %d us", r.stream, wait)
		case r.end.Status != r.end.Ending.StatusIn:
			return fmt.Errorf("rule: a refusal leaves with etcd's status: stream %d has %q for %q",
				r.stream, r.end.Status, r.end.Ending.StatusIn)
		}
	}
	return nil
}

// covers says that a read of what r asks for would have shown the key.
func covers(r record.CallRequest, key string) bool {
	if r.End == "" {
		return key == r.Key
	}
	return key >= r.Key && key < r.End
}

// checkWrittenSince wants old and current data of a refused read to differ, or the run could show
// nothing. So the write is of a key that this read asked for: the next page of a list starts
// behind the keys of the one before.
func (x index) checkWrittenSince(refusals []refusal, prefix string) error {
	for _, c := range x.clientCalls() {
		key := c.asks().Key
		written := c.asks().Op == record.CallPut && strings.HasPrefix(key, prefix) && c.told().Accepted
		for _, r := range refusals {
			if written && covers(r.asks(), key) && c.told().Revision > r.asks().Asked && c.answer.TIn < r.end.Ending.TIn {
				return nil
			}
		}
	}
	return fmt.Errorf("rule: a key under %s that a refused read asked for was written after the asked "+
		"revision and before the refusal", prefix)
}
