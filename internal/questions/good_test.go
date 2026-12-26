package questions

import "github.com/abd-ulbasit/etcd-minus-one/internal/record"

// at turns seconds since the start of the good run into the time of a file.
func at(seconds float64) int64 { return 1_000_000_000 + int64(seconds*1e6) }

var rootCA = record.Object{Name: "kube-root-ca.crt", Version: "3"}

// state is what an answer shows of keep and ghost, "" for not there.
type state struct{ keep, ghost string }

func (s state) list() record.Objects {
	objects := record.Objects{rootCA}
	if s.keep != "" {
		objects = append(objects, record.Object{Name: "keep", Version: s.keep})
	}
	if s.ghost != "" {
		objects = append(objects, record.Object{Name: "ghost", Version: s.ghost})
	}
	return objects
}

func get(name, version string) record.Objects {
	if version == "" {
		return record.Objects{}
	}
	return record.Objects{{Name: name, Version: version}}
}

func answer(round int, how, name string, from float64, objects record.Objects) record.Answer {
	return record.Answer{Start: at(from), End: at(from + 0.1), Round: round, How: how, Name: name, OK: true, Objects: objects}
}

func roundAt(number int, from float64, s state) []record.ObservationLine {
	return []record.ObservationLine{
		answer(number, record.HowGet, "keep", from, get("keep", s.keep)),
		answer(number, record.HowGet, "ghost", from+0.1, get("ghost", s.ghost)),
		answer(number, record.HowList, "", from+0.2, s.list()),
	}
}

func write(op, name, version string, from, to float64) record.Write {
	return record.Write{Start: at(from), End: at(to), Op: op, Name: name, OK: true, Version: version}
}

func event(watch int, typ, name, version string, t float64) record.Watch {
	return record.Watch{T: at(t), Watch: watch, Type: typ, Name: name, Version: version}
}

func open(watch int, version string, t float64, s state) record.Watch {
	return record.Watch{T: at(t), Watch: watch, Type: record.TypeOpen, Version: version, Objects: s.list()}
}

var (
	before = state{keep: "10", ghost: "11"}
	gone   = state{keep: "10"}
	after  = state{keep: "13"}
)

// good is a run in which nothing is wrong.
func good() record.Observation { return edited(func(*record.Observation) {}) }

// draft is good before what follows from its writes is added, see finish. An edit is made to the
// draft, so that what it changes gets the marks of the version it shows. The writes are at second 1, 3, 41 (the delete) and 42.5
// (the update, confirmed at 43). Rounds come every second until 103, then every 10 seconds, and
// again every second after the restart.
func draft() record.Observation {
	lines := []record.ObservationLine{
		write(record.OpCreate, "keep", "10", 1, 2),
		write(record.OpCreate, "ghost", "11", 3, 4),
		answer(0, record.HowList, "", 5, before.list()),
		open(1, "11", 7, before),
	}
	number := 0
	rounds := func(from, to, step float64) {
		for t := from; t <= to; t += step {
			number++
			s := before
			if t >= 43 {
				s = after
			} else if t >= 42 {
				s = gone
			}
			lines = append(lines, roundAt(number, t, s)...)
		}
	}
	rounds(8, 40, 1)
	lines = append(lines, event(1, record.TypeModified, "kube-root-ca.crt", "3", 40.5),
		write(record.OpDelete, "ghost", "", 41, 42), event(1, record.TypeDeleted, "ghost", "12", 41.5))
	rounds(41, 41, 1)
	// The list right after the delete. It overlaps the update and shows the state before it.
	lines = append(lines, answer(0, record.HowList, "", 42.45, gone.list()),
		write(record.OpUpdate, "keep", "13", 42.5, 43), event(1, record.TypeModified, "keep", "13", 42.9))
	rounds(42, 102, 1)
	rounds(113, 203, 10)
	lines = append(lines, event(1, record.TypeBookmark, "", "13", 205),
		record.Restart{Start: at(210), Ready: at(220)},
		event(1, record.TypeClosed, "", "", 211),
		answer(0, record.HowList, "", 221, after.list()),
		open(2, "13", 223, after))
	rounds(224, 284, 1)
	lines = append(lines, event(2, record.TypeClosed, "", "", 285))
	return record.Observation{Run: record.Run{ID: "r", Part: record.PartB, Commit: "c"}, Lines: lines}
}
