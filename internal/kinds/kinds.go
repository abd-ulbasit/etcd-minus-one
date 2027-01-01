// Package kinds is the one table of the kinds of run on a store: which there are, on which store each
// exists, which promises it is meant to try, how many runs count and how much must have happened in
// one. Beside it are the readers of three files that are written about a run. It is the judge's
// table, from docs/milestones/4.md and issue 153.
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
	"time"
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

// The versions of kine, from docs/milestones/4.md ("The programs"), and the one of etcd, from
// issue 153: it comes with the download of the API server, as in milestones 1 to 3.
const (
	verdictVersion = "v0.18.0"
	lostVersion    = "v0.17.7" // stores nothing and answers "created"
	fixedVersion   = "v0.17.8"
	etcdVersion    = "3.7.0"
)

// The least numbers of confirmed writes that are not a count.
const (
	// NotMeasured is for a kind whose number is not there yet: whoever reads it refuses the run. It
	// is not 0, which would let every run pass.
	NotMeasured = -1
	// None is for a kind that has no such rule: the traffic of Planted is fixed, and the client of API
	// ends with an error if its neighbours write too little (issue 153).
	None = 0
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
// ("The log comes from the database", "Which promise?" and "The kinds of run A").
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
	LongWatches      = 4   // that stay open throughout a run
)

// The windows of time in which two of those numbers count, from docs/milestones/4.md ("Which
// promise?").
const (
	KillWindow = time.Second            // before the kill, for WritesBeforeKill
	ReadWindow = 100 * time.Millisecond // after a confirmed write, for Reads
)

// Kind is one kind of run.
type Kind struct {
	Name string
	Part string // RunA or RunB
	// Stores are those the kind exists on.
	Stores []string
	// Promises are those the kind is made to try: for "kept" it counts for these alone, while what is
	// seen in it counts against every promise. Planted has none here: it is the one promise of its
	// flag. Run B never speaks of a promise.
	Promises []int
	// MinWrites is the least number of confirmed writes, or NotMeasured, or None. The numbers follow
	// from the kinds. The others are to be measured on GitHub before any run that counts.
	MinWrites int
	// KineVersions are the versions of kine that the kind is run with. Versions also knows etcd's.
	KineVersions []string
}

// All returns the kinds. Each call gives new values, so no caller can change the table. The promises
// and the least writes are those of docs/milestones/4.md ("The kinds of run A").
func All() []Kind {
	all := []string{Etcd, KineSQLite, KinePostgres}
	return []Kind{
		kindA(Quiet, slices.Clone(all), 200, 5, 9),
		kindA(CleanUp, slices.Clone(all), 1700, 8),
		kindA(Busy, slices.Clone(all), NotMeasured, 1, 4, 9),
		kindA(Streamed, slices.Clone(all), NotMeasured, 1, 2, 3, 4, 9),
		kindA(Killed, slices.Clone(all), NotMeasured, 6, 7),
		// SQLite is no program of its own that could be killed.
		kindA(KilledDB, []string{KinePostgres}, NotMeasured, 6, 7),
		// The one kind with other versions: the mistake and its fix. It needs Postgres.
		{Name: LostCreate, Part: RunA, Stores: []string{KinePostgres}, Promises: []int{6}, MinWrites: 3,
			KineVersions: []string{lostVersion, fixedVersion}},
		// Not on etcd: the published runs of milestone 2 show the same flags there.
		kindA(Planted, []string{KineSQLite, KinePostgres}, None),
		{Name: API, Part: RunB, Stores: all, MinWrites: None, KineVersions: []string{verdictVersion}},
	}
}

// kindA is a kind of run A with the version of the verdict, as most are.
func kindA(name string, stores []string, minWrites int, promises ...int) Kind {
	return Kind{Name: name, Part: RunA, Stores: stores, Promises: promises, MinWrites: minWrites,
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

// Versions returns the versions of the store that a kind is run with on it: those of kine, or on etcd
// the one of etcd. It refuses what On refuses.
func Versions(name, store string) ([]string, error) {
	kind, err := On(name, store)
	switch {
	case err != nil:
		return nil, err
	case store == Etcd:
		return []string{etcdVersion}, nil
	}
	return kind.KineVersions, nil
}

// KineSHA256 returns the sha256 of kine's two programs for Linux of a version, amd64 and then arm64,
// so that the judge can compare what ran. The sums are those of issue 153. etcd has none here:
// lab/fetch.sh checks its archive.
func KineSHA256(version string) ([]string, error) {
	switch version {
	case lostVersion:
		return []string{"a2f145169dd7a3ebaab290f508bd134340d979c04572d557ffd8e5c2d4d68ac7",
			"ccef30b1f169422cfb0525abac8f5c66e1efef304e7ff38287e7a9e7cfd9ab7f"}, nil
	case fixedVersion:
		return []string{"ee1dfffd970af9089327b0cf884005d226f480f422120bf54706df6a4701534a",
			"a6daabd616b0ec5ed6c867bc3443591a14e9c017361774cafb618008b5c89444"}, nil
	case verdictVersion:
		return []string{"00c837f75f279a60e28a25647977bf507d7210ab14459f3d06517e14b0c2a7a2",
			"1c6f2a8fd03611590a6d27df0b094802ad903a44cd628ff3d9b209800ff8eb3a"}, nil
	}
	return nil, fmt.Errorf("looking up the sha256 of kine %q: there is no sha256 for this version", version)
}
