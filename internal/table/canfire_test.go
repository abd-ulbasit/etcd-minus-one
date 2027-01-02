package table

import (
	"slices"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/clusterverdict"
	"github.com/abd-ulbasit/etcd-minus-one/internal/noticed"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// The numbers of two reviews of the rules of 2027-01-02: at most 20 of the 35 in row 1, 17 in the others.
func TestHowManyAlertsCanFire(t *testing.T) {
	counts, err := countCanFire(loadedRules, []int{1, 4, 5, 7})
	if err != nil {
		t.Fatal(err)
	}
	for row, want := range map[int]int{1: 20, 4: 17, 5: 17, 7: 17} {
		if got := counts[row]; got.loaded != 35 || got.canFire() != want {
			t.Errorf("row %d: got %+v, want %d of 35", row, got, want)
		}
	}
	for name, list := range map[string]string{"not loaded": "Other all no Job", "twice": "A all x\nA 4 x",
		"no reason": "A all"} {
		if err := takeOff(map[int]alertCounts{4: {1, map[string]string{}}}, []string{"A"}, list); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	// The shortest line that says everything: a reason of one word.
	if err := takeOff(map[int]alertCounts{4: {1, map[string]string{}}}, []string{"A"}, "A all x"); err != nil {
		t.Errorf("three fields: %v", err)
	}
	empty := wantFolder(t, "")
	if _, err := countCanFire(empty+"/want.json", []int{1}); err == nil {
		t.Error("a file without a rule: no error")
	}
	if own := strings.Contains(cannotFire, noticed.OwnAlert); own {
		t.Error("our own rule is on the list")
	}
}

// Each reason of the list goes with what the rule reads, and no rule that reads it is left out. So
// another name in the list, another waiting time in the chart or a StatefulSet in another row is found.
func TestTheListOfAlertsThatCannotFire(t *testing.T) {
	counts, err := countCanFire(loadedRules, []int{1, 4, 5, 7})
	if err != nil {
		t.Fatal(err)
	}
	reads := map[string]string{"no Job": "kube_job_", "no HorizontalPodAutoscaler": "kube_horizontalpodautoscaler_",
		"no PodDisruptionBudget": "kube_poddisruptionbudget_", "no PersistentVolume": "kube_persistentvolume_",
		"no ResourceQuota": "kube_resourcequota", "one kube-state-metrics": "kube_state_metrics_total_shards",
		"no StatefulSet": "kube_statefulset_", "it waits 1 hour, longer than a run": "\n    for: 1h\n",
		"a rollout must stand still for 10 minutes, and then it waits 15: 25 minutes are more than the first step takes": `condition="Progressing"`}
	for _, rule := range strings.Split(read(t, loadedRules), "\n  - ")[1:] {
		found := loadedAlert.FindStringSubmatch("- " + rule)
		if found == nil || found[1] == noticed.OwnAlert {
			continue
		}
		_, wait, _ := strings.Cut(rule, "\n    for: ")
		wait, _, _ = strings.Cut(wait, "\n")
		if !slices.Contains([]string{"", "5m", "10m", "15m", "1h"}, wait) {
			t.Errorf("%s waits %s: can it fire in a first step of 22 minutes?", found[1], wait)
		}
		for _, row := range rows.Cluster() {
			want := ""
			for reason, text := range reads {
				if strings.Contains(rule, text) && !(reason == "no StatefulSet" && row.Number == 1) {
					want = reason
				}
			}
			if got := counts[row.Number].never[found[1]]; got != want {
				t.Errorf("row %d, %s: the list says %q, the rule %q", row.Number, found[1], got, want)
			}
		}
	}
}

func TestAnAlertOfTheListThatFires(t *testing.T) {
	for name, fire := range map[string]func(*clusterverdict.Alerts){
		"counted":                 func(a *clusterverdict.Alerts) { a.Fired = []string{"KubeContainerWaiting"} },
		"in a run without answer": func(a *clusterverdict.Alerts) { a.Unanswered = []string{"KubeContainerWaiting"} },
	} {
		made := eventful()
		fire(&made[4].Runs[2].Alerts)
		if text, err := tableOf(t, made); text != "" || err == nil ||
			!strings.Contains(err.Error(), "row 4: an alert fired that cannot-fire.txt says cannot fire there") {
			t.Errorf("%s: got %v and %d bytes", name, err, len(text))
		}
	}
}

// KubeContainerWaiting is about a Pod that waits for a ConfigMap, as in row 4. It can be pending.
func TestAPendingAlertThatCannotFire(t *testing.T) {
	made := eventful()
	seven := made[7]
	seven.Alerts.Pending = []noticed.AlertRow{{Name: "KubeContainerWaiting", Pending: true}, {Name: "KubePodNotReady", Pending: true}}
	made[7] = seven
	text, err := tableOf(t, made)
	if err != nil {
		t.Fatal(err)
	}
	section := sectionOf(t, text, "7")
	if !strings.Contains(section, "\nKubeContainerWaiting cannot fire in this row before that restart, however long "+
		"it is pending: it waits 1 hour, longer than a run.\n") || strings.Contains(section, "KubePodNotReady cannot fire") ||
		!strings.Contains(section, "\nWho noticed: ") {
		t.Errorf("got\n%s", section)
	}
}

// KubeDeploymentRolloutStuck takes 25 minutes. So it can fire after the restart, and that is a result
// and no mistake of the list.
func TestAnAlertOfTheListThatFiresAfterTheRestart(t *testing.T) {
	made := eventful()
	made[5].Runs[0].Alerts.Later = []string{"KubeDeploymentRolloutStuck"}
	if text, err := tableOf(t, made); text == "" || err != nil {
		t.Errorf("got %v and %d bytes", err, len(text))
	}
}

// A first step so long that an alert of the list had the time to fire gives no table. One run is enough.
func TestAFirstStepThatIsTooLongForTheList(t *testing.T) {
	for length, want := range map[int64]string{24*60*second - 1: "", 24 * 60 * second: "row 5: the first step of a run took " +
		"24m0s, and cannot-fire.txt is counted for less than 24m0s"} {
		made := eventful()
		run := &made[5].Runs[7]
		run.Restarts = slices.Clone(run.Restarts)
		run.Restarts[0].Start = run.LastStart + length
		text, err := tableOf(t, made)
		if want == "" && (err != nil || text == "") {
			t.Errorf("%d: %v", length, err)
		}
		if want != "" && (err == nil || text != "" || err.Error() != want) {
			t.Errorf("%d: got %v and %d bytes", length, err, len(text))
		}
	}
}
