package fired

import (
	"reflect"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func TestGoodLogsPassAfterTheMarker(t *testing.T) {
	first := []Got{{Stream: 1, T: at(5) + 10}, {Stream: 2, T: at(5) + 10}}
	late := []Got{{Stream: 1, T: at(7.001)}, {Stream: 2, T: at(7.001)}}
	for number, reports := range map[int]map[Variant]Report{
		1: {Break: {Revision: 11, FirstSeen: at(5)}, Twin: {Revision: 11, FirstSeen: at(5), Got: late},
			Clean: {Revision: 11, FirstSeen: at(5), Got: first}},
		// In the twin etcd refused the target, and was at revision 11.
		5: {Break: {Revision: 12, FirstSeen: at(5)}, Twin: {Revision: 11, FirstSeen: at(5)},
			Clean: {Revision: 11, FirstSeen: at(5)}},
	} {
		for variant, want := range reports {
			l := goodAfter[number][variant]()
			mustBeWritable(t, string(variant), l)
			got, err := CheckCluster(l, clusterRow(number), variant)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("row %d, %s: %v\ngot  %+v\nwant %+v", number, variant, err, got, want)
			}
		}
	}
}

// refusesAfter plants each mistake alone into a good log and wants it refused by that rule.
func refusesAfter(t *testing.T, cases []planted) {
	t.Helper()
	for _, c := range cases {
		l := goodAfter[c.row][c.variant]()
		c.edit(&l)
		mustBeWritable(t, c.name, l)
		report, err := CheckCluster(l, clusterRow(c.row), c.variant)
		if err == nil || !strings.Contains(err.Error(), c.rule) {
			t.Errorf("%s (row %d, %s): got %v, want the rule %q", c.name, c.row, c.variant, err, c.rule)
		}
		if !reflect.DeepEqual(report, Report{}) {
			t.Errorf("%s: a refused log must give no report, got %+v", c.name, report)
		}
	}
}

func acceptsAfter(t *testing.T, cases []planted) {
	t.Helper()
	for _, c := range cases {
		l := goodAfter[c.row][c.variant]()
		c.edit(&l)
		mustBeWritable(t, c.name, l)
		if _, err := CheckCluster(l, clusterRow(c.row), c.variant); err != nil {
			t.Errorf("%s (row %d, %s): %v", c.name, c.row, c.variant, err)
		}
	}
}

// both streams of row 1 get the same edit of the message at pos.
func onBoth(pos int, f func(*record.Message)) edit { return both(change(1, pos, f), change(2, pos, f)) }

func hide(m *record.Message) { *m = hidden(*m) }

// holdOld holds a message from before the marker for 2.5 seconds.
func holdOld(m *record.Message) {
	m.Did, m.TOut = record.DidHeld, m.TIn+2_500_000
}

func holdTo7(m *record.Message) { *m = held(*m, 7.001) }

// let undoes what the flag did to a message.
func let(m *record.Message) {
	m.Did, m.EventsOut, m.HashOut, m.TOut = record.DidNothing, m.EventsIn, m.HashIn, m.TIn+10
}

func setting(f func(*record.Setting)) edit { return func(l *record.Log) { f(l.Run.Setting) } }

func TestTheFlagTookTheFirstAfterTheMarker(t *testing.T) {
	later, before := "the first change after the key of -after", "from before the key of -after"
	one := "acts on one change alone"
	first := "the flag takes the first update that began after"
	marksOne := "minus touches one message of one call: 2"
	// The mark of row 5 moves from the target to another update of web.
	takes := func(stream int, variant Variant) edit {
		return both(line(8, record.DirRequest, unmarked), line(stream, record.DirRequest, marks[variant]))
	}
	refusesAfter(t, []planted{
		{"it took the second update", 1, Break, both(onBoth(5, let), onBoth(6, hide)), later},
		{"it held the second update", 1, Twin, both(onBoth(5, func(m *record.Message) { m.Did = "" }),
			onBoth(6, holdTo7)), later},
		{"it took one from before the marker", 1, Break, both(onBoth(5, let), onBoth(4, hide)), before},
		{"it held one from before the marker", 1, Twin, both(onBoth(5, func(m *record.Message) { m.Did = "" }),
			onBoth(4, holdOld)), before},
		{"a later update was hidden too", 1, Break, onBoth(6, hide), one},
		{"one watch lost the target, the other the next", 1, Break,
			both(change(2, 5, let), change(2, 6, hide)), one},
		{"a later update was held too", 1, Twin, onBoth(6, holdTo7), one},
		{"one from before was held too", 1, Twin, onBoth(4, holdOld), before},
		{"it took the second call", 5, Break, takes(9, Break), first},
		{"it held the second call", 5, Twin, takes(9, Twin), first},
		{"it took a call from before the marker", 5, Break, takes(6, Break), first},
		{"it held a call from before the marker", 5, Twin, takes(6, Twin), first},
		{"it acted on two calls", 5, Break, line(10, record.DirRequest, marks[Break]), marksOne},
		{"it held two calls", 5, Twin, mark(10, record.DirRequest, record.DidHeld), marksOne},
		{"it did nothing", 5, Break, line(8, record.DirRequest, unmarked),
			"minus touches one message of one call: 0"},
	})
}

var marks = map[Variant]func(*record.Message){
	Break: func(m *record.Message) { *m = altered(*m, noCondition) },
	Twin:  func(m *record.Message) { m.Did = record.DidHeld },
}

// unmarked is a request that left as it came in.
func unmarked(m *record.Message) {
	out := *m.CallIn.CallRequest
	m.Did, m.HashOut, m.CallOut = record.DidNothing, m.HashIn, &record.Call{CallRequest: &out}
}

// create is a second create of the marker, on a stream of its own.
func create(told record.CallAnswer) edit { return add(rpc(20, txn, 4, put(goKey, 0), told)...) }

func TestTheMarkerWasCreatedOnce(t *testing.T) {
	once := "the key of -after was created exactly once"
	var cases []planted
	for _, number := range []int{1, 5} {
		stream := map[int]int{1: 3, 5: 7}[number]
		for _, v := range []Variant{Break, Twin, Clean} {
			cases = append(cases, []planted{
				{"no marker", number, v, without1(stream), once},
				{"only a refused create", number, v, told(stream, refused(10)), once},
				{"the marker was only updated", number, v,
					asks(stream, func(r *record.CallRequest) { r.Condition.N = 9 }), once},
				{"the marker twice", number, v, create(said(20)), once},
				{"never confirmed", number, v, neverAnswered(stream, 3.7), once},
			}...)
		}
	}
	// A watch shows a second create, whose call is not in the log. The one in the log has revision 10.
	for name, created := range map[string]int64{"created again": 12, "created before": 8} {
		shown := add(open(21, methodWatch), answer(21, 1, 4, 15, change2(record.EventPut, goKey, 12, created)))
		cases = append(cases, planted{name + ", seen on a watch", 1, Break, shown, once})
	}
	refusesAfter(t, cases)
	acceptsAfter(t, []planted{
		{"a refused create too", 1, Break, create(refused(20)), ""},
		{"a watch shows the marker, an update and its delete", 1, Clean, add(open(21, methodWatch),
			answer(21, 1, 4, 15, change2(record.EventPut, goKey, 10, 10),
				change2(record.EventPut, goKey, 14, 10), change2(record.EventDelete, goKey, 15, 0))), ""},
	})
}

// The target is above the revision of the marker, not at it. etcd gives one revision to one write,
// so such a log is wrong in itself. It is what "at or above" would take.
func TestAChangeAtTheRevisionOfTheMarkerIsNotTheTarget(t *testing.T) {
	atMarker := onBoth(4, func(m *record.Message) {
		m.EventsIn = record.Events{updateOfPod(10)}
		m.EventsOut = m.EventsIn
	})
	acceptsAfter(t, []planted{{"it passed, and the next one was hidden", 1, Break, atMarker, ""}})
	refusesAfter(t, []planted{{"it was hidden too", 1, Break, both(atMarker, onBoth(4, hide)),
		"from before the key of -after"}})
}

func TestAWatchFromBeforeTheMarkerWasSentTheTarget(t *testing.T) {
	open := "a watch that was open before the key of -after"
	at := func(revision int64) edit {
		return onBoth(1, func(m *record.Message) { m.Revision = revision })
	}
	var cases []planted
	for _, v := range []Variant{Break, Twin, Clean} {
		cases = append(cases,
			planted{"the watches were opened after the marker", 1, v, at(10), open},
			planted{"the watches say no revision when they begin", 1, v, at(0), open},
			// The watches from before the marker are other ones: they end before the target.
			planted{"they ended before the target", 1, v,
				onBoth(5, func(m *record.Message) { m.Watch = 7 }), open})
	}
	refusesAfter(t, cases)
	acceptsAfter(t, []planted{
		{"opened just before the marker", 1, Break, at(9), ""},
		{"one watch is enough", 1, Clean, change(1, 1, func(m *record.Message) { m.Revision = 12 }), ""},
	})
}

func TestTheSettingNamesTheMarker(t *testing.T) {
	belong := "the flag, target and delay belong to the variant"
	other := setting(func(s *record.Setting) { s.After = "/registry/configmaps/default/other" })
	none := setting(func(s *record.Setting) { s.After = "" })
	var cases []planted
	for _, number := range []int{1, 5} {
		for _, v := range []Variant{Break, Twin} {
			cases = append(cases, planted{"another key", number, v, other, belong},
				planted{"no after", number, v, none, belong})
		}
		cases = append(cases, planted{"a clean run with a flag", number, Clean,
			setting(func(s *record.Setting) { s.Flag = record.FlagSkipChange }), belong})
	}
	refusesAfter(t, cases)
}

// Without -after nothing changed: the target has one revision, and a log with after is refused.
func TestWithoutAfterItIsRefusedAsBefore(t *testing.T) {
	r := clusterRow(1)
	plain := row(1)
	plain.Flag, plain.Target = r.Flag, r.Target
	l := skipClean()
	if _, err := CheckRow(l, plain, Clean); err == nil || !strings.Contains(err.Error(), "the target has one revision") {
		t.Errorf("two revisions: %v", err)
	}
	l = skipBreak()
	if _, err := CheckRow(l, plain, Break); err == nil || !strings.Contains(err.Error(), "belong to the variant") {
		t.Errorf("after in the setting: %v", err)
	}
}

func TestACleanRunHasUpdatesAfterTheMarker(t *testing.T) {
	two := "in a clean run the first update after"
	none := "the target was seen after the key of -after"
	first := "one update of the target is the first"
	dropAfter := func(l *record.Log) {
		without(func(each record.LogLine) bool {
			m, ok := each.(record.Message)
			return ok && m.WatchResponse != nil && m.Pos > 4
		})(l)
	}
	refusesAfter(t, []planted{
		{"no update after the marker", 1, Clean, dropAfter, none},
		{"no call after the marker", 5, Clean, both(both(without1(8), without1(9)),
			both(without1(10), without1(11))), first},
		{"only one call after the marker", 5, Clean, both(without1(9), both(without1(10), without1(11))), two},
		{"the first was refused", 5, Clean, told(8, refused(10)), two},
		{"no other was confirmed", 5, Clean, both(told(9, refused(11)),
			both(told(10, refused(11)), told(11, refused(11)))), two},
		// The rules of row 5 hold as well.
		{"no create of the object", 5, Clean, without1(3), "two updates of the key were accepted after its create"},
	})
}

// The first update is the first that began, not the one on the lowest stream.
func TestTheTargetCallIsTheFirstInTime(t *testing.T) {
	l := dropClean()
	when(9, record.DirRequest, 4.5, 4.501)(&l)
	report, err := CheckCluster(l, clusterRow(5), Clean)
	if err != nil || report.Revision != 12 || report.FirstSeen != at(4.5) {
		t.Errorf("want the update of stream 9: %+v, %v", report, err)
	}
}

func TestTheCallsOfTheTargetHaveAnOrder(t *testing.T) {
	window := "while the create of the key of -after was being answered"
	first := "one update of the target is the first"
	// The marker's answer comes in at 3.6 and leaves 10 us later.
	during := line(6, record.DirRequest, func(m *record.Message) { m.TIn, m.TOut = at(3.6)+5, at(3.6)+15 })
	answeredAt := line(6, record.DirResponse, func(m *record.Message) { m.TIn, m.TOut = at(3.7), at(3.7)+10 })
	refusesAfter(t, []planted{
		{"one began while the marker was being answered", 5, Break, both(during, answeredAt), window},
		{"one began as the marker's answer left", 5, Clean,
			both(line(6, record.DirRequest, func(m *record.Message) { m.TIn, m.TOut = at(3.6)+10, at(3.6)+20 }),
				answeredAt), window},
		{"one began as etcd's answer came in", 5, Clean,
			both(line(6, record.DirRequest, func(m *record.Message) { m.TIn, m.TOut = at(3.6), at(3.6)+10 }),
				answeredAt), window},
		{"two began first, in the same microsecond", 5, Clean, when(9, record.DirRequest, 5, 5.001), first},
	})
	// It began before the marker was answered and ended after it: not the target.
	acceptsAfter(t, []planted{
		{"one that only ended after the marker", 5, Break, both(when(6, record.DirRequest, 3.55, 3.56), answeredAt), ""},
		{"one that began just before etcd's answer came in", 5, Clean,
			both(line(6, record.DirRequest, func(m *record.Message) { m.TIn, m.TOut = at(3.6)-1, at(3.6)+10 }),
				answeredAt), ""},
		{"two later ones began in the same microsecond", 5, Clean, when(11, record.DirRequest, 8, 8.001), ""},
	})
}

// The twin of row 1 passes etcd's checker with any flag that hides nothing, so this rule is all
// that refuses the flag of milestone 2 there.
func TestTheFlagOfMilestone2IsRefusedInTheTwinOfRow1(t *testing.T) {
	old := setting(func(s *record.Setting) {
		s.Target, s.After = "DELETE:/registry/configmaps/default/ghost", ""
	})
	refusesAfter(t, []planted{{"the flag of milestone 2", 1, Twin, old,
		"the flag, target and delay belong to the variant"}})
}
