package kinds

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// Written out by hand from docs/milestones/4.md and issue 153, once. The names are typed again here,
// so that a constant with a typo does not agree with itself.
func TestTheWholeTable(t *testing.T) {
	all := []string{"etcd", "kine-sqlite", "kine-postgres"}
	kine := []string{"kine-sqlite", "kine-postgres"}
	postgres := []string{"kine-postgres"}
	verdict := []string{"v0.18.0"}
	want := []Kind{
		{Name: "quiet", Part: "a", Stores: all, Promises: []int{5, 9}, MinWrites: 200, KineVersions: verdict},
		{Name: "clean-up", Part: "a", Stores: all, Promises: []int{8}, MinWrites: 1700, KineVersions: verdict},
		{Name: "busy", Part: "a", Stores: all, Promises: []int{1, 4, 9}, MinWrites: -1, KineVersions: verdict},
		{Name: "streamed", Part: "a", Stores: all, Promises: []int{1, 2, 3, 4, 9}, MinWrites: -1,
			KineVersions: verdict},
		{Name: "killed", Part: "a", Stores: all, Promises: []int{6, 7}, MinWrites: -1, KineVersions: verdict},
		{Name: "killed-db", Part: "a", Stores: postgres, Promises: []int{6, 7}, MinWrites: -1,
			KineVersions: verdict},
		{Name: "lost-create", Part: "a", Stores: postgres, Promises: []int{6}, MinWrites: 3,
			KineVersions: []string{"v0.17.7", "v0.17.8"}},
		{Name: "planted", Part: "a", Stores: kine, MinWrites: 0, KineVersions: verdict},
		{Name: "api", Part: "b", Stores: all, MinWrites: 0, KineVersions: verdict},
	}
	if got := All(); !reflect.DeepEqual(got, want) {
		t.Errorf("the table is\n%+v\nwant\n%+v", got, want)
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

// A kind that is not measured must not read like one that asks for nothing.
func TestNotMeasuredIsNotNone(t *testing.T) {
	if NotMeasured != -1 || None != 0 {
		t.Errorf("NotMeasured is %d and None %d, want -1 and 0", NotMeasured, None)
	}
}

func TestVersions(t *testing.T) {
	for _, kind := range All() {
		for _, store := range kind.Stores {
			want := kind.KineVersions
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
		"EtcdRuns": {EtcdRuns, 20}, "BrokenOnEtcdAtMost": {BrokenOnEtcdAtMost, 0}, "RepeatsB": {RepeatsB, 3},
		"Changes": {Changes, 100}, "Watches": {Watches, 20}, "Messages": {Messages, 20},
		"Refused": {Refused, 100}, "Raced": {Raced, 50}, "WritesBeforeKill": {WritesBeforeKill, 10},
		"Reads": {Reads, 100}, "UnknownOutcomes": {UnknownOutcomes, 20}, "FillerAnswers": {FillerAnswers, 10},
		"LongWatches": {LongWatches, 4},
	} {
		if pair[0] != pair[1] {
			t.Errorf("%s is %d, want %d", name, pair[0], pair[1])
		}
	}
	if KillWindow != time.Second || ReadWindow != 100*time.Millisecond {
		t.Errorf("the windows are %v and %v, want 1s and 100ms", KillWindow, ReadWindow)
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
		kind.KineVersions[0] = "changed"
		if len(kind.Promises) > 0 {
			kind.Promises[0] = 0
		}
	}
	if got := fmt.Sprint(All()); got != want {
		t.Errorf("the table changed to\n%s", got)
	}
}
