package kinds

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// Written out by hand from issue 153 and docs/milestones/4.md, once. The names are typed again here,
// so that a constant with a typo does not agree with itself.
func TestTheWholeTable(t *testing.T) {
	all := []string{"etcd", "kine-sqlite", "kine-postgres"}
	kine := []string{"kine-sqlite", "kine-postgres"}
	postgres := []string{"kine-postgres"}
	verdict := []string{"v0.18.0"}
	// The least writes, on etcd, kine-sqlite and kine-postgres.
	three := func(a, b, c int) map[string]int {
		return map[string]int{"etcd": a, "kine-sqlite": b, "kine-postgres": c}
	}
	want := []Kind{
		{Name: "quiet", Part: "A", Stores: all, Promises: []int{5, 9}, Control: "etcd",
			least: three(200, 200, 200), kineVersions: verdict},
		{Name: "clean-up", Part: "A", Stores: all, Promises: []int{8}, Control: "etcd",
			least: three(1700, 1700, 1700), kineVersions: verdict},
		{Name: "busy", Part: "A", Stores: all, Promises: []int{1, 4, 9}, Control: "etcd",
			least: three(-1, -1, -1), kineVersions: verdict},
		{Name: "streamed", Part: "A", Stores: all, Promises: []int{1, 2, 3, 4, 9}, Control: "etcd",
			least: three(-1, -1, -1), kineVersions: verdict},
		{Name: "killed", Part: "A", Stores: all, Promises: []int{6, 7}, Control: "etcd", Kills: "store",
			least: three(-1, -1, -1), kineVersions: verdict},
		{Name: "killed-db", Part: "A", Stores: postgres, Promises: []int{6, 7}, Kills: "database",
			least: map[string]int{"kine-postgres": -1}, kineVersions: verdict},
		{Name: "lost-create", Part: "A", Stores: postgres, Promises: []int{6}, Control: "v0.17.8",
			least: map[string]int{"kine-postgres": 3}, kineVersions: []string{"v0.17.7", "v0.17.8"}},
		{Name: "planted", Part: "A", Stores: kine,
			least: map[string]int{"kine-sqlite": 0, "kine-postgres": 0}, kineVersions: verdict},
		{Name: "api", Part: "B", Stores: all, Control: "etcd", least: three(0, 0, 0), kineVersions: verdict},
	}
	got := All()
	if len(got) != len(want) {
		t.Fatalf("the table has %d kinds, want %d", len(got), len(want))
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("the table has\n%+v\nwant\n%+v", got[i], want[i])
		}
	}
}

func TestEnoughWrites(t *testing.T) {
	for _, c := range []struct {
		kind, store string
		confirmed   int
		words       string // empty when it is enough
	}{
		{"quiet", "etcd", 200, ""},
		{"quiet", "etcd", 199, "199 confirmed writes, want at least 200"},
		{"lost-create", "kine-postgres", 3, ""},
		{"lost-create", "kine-postgres", 2, "want at least 3"},
		{"planted", "kine-sqlite", 0, ""},
		{"api", "etcd", 0, ""},
		// Every count is above -1, so a comparison by hand would let all of these pass.
		{"busy", "etcd", 0, "not measured"},
		{"streamed", "kine-sqlite", 1 << 40, "not measured"},
		{"killed", "kine-postgres", 1 << 40, "not measured"},
		{"killed-db", "kine-postgres", 1 << 40, "not measured"},
	} {
		kind, err := On(c.kind, c.store)
		if err != nil {
			t.Errorf("%s on %s: %v", c.kind, c.store, err)
			continue
		}
		err = kind.EnoughWrites(c.store, c.confirmed)
		if (c.words == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), c.words)) {
			t.Errorf("%s on %s with %d: got %v, want %q", c.kind, c.store, c.confirmed, err, c.words)
		}
	}
}

// A store without a number must not read like one that asks for nothing.
func TestEnoughWritesRefusesAnotherStore(t *testing.T) {
	kind, err := On("killed-db", "kine-postgres")
	if err != nil {
		t.Fatal(err)
	}
	for _, store := range []string{"etcd", "kine-sqlite", ""} {
		err := kind.EnoughWrites(store, 1<<40)
		if err == nil || !strings.Contains(err.Error(), `kind "killed-db" does not exist on store`) {
			t.Errorf("killed-db on %q: got %v", store, err)
		}
	}
}

// Each store gets its own number: one that is measured says nothing about another.
func TestEnoughWritesTakesTheNumberOfTheStore(t *testing.T) {
	kind := Kind{Name: "busy", least: map[string]int{"etcd": 1000, "kine-sqlite": -1}}
	if err := kind.EnoughWrites("etcd", 1000); err != nil {
		t.Errorf("etcd: %v", err)
	}
	if err := kind.EnoughWrites("kine-sqlite", 1000); err == nil || !strings.Contains(err.Error(), "not measured") {
		t.Errorf("kine-sqlite: got %v", err)
	}
}

func TestTheLostCreate(t *testing.T) {
	if LostFails != "v0.17.7" || LostPasses != "v0.17.8" {
		t.Errorf("fails %s and passes %s, want v0.17.7 and v0.17.8", LostFails, LostPasses)
	}
}

func TestNamesVersion(t *testing.T) {
	for _, c := range []struct {
		line, version string
		want          bool
	}{
		{"kine version v0.18.0 (6083c49)", "v0.18.0", true},
		{"kine version v0.17.7 (abc)", "v0.17.7", true},
		{"etcd Version: 3.7.0", "3.7.0", true},
		{"kine version v0.17.70 (abc)", "v0.17.7", false},
		{"kine version v0.17.7-rc1", "v0.17.7", false},
		{"etcd Version: 13.7.0", "3.7.0", false},
		{"etcd Version: v3.7.0", "3.7.0", false},
		{"etcd: not found", "3.7.0", false},
		{"", "3.7.0", false},
		{"kine version v0.18.0", "", false},
		{"etcd Version: ", "", false},
		{"kine version  (6083c49)", "", false},
		// Lines that hold the version and are not the line that names it.
		{"etcd 3.7.0 not found", "3.7.0", false},
		{"error: want 3.7.0 got 3.6.11", "3.7.0", false},
		{"etcdctl version: 3.7.0", "3.7.0", false},
		{"docker: cannot start kine v0.18.0 : no such image", "v0.18.0", false},
		{"kine version v0.17.7 (91acbf2) wanted v0.18.0", "v0.18.0", false},
		{"sh: kine:v0.18.0: not found", "v0.18.0", false},
		{"sh: kine version v0.18.0 (6083c49)", "v0.18.0", false},
		// The whole of what etcd --version prints is not one line of it.
		{"etcd Version: 3.7.0\nGit SHA: 4d71f7c\nGo Version: go1.26.5\nGo OS/Arch: darwin/arm64", "3.7.0", false},
	} {
		if got := NamesVersion(c.line, c.version); got != c.want {
			t.Errorf("%q names %q: got %v", c.line, c.version, got)
		}
	}
}

// No field that a caller can read offers a version of kine for a run on etcd.
func TestAKindOnEtcdOffersNoVersionOfKine(t *testing.T) {
	for _, kind := range All() {
		if !slices.Contains(kind.Stores, "etcd") {
			continue
		}
		value := reflect.ValueOf(kind)
		for i := range value.NumField() {
			field := value.Type().Field(i)
			if !field.IsExported() {
				continue
			}
			if text := fmt.Sprint(value.Field(i)); strings.Contains(text, "v0.1") {
				t.Errorf("%s: %s is %s", kind.Name, field.Name, text)
			}
		}
	}
}

// A promise without a kind on some store could never be "kept" there.
func TestEveryPromiseHasAKindOnEveryStore(t *testing.T) {
	for _, store := range []string{"etcd", "kine-sqlite", "kine-postgres"} {
		for promise := 1; promise <= 9; promise++ {
			tries := func(k Kind) bool {
				return slices.Contains(k.Stores, store) && slices.Contains(k.Promises, promise)
			}
			if !slices.ContainsFunc(All(), tries) {
				t.Errorf("no kind tries promise %d on %s", promise, store)
			}
		}
	}
}

func TestVersions(t *testing.T) {
	for _, kind := range All() {
		for _, store := range kind.Stores {
			want := kind.kineVersions
			if store == "etcd" {
				want = []string{"3.7.0"}
			}
			if got, err := Versions(kind.Name, store); err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("%s on %s: got %v, %v, want %v", kind.Name, store, got, err, want)
			}
		}
	}
	got, err := Versions("lost-create", "etcd")
	if err == nil || got != nil || !strings.Contains(err.Error(), `does not exist on store "etcd"`) {
		t.Errorf("lost-create on etcd: got %v, %v", got, err)
	}
}

// The six sums of issue 153, amd64 and then arm64.
func TestKineSHA256(t *testing.T) {
	for version, want := range map[string][]string{
		"v0.17.7": {"a2f145169dd7a3ebaab290f508bd134340d979c04572d557ffd8e5c2d4d68ac7",
			"ccef30b1f169422cfb0525abac8f5c66e1efef304e7ff38287e7a9e7cfd9ab7f"},
		"v0.17.8": {"ee1dfffd970af9089327b0cf884005d226f480f422120bf54706df6a4701534a",
			"a6daabd616b0ec5ed6c867bc3443591a14e9c017361774cafb618008b5c89444"},
		"v0.18.0": {"00c837f75f279a60e28a25647977bf507d7210ab14459f3d06517e14b0c2a7a2",
			"1c6f2a8fd03611590a6d27df0b094802ad903a44cd628ff3d9b209800ff8eb3a"},
	} {
		if got, err := KineSHA256(version); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, %v", version, got, err)
		}
	}
	for _, version := range []string{"3.7.0", "v0.19.0", ""} {
		if got, err := KineSHA256(version); err == nil || got != nil || !strings.Contains(err.Error(), "no sha256") {
			t.Errorf("%q: got %v, %v", version, got, err)
		}
	}
}

func TestTheNumbers(t *testing.T) {
	for name, pair := range map[string][2]int{
		"RepeatsEachWay": {RepeatsEachWay, 10}, "AcceptedAtLeast": {AcceptedAtLeast, 8},
		"BrokenThroughMinus": {BrokenThroughMinus, 2}, "BrokenDirect": {BrokenDirect, 2},
		"ControlRuns": {ControlRuns, 20}, "BrokenInControlAtMost": {BrokenInControlAtMost, 0},
		"PlantedRuns": {PlantedRuns, 1}, "RepeatsB": {RepeatsB, 3},
		"WritesAfterKill": {WritesAfterKill, 10}, "WritesCutOff": {WritesCutOff, 1}, "ReadsEachSide": {ReadsEachSide, 1},
		"Changes": {Changes, 100}, "Watches": {Watches, 20}, "Messages": {Messages, 20},
		"Refused": {Refused, 100}, "Raced": {Raced, 50}, "WritesBeforeKill": {WritesBeforeKill, 10},
		"Reads": {Reads, 100}, "UnknownOutcomes": {UnknownOutcomes, 20}, "GapAnswers": {GapAnswers, 10},
		"LongWatches": {LongWatches, 4},
	} {
		if pair[0] != pair[1] {
			t.Errorf("%s is %d, want %d", name, pair[0], pair[1])
		}
	}
	if KillWindow != time.Second || ReadWindow != 100*time.Millisecond {
		t.Errorf("the windows are %v and %v, want 1s and 100ms", KillWindow, ReadWindow)
	}
	if BackWithin != time.Minute {
		t.Errorf("BackWithin is %v, want 60s", BackWithin)
	}
}

func TestOnGivesEveryRowOnItsStoresOnly(t *testing.T) {
	for _, kind := range All() {
		for _, store := range []string{"etcd", "kine-sqlite", "kine-postgres", "kine", ""} {
			has := strings.Contains(" "+strings.Join(kind.Stores, " ")+" ", " "+store+" ")
			got, err := On(kind.Name, store)
			switch {
			case has && (err != nil || !reflect.DeepEqual(got, kind)):
				t.Errorf("%s on %s: got %+v, %v", kind.Name, store, got, err)
			case !has && (err == nil || !reflect.DeepEqual(got, Kind{})):
				t.Errorf("%s on %q: accepted", kind.Name, store)
			}
		}
	}
}

func TestOnRefuses(t *testing.T) {
	for _, c := range []struct{ kind, store, words string }{
		{"killed-db", "kine-sqlite", `kind "killed-db" does not exist on store "kine-sqlite"`},
		{"planted", "etcd", `kind "planted" does not exist on store "etcd"`},
		{"quiett", "etcd", `there is no kind "quiett"`},
		{"", "etcd", `there is no kind ""`},
	} {
		if _, err := On(c.kind, c.store); err == nil || !strings.Contains(err.Error(), c.words) {
			t.Errorf("%s on %s: got %v, want %q", c.kind, c.store, err, c.words)
		}
	}
}

// A caller that changes what it got must not change the table. The table is kept as text: two calls
// that shared a list would change the expected value along with the table.
func TestAllGivesNewValues(t *testing.T) {
	want := fmt.Sprint(All())
	for _, kind := range All() {
		kind.Stores[0] = "changed"
		kind.kineVersions[0] = "changed"
		for store := range kind.least {
			kind.least[store] = 7
		}
		if len(kind.Promises) > 0 {
			kind.Promises[0] = 0
		}
	}
	if got := fmt.Sprint(All()); got != want {
		t.Errorf("the table changed to\n%s", got)
	}
}
