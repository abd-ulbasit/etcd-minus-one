package agree

// Good folders of rows 2 to 9, made from small pieces. This file makes what the client of run B saw,
// rowlogs_test.go and rowcalls_test.go what minus wrote. Everything is in format 2. A break looks to the
// client like a clean run here: what a break shows is not a reason to accept or refuse it.

import (
	"cmp"
	"slices"
	"strconv"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// rowRestart leaves 20 minutes after the latest change of any row.
const rowRestart = 1261

// timed is the writes of ghost that are the row's steps, with the second each begins and ends.
func timed(number int, twin bool) []record.Write {
	ghostWrite := func(op string, from, to float64) record.Write { return write(op, "ghost", "", from, to) }
	update := []record.Write{ghostWrite(record.OpUpdate, 39, 40)}
	create := []record.Write{ghostWrite(record.OpCreate, 39, 40)}
	switch {
	case number == 2:
		return append(update, ghostWrite(record.OpDelete, 41, 41.5))
	case number == 5 && twin: // the second update begins and ends inside the late one
		return []record.Write{ghostWrite(record.OpUpdate, 39, 41.5), ghostWrite(record.OpUpdate, 39.5, 40)}
	case number == 5:
		return []record.Write{ghostWrite(record.OpUpdate, 39, 39.4), ghostWrite(record.OpUpdate, 39.5, 40)}
	case number == 6 && twin:
		return []record.Write{ghostWrite(record.OpCreate, 39, 41)}
	case number == 3 || number == 4 || number == 6 || number == 7:
		return create
	}
	return update
}

// rowWrites is all writes of the run, with a version and a mark for each.
func rowWrites(number int, twin bool) []record.Write {
	writes := []record.Write{write(record.OpCreate, "keep", "", 1, 2)}
	if !slices.Contains(rows.All()[number-1].Steps, rows.Create) {
		writes = append(writes, write(record.OpCreate, "ghost", "", 3, 4))
	}
	// Row 7 has updates of keep of its own: 5 right before the create, and 20 as the later ones.
	keepUpdates := func(n int, from, step float64) {
		for i := range n {
			start := from + float64(i)*step
			writes = append(writes, write(record.OpUpdate, "keep", "", start, start+step/2))
		}
	}
	if number == 7 {
		keepUpdates(5, 37, 0.3)
	}
	writes = append(writes, timed(number, twin)...)
	if number == 7 {
		keepUpdates(20, 51, 0.1)
	} else {
		writes = append(writes, write(record.OpUpdate, "keep", "", 51, 51.5))
	}
	for i := range writes {
		if writes[i].Op != record.OpDelete {
			writes[i].Version, writes[i].Mark = strconv.Itoa(10+i), "w"+strconv.Itoa(i)
		}
	}
	return writes
}

// heldAt is what etcd holds at time t.
func heldAt(writes []record.Write, t int64) record.Objects {
	done := slices.DeleteFunc(slices.Clone(writes), func(w record.Write) bool { return w.End > t })
	slices.SortStableFunc(done, func(a, b record.Write) int { return cmp.Compare(a.End, b.End) })
	objects := record.Objects{}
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

func named(objects record.Objects, name string) record.Objects {
	return slices.DeleteFunc(slices.Clone(objects), func(o record.Object) bool { return o.Name != name })
}

type client struct {
	writes []record.Write
	lines  []record.ObservationLine
}

// ask adds a get of this name, or the list for "", that sees what was there when it was asked.
func (c *client) ask(round int, name string, from, to float64) {
	a := record.Answer{Start: at(from), End: at(to), Round: round, How: record.HowList, OK: true,
		Objects: heldAt(c.writes, at(from))}
	if name != "" {
		a.How, a.Name, a.Objects = record.HowGet, name, named(a.Objects, name)
	}
	c.lines = append(c.lines, a)
}

// page adds page one or two of a list of version 20: ghost, and then the rest.
func (c *client) page(number, round int, from, to float64) {
	const oneAt = 20.5
	objects := heldAt(c.writes, at(oneAt))
	objects = slices.DeleteFunc(objects, func(o record.Object) bool { return (o.Name == "ghost") != (number == 1) })
	c.lines = append(c.lines, record.Answer{Start: at(from), End: at(to), Round: round, How: record.HowPage,
		Page: number, OK: true, Version: "20", Expired: new(bool), Objects: objects})
}

// watch adds one watch. The first change of ghost and all behind it arrive no earlier than notBefore.
func (c *client) watch(number int, opened, notBefore int64) {
	c.lines = append(c.lines, record.Watch{T: opened, Watch: number, Type: record.TypeOpen, Version: "1",
		Objects: heldAt(c.writes, opened)})
	ended := slices.Clone(c.writes)
	slices.SortStableFunc(ended, func(a, b record.Write) int { return cmp.Compare(a.End, b.End) })
	last, late := opened, false
	types := map[string]string{record.OpCreate: record.TypeAdded, record.OpUpdate: record.TypeModified,
		record.OpDelete: record.TypeDeleted}
	for i, w := range ended {
		if w.End <= opened || w.End >= at(rowRestart) {
			continue
		}
		late = late || (w.Name == "ghost" && w.Start >= at(39))
		last = max(w.End+100_000, last+1)
		if late {
			last = max(last, notBefore)
		}
		version := w.Version
		if version == "" {
			version = strconv.Itoa(40 + i)
		}
		c.lines = append(c.lines, record.Watch{T: last, Watch: number, Type: types[w.Op], Name: w.Name, Version: version})
	}
}

func (c *client) closed(watch int, t float64) {
	c.lines = append(c.lines, event(watch, record.TypeClosed, "", "", t))
}

// steps adds what a row asks around its change, outside the rounds.
func (c *client) steps(number int, variant fired.Variant) {
	twin := variant == fired.Twin
	outage := func(what string, from, ready float64) {
		c.lines = append(c.lines, record.Outage{What: what, Start: at(from), Ready: at(ready), Failed: 1})
		c.ask(0, "ghost", ready, ready+0.1)
		c.ask(0, "", ready+0.1, ready+0.2)
	}
	switch {
	case number <= 4 && twin, number == 4 && variant == fired.Break:
		c.ask(0, "", 40.01, 40.11)
	case number == 7 && variant != fired.Clean:
		back := record.WhatPutBackOld
		if twin {
			back = record.WhatPutBackNow
		}
		outage(record.WhatCopy, 10, 14)
		outage(back, 45, 47)
	case number == 8:
		c.page(1, 0, 20.5, 20.6)
	case number == 9 && twin:
		c.ask(0, "ghost", 40.2, 42.2)
	case number == 9:
		c.ask(0, "ghost", 40.2, 40.3)
	}
}

// rounds adds the rounds before the change, then up to the restart and after it.
func (c *client) rounds(number int, variant fired.Variant) {
	starts := []float64{8, 30, 36}
	for t := 55.0; t < rowRestart-5; t += 25 {
		starts = append(starts, t)
	}
	starts = append(starts, rowRestart+25, rowRestart+40)
	for i, t := range starts {
		round := i + 1
		c.ask(round, "keep", t, t+0.1)
		c.ask(round, "ghost", t+0.1, t+0.2)
		c.ask(round, "", t+0.2, t+0.3)
		if number != 8 || t < 21 {
			continue
		}
		c.page(2, round, t+0.35, t+0.5)
		// Since page one the history was cleaned up, so from here on page two is refused.
		if variant != fired.Break && t == 55 {
			a := c.lines[len(c.lines)-1].(record.Answer)
			yes := true
			a.OK, a.Version, a.Objects, a.Expired = false, "", record.Objects{}, &yes
			if variant == fired.Twin {
				a.End = at(57.5)
			}
			c.lines[len(c.lines)-1] = a
		}
	}
}

func rowObservation(number int, variant fired.Variant, id string) record.Observation {
	c := &client{writes: rowWrites(number, variant == fired.Twin)}
	for _, w := range c.writes {
		c.lines = append(c.lines, w)
	}
	c.steps(number, variant)
	c.ask(0, "keep", 50.2, 50.25)
	c.ask(0, "ghost", 50.3, 50.35)
	c.ask(0, "", 50.4, 50.45)
	notBefore := int64(0)
	if variant == fired.Twin && number <= 4 {
		notBefore = at(40) + (2200 * time.Millisecond).Microseconds()
	}
	c.watch(1, at(7), notBefore)
	c.closed(1, rowRestart+1)
	c.watch(3, at(50.5), 0)
	c.closed(3, rowRestart+1)
	c.lines = append(c.lines, record.Restart{Start: at(rowRestart), Ready: at(rowRestart + 10)})
	c.watch(2, at(rowRestart+13), 0)
	c.closed(2, rowRestart+60)
	c.rounds(number, variant)
	// Answers stand in the order they were asked.
	slices.SortStableFunc(c.lines, func(a, b record.ObservationLine) int {
		one, ok1 := a.(record.Answer)
		other, ok2 := b.(record.Answer)
		if ok1 && ok2 {
			return cmp.Compare(one.Start, other.Start)
		}
		return 0
	})
	run := record.Run{ID: id, Part: record.PartB, Commit: commit, Format: record.Format2}
	return record.Observation{Run: run, Lines: c.lines}
}
