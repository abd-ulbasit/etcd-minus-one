// Package fired reads the log of minus and says whether a run may be judged at all: the flag did
// its work, the twin was only late, the clean run was left alone, and nothing else was touched.
//
// It exists because a run in which the flag never fired looks exactly like a cluster that
// survived it. A typo in the key would be enough. If this package were wrong, such a run, or one
// where minus changed more than it said, would be judged and its row would be about nothing.
//
// It trusts what minus logged. A test of minus compares the bytes at both ends for that.
//
// It also says what it wants minus to log. A swap marks every message it moved or rewrote
// "swapped", at least the one that left first. A doubled change marks its message "doubled".
// The change held in rows 2 and 4 may be marked "held", and in row 4 it must be, while each
// message that passed it is marked "overtook". In row 4 no watch is sent the change before the
// delay of the row has gone by since minus first saw it.
//
// Rows 5, 6 and 9 mark at most one message of a call. An altered request is marked "altered":
// in the break of rows 5 and 9. A held message is marked "held": the request in the twin of row
// 5, the answer in the twins of rows 6 and 9. The break of row 6 marks no message of a call: it
// marks watch responses "hid" and makes one delete of its own.
//
// Rows 7 and 8 mark no message. Row 7 has no flag: the log shows etcd stopping as streams that
// end Unavailable. In row 8 the close line says what was done to a refusal: "answered" in the
// break, "held" in the twin, and it says that etcd refused because the history is compacted.
//
// A run in a whole cluster is judged by CheckCluster. There other programs write the same objects.
// In rows 1 and 5 the target is changed many times, so it also asks which change it was: the first
// one after a marker object was created. If that were wrong, a run in which another change was
// hidden or held would be judged as the run of the row. In row 7 the object that the row makes
// between the two stops is a Pod, and one stop of etcd ends many streams.
package fired

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

const (
	methodWatch   = "/etcdserverpb.Watch/Watch"
	methodCompact = "/etcdserverpb.KV/Compact"
)

// blockTimeout is how long the API server lets a list wait for its cache before the list fails
// and etcd is asked instead. A change that is this late no longer tests the watch, so the twin
// must deliver sooner:
// https://github.com/kubernetes/kubernetes/blob/v1.37.0/staging/src/k8s.io/apiserver/pkg/storage/cacher/watch_cache.go#L49
const blockTimeout = 3 * time.Second

// Variant is which of the three kinds of run a log should come from.
type Variant string

const (
	Break Variant = "break"
	Twin  Variant = "twin"
	Clean Variant = "clean"
)

// Want says what a run of row 1 was meant to do. The log of a clean run has no flag and no target,
// so the target must come from here.
type Want struct {
	Variant Variant
	Target  string        // TYPE:KEY, as given to the flag
	Late    time.Duration // the delay of the twin, 0 for the others
	hold    time.Duration // the delay of the row, for a break that holds the change
	after   string        // the key given to -after. Only CheckCluster sets it
	cluster bool          // a run in a whole cluster, which CheckCluster judges
}

// Report is what an accepted log says. Times are those of the log, microseconds since 1970.
// For rows 5 to 9 Got is empty. In rows 5, 6, 7 and 9, Revision and FirstSeen are those of one
// write of the key: in row 5 the update that was confirmed during the hold, or in a clean run the first
// after the create; in rows 6 and 7 the create; in row 9 the update the read was to show. In row 8
// they are the revision the first refused read asked for, and when etcd refused it.
//
// For rows 1 and 5 of CheckCluster they are those of the target. In row 5 the target is a call, and Revision is what
// etcd's answer to it says. That is the revision it wrote, except in the twin: etcd refused it
// there, so it wrote nothing, and this is the revision etcd was at.
type Report struct {
	Revision    int64 // of the target: hidden, held, or in a clean run just seen
	FirstSeen   int64 // when minus first got it
	Got         []Got // each time a watch was sent it, in the order minus got it from etcd
	Compactions []int64
}

// Got is one watch being sent the change.
type Got struct {
	Stream int
	Watch  int64
	T      int64
}

// Check refuses a log of row 1 that does not show what want says. A refused log gives no report.
func Check(log record.Log, want Want) (Report, error) {
	typ, key, err := checkWant(want)
	if err != nil {
		return Report{}, err
	}
	return check(log, record.FlagSkipChange, sightings{typ: typ, key: key}, want)
}

// CheckRow is Check for a row of the table: the row says the flag, the target and the delay.
func CheckRow(log record.Log, row rows.Row, variant Variant) (Report, error) {
	if _, known := rulesOf(row.Flag); !known {
		return Report{}, fmt.Errorf("rule: the flag of row %d is not checked yet: %q", row.Number, row.Flag)
	}
	if !slices.Contains([]Variant{Break, Twin, Clean}, variant) {
		return Report{}, fmt.Errorf("reading what is wanted of row %d, %q: want break, twin or clean",
			row.Number, variant)
	}
	want := Want{Variant: variant, Target: row.Target, hold: row.Late}
	if variant == Twin {
		want.Late = row.Late
	}
	typ, key, typed := strings.Cut(row.Target, ":")
	if !typed {
		typ, key = "", row.Target // row 8 names a prefix, and row 7 nothing
	}
	if row.Flag == "" {
		key = restoredKey
	}
	return check(log, row.Flag, sightings{typ: typ, key: key}, want)
}

func check(log record.Log, flag string, target sightings, want Want) (Report, error) {
	// The reader refuses such a file. A log that was made by hand is refused here: without the format
	// it need not say when a key was created, which tells a create from an update.
	if log.Run.Format != record.Format2 {
		return Report{}, fmt.Errorf("rule: the log is of format %d, not %d", log.Run.Format, record.Format2)
	}
	rules, _ := rulesOf(flag)
	if err := checkSetting(log.Run.Setting, flag, want); err != nil {
		return Report{}, err
	}
	if err := checkNothingOfItsOwn(log, rules.own && want.Variant == Break, rules.ends[want.Variant]); err != nil {
		return Report{}, err
	}
	index, err := indexLog(log)
	if err != nil {
		return Report{}, err
	}
	index.cluster = want.cluster
	if err := index.checkMessages(rules, want.Variant, target); err != nil {
		return Report{}, err
	}
	if want.after != "" {
		return index.checkAfter(rules, want, target)
	}
	if rules.calls != nil {
		return rules.calls(index, want.Variant, target.key, want.hold.Microseconds())
	}
	seen, err := index.find(target)
	if err != nil {
		return Report{}, err
	}
	if err := checkVariant(index, seen, rules, want); err != nil {
		return Report{}, err
	}
	return Report{Revision: seen.revision, FirstSeen: seen.messages[0].TIn,
		Got: seen.got(), Compactions: index.compactions()}, nil
}

// checkWant also splits the target. It does not ask the code that reads the flag in minus:
// a mistake there must not be repeated here.
func checkWant(want Want) (typ, key string, err error) {
	typ, key, _ = strings.Cut(want.Target, ":")
	known := []Variant{Break, Twin, Clean}
	delayFits := want.Late == 0
	if want.Variant == Twin {
		delayFits = want.Late >= time.Microsecond && want.Late < blockTimeout
	}
	if !slices.Contains(known, want.Variant) || (typ != record.EventPut && typ != record.EventDelete) ||
		key == "" || !delayFits {
		return "", "", fmt.Errorf("reading what is wanted, %+v: want break, twin or clean, a target "+
			"PUT:key or DELETE:key, and a delay below %v for the twin only", want, blockTimeout)
	}
	return typ, key, nil
}

func checkSetting(got *record.Setting, flag string, want Want) error {
	expected := record.Setting{Flag: flag, Target: want.Target, LateUS: want.Late.Microseconds(),
		After: want.after}
	if want.Variant == Clean {
		expected = record.Setting{}
	}
	if got == nil || *got != expected {
		return fmt.Errorf("rule: the flag, target and delay belong to the variant: "+
			"a %s run wants %+v, the log has %+v", want.Variant, expected, got)
	}
	return nil
}
