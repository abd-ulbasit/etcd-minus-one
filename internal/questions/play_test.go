package questions

import (
	"cmp"
	"slices"
	"strconv"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// play makes a good run of one row. The row's steps are around second 41. In every row
// the second client asks two gets and a list from 50.2, opens at 50.5, and keep is updated at 51. A
// write takes effect when it ends.
// Row 7 is the twin: etcd is stopped from 10 to 14 and from 45 to 50. Row 8 asks page one, of ghost
// alone, at 20.5 and page two, of the rest, in every round after it.

var stepsOf = map[int][]record.Write{
	1: {write(record.OpDelete, "ghost", "", 41, 42)},
	2: {write(record.OpUpdate, "ghost", "", 41, 41.4), write(record.OpDelete, "ghost", "", 41.5, 42)},
	3: {write(record.OpCreate, "ghost", "", 41, 42)},
	4: {write(record.OpCreate, "ghost", "", 41, 42)},
	5: {write(record.OpUpdate, "ghost", "", 41, 43), write(record.OpUpdate, "ghost", "", 41.5, 42)},
	6: {write(record.OpCreate, "ghost", "", 41, 42)},
	7: {write(record.OpCreate, "ghost", "", 41, 42)},
	8: {write(record.OpUpdate, "ghost", "", 41, 42)},
	9: {write(record.OpUpdate, "ghost", "", 41, 42)},
}

// workload is the writes of a run, with a version and a mark for each, in the order they started.
func workload(number int, extra []record.Write) []record.Write {
	writes := []record.Write{write(record.OpCreate, "keep", "", 1, 2)}
	if number != 3 && number != 4 && number != 6 && number != 7 {
		writes = append(writes, write(record.OpCreate, "ghost", "", 3, 4))
	}
	writes = append(writes, stepsOf[number]...)
	writes = append(writes, write(record.OpUpdate, "keep", "", 51, 51.5))
	writes = append(writes, extra...)
	slices.SortStableFunc(writes, func(a, b record.Write) int { return cmp.Compare(a.Start, b.Start) })
	for i := range writes {
		if writes[i].Op != record.OpDelete {
			writes[i].Version, writes[i].Mark = strconv.Itoa(10+i), "w"+strconv.Itoa(i)
		}
	}
	return writes
}

// objectsAt is what etcd holds at time t: the writes that have ended, in the order they ended.
func objectsAt(writes []record.Write, t int64) record.Objects {
	done := slices.DeleteFunc(slices.Clone(writes), func(w record.Write) bool { return w.End > t })
	slices.SortStableFunc(done, func(a, b record.Write) int { return cmp.Compare(a.End, b.End) })
	objects := record.Objects{{Name: rootCA.Name, Version: rootCA.Version, Marks: []string{}}}
	for _, w := range done {
		i := slices.IndexFunc(objects, func(o record.Object) bool { return o.Name == w.Name })
		switch {
		case w.Op == record.OpDelete:
			objects = slices.Delete(objects, i, i+1)
		case i < 0:
			objects = append(objects, record.Object{Name: w.Name, Version: w.Version, Marks: []string{w.Mark}})
		default:
			marks := append(slices.Clone(objects[i].Marks), w.Mark)
			slices.Sort(marks)
			objects[i] = record.Object{Name: w.Name, Version: w.Version, Marks: marks}
		}
	}
	return objects
}

func only(objects record.Objects, name string) record.Objects {
	return slices.DeleteFunc(slices.Clone(objects), func(o record.Object) bool { return o.Name != name })
}

type player struct {
	writes []record.Write
	lines  []record.ObservationLine
	round  int
	oneAt  float64 // when page one is asked, 0 in a row without pages
}

// ask adds a get of this name, or the list for "", that sees what was there when it was asked.
func (p *player) ask(round int, name string, from float64) {
	how, objects := record.HowList, objectsAt(p.writes, at(from))
	if name != "" {
		how, objects = record.HowGet, only(objects, name)
	}
	p.lines = append(p.lines, answer(round, how, name, from, objects))
}

func (p *player) rounds(from, to, step float64, pauses [][2]float64) {
	for t := from; t <= to; t += step {
		if slices.ContainsFunc(pauses, func(pause [2]float64) bool { return t > pause[0]-1 && t < pause[1]+0.5 }) {
			continue
		}
		p.round++
		for i, name := range []string{"keep", "ghost", ""} {
			p.ask(p.round, name, t+0.1*float64(i))
		}
		if p.oneAt != 0 && t > p.oneAt {
			rest := slices.DeleteFunc(objectsAt(p.writes, at(p.oneAt)),
				func(o record.Object) bool { return o.Name == "ghost" })
			p.lines = append(p.lines, page(2, p.round, t+0.35, rest))
		}
	}
}

// watch adds one watch: its OPEN, the changes after it, and its CLOSED.
func (p *player) watch(n int, opened, closed float64) {
	p.lines = append(p.lines, record.Watch{T: at(opened), Watch: n, Type: record.TypeOpen, Version: "1",
		Objects: objectsAt(p.writes, at(opened))})
	ended := slices.Clone(p.writes)
	slices.SortStableFunc(ended, func(a, b record.Write) int { return cmp.Compare(a.End, b.End) })
	for _, w := range ended {
		if w.End > at(opened) && w.End < at(closed) {
			p.lines = append(p.lines, record.Watch{T: w.End, Watch: n, Type: eventType[w.Op], Name: w.Name, Version: w.Version})
		}
	}
	p.lines = append(p.lines, event(n, record.TypeClosed, "", "", closed))
}

// page is one page of a list of version 20.
func page(number, round int, from float64, objects record.Objects) record.Answer {
	a := answer(round, record.HowPage, "", from, objects)
	a.Page, a.Version, a.Expired = number, "20", new(bool)
	return a
}

func play(number int, extra ...record.Write) record.Observation {
	if number == 8 {
		return playPaged(number, 20.5, extra...)
	}
	return playPaged(number, 0, extra...)
}

func playPaged(number int, oneAt float64, extra ...record.Write) record.Observation {
	p := &player{writes: workload(number, extra), oneAt: oneAt}
	for _, w := range p.writes {
		p.lines = append(p.lines, w)
	}
	var pauses [][2]float64
	if number == 7 {
		pauses = [][2]float64{{10, 14}, {45, 50}}
		for i, what := range rows.All()[6].TwinOutages {
			from, ready := pauses[i][0], pauses[i][1]
			p.lines = append(p.lines, record.Outage{What: what, Start: at(from), Ready: at(ready), Failed: 1})
			p.ask(0, "ghost", ready)
			p.ask(0, "", ready+0.1)
		}
	}
	if number == 9 {
		// The get is the next request after the update: no round in between.
		p.ask(0, "ghost", 42.2)
		pauses = [][2]float64{{42.5, 42.5}}
	}
	if oneAt != 0 {
		p.lines = append(p.lines, page(1, 0, oneAt, only(objectsAt(p.writes, at(oneAt)), "ghost")))
	}
	p.ask(0, "keep", 50.2)
	p.ask(0, "ghost", 50.3)
	p.ask(0, "", 50.4)
	p.watch(1, 7, 211)
	p.rounds(8, 102, 1, pauses)
	p.rounds(113, 203, 10, nil)
	p.watch(3, 50.5, 211)
	p.lines = append(p.lines, record.Restart{Start: at(210), Ready: at(220)})
	p.watch(2, 223, 285)
	p.rounds(224, 284, 1, nil)
	return record.Observation{
		Run:   record.Run{ID: "r", Part: record.PartB, Commit: "c", Format: record.Format2},
		Lines: p.lines,
	}
}

// finish adds to a draft what follows from its writes: a mark for each write, the marks each shown
// version has, and a second client that opens at the second opened, after the delete of ghost, and
// closes at the second closed.
func finish(o record.Observation, opened, closed float64) record.Observation {
	marks := map[string][]string{} // name and version
	so := map[string][]string{}    // name, as the writes go
	var writes []record.Write
	lines := slices.Clone(o.Lines)
	for i, line := range lines {
		w, ok := line.(record.Write)
		if !ok {
			continue
		}
		if w.Op == record.OpDelete {
			delete(so, w.Name)
		} else {
			w.Mark = "w" + strconv.Itoa(i)
			so[w.Name] = append(slices.Clone(so[w.Name]), w.Mark)
			slices.Sort(so[w.Name])
			marks[w.Name+" "+w.Version] = so[w.Name]
		}
		lines[i], writes = w, append(writes, w)
	}
	marked := func(objects record.Objects) record.Objects {
		out := record.Objects{}
		for _, object := range objects {
			object.Marks = append([]string{}, marks[object.Name+" "+object.Version]...)
			out = append(out, object)
		}
		return out
	}
	for i, line := range lines {
		switch l := line.(type) {
		case record.Answer:
			l.Objects = marked(l.Objects)
			lines[i] = l
		case record.Watch:
			if l.Type == record.TypeOpen {
				l.Objects = marked(l.Objects)
				lines[i] = l
			}
		}
	}
	held := state{}
	for _, w := range writes {
		switch {
		case w.End > at(opened):
		case w.Name == "keep":
			held.keep = w.Version
		case w.Name == "ghost":
			held.ghost = w.Version // "" for a delete
		}
	}
	lines = append(lines, open(3, "12", opened, held))
	third := lines[len(lines)-1].(record.Watch)
	third.Objects = marked(third.Objects)
	lines[len(lines)-1] = third
	for _, w := range writes {
		if w.Start > at(opened) && w.End < at(closed) {
			lines = append(lines, record.Watch{T: w.End, Watch: 3, Type: eventType[w.Op], Name: w.Name, Version: w.Version})
		}
	}
	lines = append(lines, event(3, record.TypeClosed, "", "", closed))
	o.Run.Format, o.Lines = record.Format2, lines
	return o
}
