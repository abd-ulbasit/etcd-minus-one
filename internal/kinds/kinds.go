// Package kinds is the one table of the kinds of run on a store: which there are, on which store each
// exists, which promises it is meant to try, how many runs count and how much must have happened in
// one. Beside it are the readers of three files that are written about a run. It is the judge's
// table, from docs/milestones/4.md and issue 153.
//
// It exists so that the parts of the judge ask one place what a kind of run is and what is enough. If
// it were wrong, a run that did too little could count, a kind could be judged on a store that it was
// not made for, or a kill that never happened could pass for one.
//
// A kind is not a row of package rows: it has no flag, no steps and no variant. The runs of a kind
// are "A" and "B" in the words of package record, which every file of a run carries.
package kinds

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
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

// The two versions of kine of the lost create, from docs/milestones/4.md ("The programs"). They have
// names so that nobody goes by their place in a list.
const (
	LostFails  = "v0.17.7" // must fail: it stores nothing and answers "created"
	LostPasses = "v0.17.8" // must not fail
)

// The other versions, from docs/milestones/4.md ("The programs"). etcd comes with the download of
// the API server, as in milestones 1 to 3.
const (
	verdictVersion = "v0.18.0"
	etcdVersion    = "3.7.0"
)

// The least numbers of confirmed writes that are not a count (issue 153).
const (
	// notMeasured is for a number that is not there yet. EnoughWrites refuses it: every count is
	// above it, so a comparison by hand would let every run pass.
	notMeasured = -1
	// none is for a kind that has no such rule: the traffic of Planted is fixed, and the client of API
	// ends with an error if its neighbours write too little.
	none = 0
)

// How many runs there are and count, from docs/milestones/4.md ("How many runs"). PlantedRuns is
// from issue 153.
const (
	// RepeatsEachWay is for each kind of run A but Planted, on each of its stores: that often through
	// minus, and again without it.
	RepeatsEachWay     = 10
	AcceptedAtLeast    = 8 // of each RepeatsEachWay, also in the control
	BrokenThroughMinus = 2 // runs that show it, for "broken"
	BrokenDirect       = 2 // the same without minus
	// ControlRuns are the runs of the control of a kind, both ways together. "Broken" needs them to
	// have been made, AcceptedAtLeast of each RepeatsEachWay accepted, and not only that none failed.
	ControlRuns           = 20
	BrokenInControlAtMost = 0 // of the ControlRuns
	PlantedRuns           = 1 // for each flag, and one for its twin
	RepeatsB              = 3 // run B: each way on kine, and on etcd through minus alone
)

// The least that must have happened before a promise counts as tried, from docs/milestones/4.md
// ("The log comes from the database", "Which promise?" and "The kinds of run A"). WritesCutOff and
// ReadsEachSide are 1 in issue 153.
//
// A try counts only if it was answered (issue 153). The refusal that a promise asks for is an answer,
// any other error is none, and a watch is a try only if it got a change.
const (
	Changes          = 100 // that one watch got while others wrote
	Watches          = 20  // that got a change: this many from where a list ended, and as many under writes
	Messages         = 20  // "up to date", between two changes and not late
	Refused          = 100 // writes answered with the refusal: the object had changed
	Raced            = 50  // of those, under way while the write that won was
	WritesBeforeKill = 10  // confirmed in the KillWindow before the kill
	WritesAfterKill  = 10  // confirmed after it
	WritesCutOff     = 1   // under way when the store was killed, and so cut off
	ReadsEachSide    = 1   // of the kill
	Reads            = 100 // answered, and begun within ReadWindow after a confirmed write
	UnknownOutcomes  = 20  // writes, in the kind Busy
	GapAnswers       = 5   // answers on etcd that name the number of a gap-N row of the helper
	// LongWatches stay open throughout a run. Around a kill they are closed, and as many new ones are
	// asked.
	LongWatches = 4
)

// The times. The windows in which two of those numbers count are from docs/milestones/4.md ("Which
// promise?"), and BackWithin is from issue 153.
const (
	KillWindow = time.Second            // before the kill, for WritesBeforeKill
	ReadWindow = 100 * time.Millisecond // after a confirmed write, for Reads
	// BackWithin is from our kill until the store answers again. Later counts as "did not come back".
	BackWithin = 60 * time.Second
)

// Kind is one kind of run.
type Kind struct {
	Name string
	Part string // record.PartA or record.PartB
	// Stores are those the kind exists on.
	Stores []string
	// Promises are those the kind is made to try: for "kept" it counts for these alone. What fails in
	// it stands against the promises that the PRD says, named here or not, and only in a verdict about
	// the same version. Planted has none here: it is the one promise of its flag. Run B names none.
	Promises []int
	// Control is where a promise must never have broken before it is called broken: Etcd, or for the
	// lost create the version LostPasses. It is empty for a kind that has none, which therefore
	// cannot make a promise broken.
	Control string
	// Kills is what is killed in a run, as kill.json says it: KilledStore, KilledDatabase or nothing.
	Kills string
	// least is the least number of confirmed writes on each store. EnoughWrites asks it.
	least map[string]int
	// kineVersions are those of kine. Versions gives them, and on etcd gives etcd's instead.
	kineVersions []string
}

// All returns the kinds. Each call gives new values, so no caller can change the table. It is the
// table of issue 153, and of docs/milestones/4.md ("The kinds of run A").
func All() []Kind {
	all := []string{Etcd, KineSQLite, KinePostgres}
	kine := []string{KineSQLite, KinePostgres}
	// SQLite is no program of its own that could be killed, and the lost create needs Postgres.
	postgres := []string{KinePostgres}
	verdict := []string{verdictVersion}
	// The numbers that are not measured are one for each store, to be set before any run that counts.
	return []Kind{
		{Name: Quiet, Part: record.PartA, Stores: all, Promises: []int{5, 9}, Control: Etcd,
			least: each(all, 200), kineVersions: verdict},
		{Name: CleanUp, Part: record.PartA, Stores: all, Promises: []int{8}, Control: Etcd,
			least: each(all, 1700), kineVersions: verdict},
		{Name: Busy, Part: record.PartA, Stores: all, Promises: []int{1, 4, 9}, Control: Etcd,
			least: each(all, notMeasured), kineVersions: verdict},
		{Name: Streamed, Part: record.PartA, Stores: all, Promises: []int{1, 2, 3, 4, 9}, Control: Etcd,
			least: each(all, notMeasured), kineVersions: verdict},
		{Name: Killed, Part: record.PartA, Stores: all, Promises: []int{6, 7}, Control: Etcd,
			Kills: KilledStore, least: each(all, notMeasured), kineVersions: verdict},
		// No control: the runs on etcd restart no Postgres.
		{Name: KilledDB, Part: record.PartA, Stores: postgres, Promises: []int{6, 7},
			Kills: KilledDatabase, least: each(postgres, notMeasured), kineVersions: verdict},
		{Name: LostCreate, Part: record.PartA, Stores: postgres, Promises: []int{6}, Control: LostPasses,
			least: each(postgres, 3), kineVersions: []string{LostFails, LostPasses}},
		// Not on etcd: the published runs of milestone 2 show the same flags there.
		{Name: Planted, Part: record.PartA, Stores: kine, least: each(kine, none), kineVersions: verdict},
		{Name: API, Part: record.PartB, Stores: all, Control: Etcd, least: each(all, none),
			kineVersions: verdict},
	}
}

// each gives every store the same number.
func each(stores []string, least int) map[string]int {
	numbers := map[string]int{}
	for _, store := range stores {
		numbers[store] = least
	}
	return numbers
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

// EnoughWrites says whether confirmed is enough for a run of the kind on the store. It refuses a
// number that is not measured, whatever the count, and then too few.
func (k Kind) EnoughWrites(store string, confirmed int) error {
	least, ok := k.least[store]
	switch {
	case !ok:
		return fmt.Errorf("checking the load: kind %q does not exist on store %q", k.Name, store)
	case least == notMeasured:
		return fmt.Errorf("checking the load: the least number of confirmed writes of kind %q on %q is "+
			"not measured", k.Name, store)
	case confirmed < least:
		return fmt.Errorf("checking the load of kind %q on %q: %d confirmed writes, want at least %d",
			k.Name, store, confirmed, least)
	}
	return nil
}

// NamesVersion says whether line is the line of kine --version or etcd --version that names the
// version. It compares the form of the whole line (issue 153): an error text may hold the version
// too, and for etcd nothing else would notice. etcd prints "etcd Version: 3.7.0", and kine
// "kine version v0.18.0 (" and its commit.
func NamesVersion(line, version string) bool {
	return version != "" &&
		(line == "etcd Version: "+version || strings.HasPrefix(line, "kine version "+version+" ("))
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
	return kind.kineVersions, nil
}

// KineSHA256 returns the sha256 of kine's two programs for Linux of a version, amd64 and then arm64,
// so that the judge can compare what ran. The sums are those of issue 153. etcd has none here:
// lab/fetch.sh checks its archive.
func KineSHA256(version string) ([]string, error) {
	switch version {
	case LostFails:
		return []string{"a2f145169dd7a3ebaab290f508bd134340d979c04572d557ffd8e5c2d4d68ac7",
			"ccef30b1f169422cfb0525abac8f5c66e1efef304e7ff38287e7a9e7cfd9ab7f"}, nil
	case LostPasses:
		return []string{"ee1dfffd970af9089327b0cf884005d226f480f422120bf54706df6a4701534a",
			"a6daabd616b0ec5ed6c867bc3443591a14e9c017361774cafb618008b5c89444"}, nil
	case verdictVersion:
		return []string{"00c837f75f279a60e28a25647977bf507d7210ab14459f3d06517e14b0c2a7a2",
			"1c6f2a8fd03611590a6d27df0b094802ad903a44cd628ff3d9b209800ff8eb3a"}, nil
	}
	return nil, fmt.Errorf("looking up the sha256 of kine %q: there is no sha256 for this version", version)
}
