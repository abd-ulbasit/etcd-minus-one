// Package fired reads the log of minus and says whether a run may be judged at all: the flag did
// its work, the twin was only late, the clean run was left alone, and nothing else was touched.
//
// It exists because a run in which the flag never fired looks exactly like a cluster that
// survived it. A typo in the key would be enough. If this package were wrong, such a run, or one
// where minus changed more than it said, would be judged and its row would be about nothing.
//
// It trusts what minus logged. A test of minus compares the bytes at both ends for that.
package fired

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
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

// Want says what the run was meant to do. The log of a clean run has no flag and no target,
// so the target must come from here.
type Want struct {
	Variant Variant
	Target  string        // TYPE:KEY, as given to the flag
	Late    time.Duration // the delay of the twin, 0 for the others
}

// Report is what an accepted log says. Times are those of the log, microseconds since 1970.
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

// Check refuses a log that does not show what want says. A refused log gives no report.
func Check(log record.Log, want Want) (Report, error) {
	typ, key, err := checkWant(want)
	if err != nil {
		return Report{}, err
	}
	if err := checkSetting(log.Run.Setting, want); err != nil {
		return Report{}, err
	}
	index, err := indexLog(log)
	if err != nil {
		return Report{}, err
	}
	if err := index.checkMessages(); err != nil {
		return Report{}, err
	}
	seen, err := index.find(typ, key)
	if err != nil {
		return Report{}, err
	}
	if err := checkVariant(index, seen, want); err != nil {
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

func checkSetting(got *record.Setting, want Want) error {
	expected := record.Setting{Flag: record.FlagSkipChange, Target: want.Target, LateUS: want.Late.Microseconds()}
	if want.Variant == Clean {
		expected = record.Setting{}
	}
	if got == nil || *got != expected {
		return fmt.Errorf("rule: the flag, target and delay belong to the variant: "+
			"a %s run wants %+v, the log has %+v", want.Variant, expected, got)
	}
	return nil
}
