package rows

import (
	"reflect"
	"testing"
	"time"
)

// Written out by hand from docs/milestones/3.md ("The four rows") and issue 127. Not from cluster.go.
// The Pods of each row are in asked, below.
var wantCluster = []ClusterRow{
	{Number: 1, Flag: "skip-change", Target: "UPDATE:/registry/pods/default/web-0", After: "/registry/configmaps/default/go",
		Late: 2 * time.Second, Name: "Reliable", Steps: []Step{"create", "marker", "update"},
		Object: ClusterObject{Resource: "statefulsets", Name: "web"},
		Pods:   asked[1]},
	{Number: 4, Flag: "early-progress", Target: "CREATE:/registry/configmaps/default/ghost",
		Late: 2 * time.Second, Name: "Bookmarkable", Steps: []Step{"create", "create pod"},
		Object: ClusterObject{Resource: "configmaps", Name: "ghost"},
		Pods:   asked[4]},
	{Number: 5, Flag: "drop-condition", Target: "UPDATE:/registry/deployments/default/web", After: "/registry/configmaps/default/go",
		Late: 2 * time.Second, Name: "linearization", Steps: []Step{"create", "marker", "two updates"},
		Object: ClusterObject{Resource: "deployments", Name: "web"},
		Pods:   asked[5]},
	{Number: 7, Name: "linearization",
		Steps:        []Step{"create", "copy", "update", "update", "update", "update", "update", "create pod", "put back"},
		Object:       ClusterObject{Resource: "configmaps", Name: "count"},
		Pods:         asked[7],
		BreakOutages: []string{"copy", "put-back-old"}, TwinOutages: []string{"copy", "put-back-now"}},
}

// asked is the Pods that the confirmed requests of each row ask for. keep is there before every row,
// is never touched, and shows the mark of its create.
var asked = map[int][]ClusterPod{
	// Row 1: StatefulSet web has one replica. Its template goes from mark 1 to mark 2.
	// So there is one Pod, web-0, with mark 2.
	1: {{Name: "keep", Mark: "w1"}, {Name: "web-0", Mark: "w2"}},
	// Row 4: somebody creates the ConfigMap ghost, which is no Pod, then the Pod reader that mounts it.
	4: {{Name: "keep", Mark: "w1"}, {Name: "reader", Mark: "w1"}},
	// Row 5: Deployment web has one replica. One person sets mark 2 in the template, another sets
	// 2 replicas and leaves the template alone. So there are two Pods with mark 2, and Kubernetes
	// makes up their names.
	5: {{Name: "keep", Mark: "w1"}, {Name: "", Mark: "w2"}, {Name: "", Mark: "w2"}},
	// Row 7: the ConfigMap count is created and updated 5 times, which asks for no Pod. Then the Pod
	// ghost is created. That stays confirmed after the older copy of etcd is put back.
	7: {{Name: "keep", Mark: "w1"}, {Name: "ghost", Mark: "w1"}},
}

func TestEveryClusterRowIsAsTheDesignSays(t *testing.T) {
	got := Cluster()
	if len(got) != len(wantCluster) {
		t.Fatalf("%d rows, want %d", len(got), len(wantCluster))
	}
	for i := range wantCluster {
		if !reflect.DeepEqual(got[i], wantCluster[i]) {
			t.Errorf("row %d:\n got %+v\nwant %+v", wantCluster[i].Number, got[i], wantCluster[i])
		}
		row, err := ClusterByNumber(wantCluster[i].Number)
		if err != nil || !reflect.DeepEqual(row, wantCluster[i]) {
			t.Errorf("ClusterByNumber(%d) = %+v, %v", wantCluster[i].Number, row, err)
		}
	}
}

func TestThereIsNoOtherClusterRow(t *testing.T) {
	for _, number := range []int{-1, 0, 2, 3, 6, 8, 9, 10} {
		if row, err := ClusterByNumber(number); err == nil {
			t.Errorf("ClusterByNumber(%d) = %+v", number, row)
		}
	}
}

func TestACallerCannotChangeTheClusterTable(t *testing.T) {
	Cluster()[0].Steps[0] = "get"
	Cluster()[0].Pods[0].Mark = "w9"
	Cluster()[3].TwinOutages[0] = "put-back-old"
	if got := Cluster(); got[0].Steps[0] != "create" || got[0].Pods[0].Mark != "w1" || got[3].TwinOutages[0] != "copy" {
		t.Errorf("the table was changed: %+v %+v", got[0], got[3])
	}
}

// Row 7 makes one named Pod beside keep. The key is written out by hand.
func TestPodKeyIsThatOfTheOnePodBesideKeep(t *testing.T) {
	row, err := ClusterByNumber(7)
	if err != nil {
		t.Fatal(err)
	}
	if key, err := row.PodKey(); err != nil || key != "/registry/pods/default/ghost" {
		t.Errorf("got %q, %v", key, err)
	}
	for _, pods := range [][]ClusterPod{{{Name: "keep"}}, {{Name: ""}}, {{Name: "a"}, {Name: "b"}}} {
		row.Pods = pods
		if key, err := row.PodKey(); err == nil || key != "" {
			t.Errorf("%v: got %q, %v", pods, key, err)
		}
	}
}
