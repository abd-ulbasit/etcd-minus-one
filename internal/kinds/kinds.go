// Package kinds is the one table of the kinds of run on a store: which there are, on which store each
// exists, which promises it is meant to try, how many runs count and how much must have happened in
// one. Beside it are the readers of three files that a lab script writes about a run. It is the
// judge's table, from docs/milestones/4.md and issue 153.
//
// It exists so that the parts of the judge ask one place what a kind of run is and what is enough. If
// it were wrong, a run that did too little could count, a kind could be judged on a store that it was
// not made for, or a kill that never happened could pass for one.
//
// A kind is not a row of package rows: it has no flag, no steps and no variant.
package kinds

import (
	"fmt"
	"slices"
)

// The stores.
const (
	Etcd         = "etcd"
	KineSQLite   = "kine-sqlite"
	KinePostgres = "kine-postgres"
)

// The kinds of run A, and API, which is the one kind of run B. Planted are the runs with a flag.
const (
	Quiet      = "quiet"
	CleanUp    = "clean-up"
	Busy       = "busy"
	Streamed   = "streamed"
	Killed     = "killed"
	KilledDB   = "killed-db"
	LostCreate = "lost-create"
	Planted    = "planted"
	API        = "api"
)

// The two runs, in the words of docs/milestones/4.md.
const (
	RunA = "a"
	RunB = "b"
)

// The versions of kine, from docs/milestones/4.md ("The programs").
const (
	verdictVersion = "v0.18.0"
	lostVersion    = "v0.17.7" // stores nothing and answers "created"
	fixedVersion   = "v0.17.8"
)

// How many runs there are and count, from docs/milestones/4.md ("How many runs").
const (
	RepeatsEachWay     = 10 // of each kind on each store, through minus and again without it
	AcceptedAtLeast    = 8  // of each RepeatsEachWay
	BrokenThroughMinus = 2  // runs that show it, for "broken"
	BrokenDirect       = 2  // the same without minus
	EtcdRuns           = 20 // both ways together
	BrokenOnEtcdAtMost = 0  // of the EtcdRuns
	RepeatsB           = 3  // run B, each way
)

// The least that must have happened before a promise counts as tried, from docs/milestones/4.md
// ("Which promise?" and "The kinds of run A"). FillerAnswers alone is from issue 153, and a trial on
// a real kine may still change it.
const (
	Changes          = 100 // that one watch got while others wrote
	Watches          = 20  // that began where a list ended, and as many that began under writes
	Messages         = 20  // "up to date", between two changes and not late
	Refused          = 100 // writes, because the object had changed
	Raced            = 50  // of those, under way while the write that won was
	WritesBeforeKill = 10  // confirmed in the second before the kill
	Reads            = 100 // begun within 0.1 seconds after a confirmed write
	UnknownOutcomes  = 20  // writes, in the kind Busy
	FillerAnswers    = 10  // answers on etcd that name the number of a filler row
)

// Kind is one kind of run.
type Kind struct {
	Name string
	Part string // RunA or RunB
	// Stores are those the kind exists on.
	Stores []string
	// Promises are those the kind is made to try. Which were in fact tried is counted from the run.
	// Planted has none here: it is the one promise of its flag. Run B never speaks of a promise.
	Promises []int
	// MinWrites is the least number of confirmed writes. docs/milestones/4.md names none: they are to
	// be set from a first run on GitHub, before any evidence run. Until then all are 0.
	MinWrites int
	// KineVersions are the versions of kine that the kind is run with.
	KineVersions []string
}

// All returns the kinds. Each call gives new values, so no caller can change the table.
func All() []Kind {
	all := []string{Etcd, KineSQLite, KinePostgres}
	return []Kind{
		kindA(Quiet, slices.Clone(all), 5, 9),
		kindA(CleanUp, slices.Clone(all), 8),
		kindA(Busy, slices.Clone(all), 4),
		kindA(Streamed, slices.Clone(all), 1, 2, 3, 4),
		kindA(Killed, slices.Clone(all), 6, 7),
		// SQLite is no program of its own that could be killed.
		kindA(KilledDB, []string{KinePostgres}, 6, 7),
		// The one kind with other versions: the mistake and its fix. It needs Postgres.
		{Name: LostCreate, Part: RunA, Stores: []string{KinePostgres}, Promises: []int{6},
			KineVersions: []string{lostVersion, fixedVersion}},
		kindA(Planted, []string{KineSQLite, KinePostgres}),
		{Name: API, Part: RunB, Stores: all, KineVersions: []string{verdictVersion}},
	}
}

// kindA is a kind of run A with the version of the verdict, as most are.
func kindA(name string, stores []string, promises ...int) Kind {
	return Kind{Name: name, Part: RunA, Stores: stores, Promises: promises,
		KineVersions: []string{verdictVersion}}
}

// On returns the kind with this name, and refuses it on a store that it does not exist on.
func On(name, store string) (Kind, error) {
	all := All()
	i := slices.IndexFunc(all, func(k Kind) bool { return k.Name == name })
	if i < 0 {
		return Kind{}, fmt.Errorf("looking up kind %q on store %q: there is no kind %q", name, store, name)
	}
	if !slices.Contains(all[i].Stores, store) {
		return Kind{}, fmt.Errorf("looking up a kind: kind %q does not exist on store %q", name, store)
	}
	return all[i], nil
}
