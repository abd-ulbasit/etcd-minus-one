package fired

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// flow is one direction of one stream. minus keeps order within a flow and not between flows.
type flow struct {
	stream int
	dir    string
}

type index struct {
	opens  map[int]record.Open
	closes map[int]record.Close
	flows  map[flow][]record.Message // sorted by pos
	order  []flow                    // the flows, sorted, so that the same log gives the same error
	// cluster says that the run was in a whole cluster: see outages.
	cluster bool
}

// indexLog sorts the lines by stream and checks that each stream was opened before anything
// else was written of it.
func indexLog(log record.Log) (index, error) {
	x := index{opens: map[int]record.Open{}, closes: map[int]record.Close{}, flows: map[flow][]record.Message{}}
	for _, line := range log.Lines {
		switch l := line.(type) {
		case record.Open:
			if _, twice := x.opens[l.Stream]; twice {
				return x, fmt.Errorf("rule: every stream is opened once: stream %d", l.Stream)
			}
			x.opens[l.Stream] = l
		case record.Close:
			if _, twice := x.closes[l.Stream]; twice {
				return x, fmt.Errorf("rule: every stream is closed once: stream %d", l.Stream)
			}
			if err := x.opened(l.Stream); err != nil {
				return x, err
			}
			x.closes[l.Stream] = l
		case record.Message:
			if err := x.opened(l.Stream); err != nil {
				return x, err
			}
			f := flow{l.Stream, l.Dir}
			x.flows[f] = append(x.flows[f], l)
		}
	}
	x.sort()
	return x, nil
}

func (x index) opened(stream int) error {
	if _, open := x.opens[stream]; !open {
		return fmt.Errorf("rule: every stream is opened before use: stream %d", stream)
	}
	return nil
}

func (x *index) sort() {
	for f, messages := range x.flows {
		slices.SortStableFunc(messages, func(a, b record.Message) int { return cmp.Compare(a.Pos, b.Pos) })
		x.order = append(x.order, f)
	}
	slices.SortFunc(x.order, func(a, b flow) int {
		return cmp.Or(cmp.Compare(a.stream, b.stream), cmp.Compare(a.dir, b.dir))
	})
}

// compactions are the times at which a successful Compact call ended.
func (x index) compactions() []int64 {
	var times []int64
	for stream, c := range x.closes {
		if x.opens[stream].Method == methodCompact && c.Status == "OK" {
			times = append(times, c.T)
		}
	}
	slices.Sort(times)
	return times
}
