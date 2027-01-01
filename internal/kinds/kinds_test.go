package kinds

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// Written out by hand from docs/milestones/4.md and issue 153, once. The names are typed again here,
// so that a constant with a typo does not agree with itself.
func TestTheWholeTable(t *testing.T) {
	all := []string{"etcd", "kine-sqlite", "kine-postgres"}
	kine := []string{"kine-sqlite", "kine-postgres"}
	postgres := []string{"kine-postgres"}
	verdict := []string{"v0.18.0"}
	want := []Kind{
		{Name: "quiet", Part: "a", Stores: all, Promises: []int{5, 9}, KineVersions: verdict},
		{Name: "clean-up", Part: "a", Stores: all, Promises: []int{8}, KineVersions: verdict},
		{Name: "busy", Part: "a", Stores: all, Promises: []int{4}, KineVersions: verdict},
		{Name: "streamed", Part: "a", Stores: all, Promises: []int{1, 2, 3, 4}, KineVersions: verdict},
		{Name: "killed", Part: "a", Stores: all, Promises: []int{6, 7}, KineVersions: verdict},
		{Name: "killed-db", Part: "a", Stores: postgres, Promises: []int{6, 7}, KineVersions: verdict},
		{Name: "lost-create", Part: "a", Stores: postgres, Promises: []int{6},
			KineVersions: []string{"v0.17.7", "v0.17.8"}},
		{Name: "planted", Part: "a", Stores: kine, KineVersions: verdict},
		{Name: "api", Part: "b", Stores: all, KineVersions: verdict},
	}
	if got := All(); !reflect.DeepEqual(got, want) {
		t.Errorf("the table is\n%+v\nwant\n%+v", got, want)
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
	} {
		if pair[0] != pair[1] {
			t.Errorf("%s is %d, want %d", name, pair[0], pair[1])
		}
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
