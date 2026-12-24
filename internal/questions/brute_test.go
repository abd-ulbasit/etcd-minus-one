package questions

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// The rule for writes that overlap is checked against the plain thing it stands for: try every
// order of the writes in which a write that ended before another began comes first. Nothing here
// uses beganAfter or followed.

// oneObject makes the writes of ghost: a create, then updates alone or two at once, and now and
// then a delete and a new create.
func oneObject(r *rand.Rand) []record.Write {
	var writes []record.Write
	t := int64(10)
	add := func(op string, from, to int64) {
		n := strconv.Itoa(len(writes) + 1)
		w := record.Write{Start: from, End: to, Op: op, Name: "ghost", OK: true, Version: "v" + n, Mark: "w" + n}
		if op == record.OpDelete {
			w.Version, w.Mark = "", ""
		}
		writes = append(writes, w)
		t = max(t, to) + r.Int64N(4)
	}
	add(record.OpCreate, t, t+1+r.Int64N(5))
	paired := false
	for range 1 + r.IntN(3) {
		switch {
		case r.IntN(4) == 0:
			add(record.OpDelete, t, t+1+r.Int64N(5))
			add(record.OpCreate, t, t+1+r.Int64N(5))
		case !paired:
			paired = true
			from, length := t, 2+r.Int64N(8)
			add(record.OpUpdate, from, from+length)
			second := from + r.Int64N(length)
			add(record.OpUpdate, second, second+1+r.Int64N(8))
		default:
			add(record.OpUpdate, t, t+1+r.Int64N(5))
		}
	}
	if r.IntN(4) == 0 {
		add(record.OpDelete, t, t+1+r.Int64N(5))
	}
	return writes
}

// orders are all the orders that the times allow.
func orders(writes []record.Write) [][]record.Write {
	if len(writes) == 0 {
		return [][]record.Write{nil}
	}
	var all [][]record.Write
	for i, w := range writes {
		if slices.ContainsFunc(writes, func(v record.Write) bool { return v != w && v.End <= w.Start }) {
			continue
		}
		rest := slices.Delete(slices.Clone(writes), i, i+1)
		for _, order := range orders(rest) {
			all = append(all, append([]record.Write{w}, order...))
		}
	}
	return all
}

type seen struct {
	version string
	marks   []string
}

// states are what a read from start to end may find: in each order, after every number of writes
// that has all the confirmed ones and none that had not begun.
func states(writes []record.Write, start, end int64) []seen {
	var all []seen
	for _, order := range orders(writes) {
		for n := range len(order) + 1 {
			missed := slices.ContainsFunc(order[n:], func(w record.Write) bool { return w.End < start })
			tooSoon := slices.ContainsFunc(order[:n], func(w record.Write) bool { return w.Start >= end })
			if missed || tooSoon {
				continue
			}
			now := seen{}
			for _, w := range order[:n] {
				switch w.Op {
				case record.OpCreate:
					now = seen{w.Version, []string{w.Mark}}
				case record.OpUpdate:
					now = seen{w.Version, append(slices.Clone(now.marks), w.Mark)}
				default:
					now = seen{}
				}
			}
			all = append(all, now)
		}
	}
	return all
}

func versionsAgree(t *testing.T, writes []record.Write, start, end int64, found []seen) {
	t.Helper()
	versions := []string{""}
	for _, w := range writes {
		if w.Version != "" {
			versions = append(versions, w.Version)
		}
	}
	for _, v := range versions {
		want := slices.ContainsFunc(found, func(s seen) bool { return s.version == v })
		if got := allowed(writes, "ghost", v, start, end); got != want {
			t.Fatalf("version %q read from %d to %d: the rule says %v, the orders %v\n%+v", v, start, end, got, want, writes)
		}
	}
}

// marksAgree: the rule must allow every mark that some order shows and no other, and must ask for
// the marks of confirmed writes that every order shows, and for no other.
func marksAgree(t *testing.T, writes []record.Write, start, end int64, found []seen) {
	t.Helper()
	found = slices.DeleteFunc(found, func(s seen) bool { return s.version == "" })
	if len(found) == 0 {
		return
	}
	var may []string
	for _, s := range found {
		may = append(may, s.marks...)
	}
	slices.Sort(may)
	may = slices.Compact(may)
	accepts := func(marks []string) bool {
		return wrongMarks(writes, record.Object{Name: "ghost", Version: "v", Marks: marks}, start, end) == ""
	}
	bad := func(what, mark string) {
		t.Fatalf("read from %d to %d: %s %s; the orders may show %v\n%+v", start, end, what, mark, may, writes)
	}
	if !accepts(may) {
		bad("the rule refuses all of", "")
	}
	for _, w := range writes {
		if w.Mark == "" {
			continue
		}
		if !slices.Contains(may, w.Mark) {
			if accepts(append(slices.Clone(may), w.Mark)) {
				bad("the rule allows", w.Mark)
			}
			continue
		}
		always := !slices.ContainsFunc(found, func(s seen) bool { return !slices.Contains(s.marks, w.Mark) })
		without := slices.DeleteFunc(slices.Clone(may), func(m string) bool { return m == w.Mark })
		if required := !accepts(without); required != (always && w.End < start) {
			bad("the rule is wrong about needing", w.Mark)
		}
	}
}

func TestEveryOrderOfOverlappingWrites(t *testing.T) {
	const seed = 70
	t.Logf("seed %d", seed)
	r := rand.New(rand.NewPCG(seed, seed))
	for range 2000 {
		writes := oneObject(r)
		last := int64(0)
		for _, w := range writes {
			last = max(last, w.End)
		}
		for range 50 {
			start := r.Int64N(last + 5)
			end := start + r.Int64N(12)
			versionsAgree(t, writes, start, end, states(writes, start, end))
			marksAgree(t, writes, start, end, states(writes, start, end))
		}
	}
}

// A watch is right if it showed one of the orders, only late if it showed the beginning of one,
// and wrong otherwise. Every sequence of changes up to one longer than the writes is tried.
func TestEveryOrderTheWatchMayShow(t *testing.T) {
	const seed = 71
	t.Logf("seed %d", seed)
	r := rand.New(rand.NewPCG(seed, seed))
	for range 40 {
		writes := oneObject(r)
		if len(writes) > 5 {
			continue
		}
		var events []record.Watch
		for _, w := range writes {
			events = append(events, record.Watch{Watch: 1, Type: eventType[w.Op], Name: w.Name, Version: w.Version})
		}
		all := orders(writes)
		var try func(shown []record.Watch)
		try = func(shown []record.Watch) {
			want := No
			for _, order := range all {
				if len(shown) <= len(order) && slices.EqualFunc(order[:len(shown)], shown, Causes) {
					if want = CannotJudge; len(shown) == len(order) {
						want = Yes
						break
					}
				}
			}
			judge := &run{writes: writes, watches: [4][]record.Watch{1: shown}}
			if got, _ := judge.inOrder(); got.Verdict != want {
				t.Fatalf("got %v, want %v\nshown %+v\nwrites %+v", got, want, shown, writes)
			}
			if len(shown) <= len(writes) && want != No {
				for _, e := range events {
					try(append(slices.Clone(shown), e))
				}
			}
		}
		try(nil)
	}
}
