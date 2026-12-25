package fired

import (
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// notGone says that etcd refused for another reason: a revision still to come is OutOfRange too.
func notGone(stream int) edit {
	return closing(stream, func(c *record.Close) { c.Compacted = false })
}

// sentAfter closes a refusal that many seconds after etcd refused.
func sentAfter(stream int, s float64) edit {
	return closing(stream, func(c *record.Close) { c.T = c.TIn + int64(s*1e6) })
}

func status(stream int, name string) edit {
	return closing(stream, func(c *record.Close) { c.Status = name })
}

// pages edits what the given pages ask.
func pages(f func(*record.CallRequest), streams ...int) edit {
	var edits []edit
	for _, stream := range streams {
		edits = append(edits, asks(stream, f))
	}
	return both(edits...)
}

// passedOn makes an answered refusal one that minus left alone.
func passedOn(stream, own int) edit {
	return both(without1(own), without(func(each record.LogLine) bool {
		m, ok := each.(record.Message)
		return ok && m.Stream == stream && m.Dir == record.DirResponse
	}), closing(stream, func(c *record.Close) { c.Did, c.Status = "", "OutOfRange" }))
}

// answerAs edits what the client was sent for a refused page, and what etcd said to minus.
func answerAs(stream, own int, newest int64) edit {
	return both(told(stream, shows(5, newest)), told(own, shows(5, newest)))
}

// streamed makes the pages of the two refusals of a break, and those of minus, lists in parts.
var streamed = both(moved(5, rangeAll), moved(6, rangeAll), moved(7, rangeAll), moved(8, rangeAll))

// secondPart adds one more answer message to a stream of a page, sent at second t.
func secondPart(stream int, t float64, hash string, newest int64) edit {
	part := plain(stream, record.DirResponse, 2, t)
	part.HashIn, part.HashOut = hash, hash
	in, out := shows(5, newest), shows(5, newest)
	part.CallIn, part.CallOut = &record.Call{CallAnswer: &in}, &record.Call{CallAnswer: &out}
	return add(part)
}

func TestRefusedReadsEveryPartOfAList(t *testing.T) {
	sent := "was sent what etcd answered"
	// Both first messages show nothing newer than asked.
	old := both(streamed, answerAs(5, 6, 4), answerAs(7, 8, 4))
	refusesRows(t, []planted{
		{"the client got a part etcd did not send", 8, Break, both(streamed, secondPart(5, 3.25, "cc", 5)), sent},
		{"the client missed a part", 8, Break, both(streamed, secondPart(6, 3.25, "cc", 5)), sent},
		{"the client got another second part", 8, Break,
			both(streamed, secondPart(5, 3.25, "cc", 5), secondPart(6, 3.25, "dd", 5)), sent},
	})
	accepts(t, []planted{
		{"the newer change is in the first part", 8, Break,
			both(streamed, answerAs(7, 8, 4), secondPart(5, 3.25, "cc", 4), secondPart(6, 3.25, "cc", 4)), ""},
		{"the newer change is in the second part", 8, Break,
			both(old, secondPart(5, 3.25, "cc", 5), secondPart(6, 3.25, "cc", 5)), ""},
	})
}

// A write counts only if the refused read would have shown it.
func TestRefusedWriteIsInTheRange(t *testing.T) {
	written := "was written after the asked revision"
	// from makes the pages start at a key, as the next page of a list does.
	from := func(key string) edit { return pages(func(r *record.CallRequest) { r.Key = key }, 5, 6, 7) }
	upTo := func(end string) edit { return pages(func(r *record.CallRequest) { r.End = end }, 5, 6, 7) }
	getOf := func(key string) edit { return both(from(key), upTo("")) }
	// The pages reach past the prefix, and the write is there.
	beyond := both(upTo("/registry/t"), asks(4, onKey(secrets+"ghost")))
	refusesRows(t, []planted{
		{"written before the page's first key", 8, Twin, from(ghost + "\x00"), written},
		{"written before the page's first key", 8, Clean,
			asks(5, func(r *record.CallRequest) { r.Key = ghost + "\x00" }), written},
		{"written at the end of the range", 8, Twin, upTo(ghost), written},
		{"written under another prefix, in the range", 8, Twin, beyond, written},
		{"another key than the one read", 8, Twin, getOf(prefix + "other"), written},
	})
	accepts(t, []planted{
		{"the page's first key was written", 8, Twin, from(ghost), ""},
		{"the key read was written", 8, Twin, getOf(ghost), ""},
	})
}

func TestRefusedBreakRules(t *testing.T) {
	response := record.DirResponse
	each, same := "every refusal was answered", "the same but for the revision"
	one, sent := "one request of its own for each refusal", "was sent what etcd answered"
	only := "no other request of its own"
	refusesRows(t, []planted{
		{"no refusal", 8, Break, both(passedOn(5, 6), passedOn(7, 8), notGone(5), notGone(7)), "at least one refusal"},
		{"one of two answered", 8, Break, passedOn(7, 8), each},
		{"an answer the close line does not own up to", 8, Break,
			closing(7, func(c *record.Close) { c.Did = "" }), each},
		{"the answered call did not end well", 8, Break, status(7, "Canceled"), each},
		{"the own request has another limit", 8, Break,
			asks(8, func(r *record.CallRequest) { r.Limit = 2 }), same},
		{"the own request asks for another key", 8, Break, asks(8, onKey(secrets)), same},
		{"the own request has another end", 8, Break,
			asks(8, func(r *record.CallRequest) { r.End = prefix }), same},
		{"the own request asks for the revision", 8, Break,
			asks(8, func(r *record.CallRequest) { r.Asked = 4 }), same},
		{"the own request is another method", 8, Break, moved(8, rangeAll), same},
		{"no own request", 8, Break, without1(8), one},
		{"two own requests for one refusal", 8, Break,
			add(ownCall(5, 9, get, 3.07, page(0), shows(5, 5))...), only},
		{"an own request for nothing", 8, Break,
			add(ownCall(3, 9, erase, 3.07, remove(keep), said(6))...), only},
		{"the client got other bytes", 8, Break,
			line(7, response, func(m *record.Message) { m.HashIn, m.HashOut = "ee", "ee" }), sent},
		{"the client got nothing", 8, Break,
			line(7, response, func(m *record.Message) { unsent(m); m.CallOut = nil }), sent},
		{"nothing newer than asked", 8, Break, both(answerAs(5, 6, 4), answerAs(7, 8, 4)), "a change newer"},
		{"a refusal for a revision to come was answered", 8, Break, notGone(7), "only a refusal of gone history"},
		{"minus held an end", 8, Break, closing(3, func(c *record.Close) { c.Did = record.DidHeld }),
			"ends no call of its own accord"},
		{"a watch response held", 8, Break, add(held(answer(1, 3, 6, 7), 6.5)), "did is empty"},
	})
	accepts(t, []planted{
		{"one answer is newer", 8, Break, answerAs(5, 6, 4), ""},
	})
}

func TestRefusedTwinAndCleanRules(t *testing.T) {
	heldAll, once := "every refusal was held", "left at once"
	written, own := "was written after the asked revision", "etcd's status"
	asked5 := func(r *record.CallRequest) { r.Asked = 5 }
	other := asks(4, onKey(secrets+"ghost"))
	after := func(stream int) edit {
		return both(when(stream, record.DirRequest, 8, 8), when(stream, record.DirResponse, 8.1, 8.1),
			closing(stream, func(c *record.Close) { c.T = at(9) }))
	}
	refusesRows(t, []planted{
		{"no refusal", 8, Clean, without1(5), "at least one refusal"},
		{"a revision still to come", 8, Clean, notGone(5), "at least one refusal"},
		{"a refusal under another prefix", 8, Clean, asks(5, onKey(secrets)), "at least one refusal"},
		{"two of three held", 8, Twin,
			closing(7, func(c *record.Close) { c.Did = "" }), heldAll},
		{"held 1.9 seconds", 8, Twin, sentAfter(7, 1.9), heldAll},
		{"held 3 seconds", 8, Twin, sentAfter(7, 3), heldAll},
		{"left after 2 seconds", 8, Clean, sentAfter(5, 2), once},
		{"another status left", 8, Twin, status(7, "Unavailable"), own},
		{"another status left", 8, Clean, status(5, "Unavailable"), own},
		{"a held refusal that is none", 8, Twin, notGone(7), "only a refusal of gone history"},
		{"nothing written since", 8, Twin, without1(4), written},
		{"nothing written since", 8, Clean, without1(4), written},
		{"asked for the newest write", 8, Twin, pages(asked5, 5, 6, 7), written},
		{"the write was refused", 8, Clean, told(4, refused(5)), written},
		{"the write was under another prefix", 8, Clean, other, written},
		{"only read since", 8, Clean, asks(4, func(r *record.CallRequest) { r.Op = record.CallRange }), written},
		{"written after the refusal", 8, Clean, after(4), written},
		{"written as etcd refused", 8, Clean, when(4, record.DirResponse, 3.05, 3.05), written},
		{"minus made a call", 8, Twin, add(ownCall(5, 9, get, 3.07, page(0), shows(5, 5))...), "no call of its own"},
		{"minus answered", 8, Twin, closing(7, func(c *record.Close) { c.Did = record.DidAnswered }),
			"ends no call of its own accord"},
		{"minus held in a clean run", 8, Clean, closing(5, func(c *record.Close) { c.Did = record.DidHeld }),
			"ends no call of its own accord"},
	})
	accepts(t, []planted{
		{"held 2 seconds to the microsecond", 8, Twin, sentAfter(7, 2), ""},
		{"a revision still to come, passed on at once", 8, Twin,
			add(refusedPage(9, 6, 6.051, "", "OutOfRange")[:2]...), ""},
		{"one refusal has a write since", 8, Twin, pages(asked5, 6, 7), ""},
	})
}
