package record

import (
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func answered(start, end int64) Asked { return Asked{Start: start, End: end, OK: true} }

// The good round of the samples, written out again as values: this pins which field on disk fills
// which Go field, and that the lists before and after are not exchanged.
func wantRound() Round {
	yes, no := true, false
	pod := Pod{Name: "keep", UID: "u1", Version: "11", Marks: []string{"w1"}, Phase: PhaseRunning, Ready: true}
	old := Pod{Name: "web-0", UID: "u4", Version: "14", Marks: []string{}, TemplateMark: "w1", Phase: PhaseRunning,
		Ready: true, Deleting: true}
	coming := Pod{Name: "web-1", UID: "u5", Version: "19", Marks: []string{}, TemplateMark: "w2", Phase: PhasePending}
	marks := []string{"w1", "w2", "w3"}
	set := ClusterObject{Name: "web", UID: "u2", Version: "12", Marks: marks, Rollout: &Rollout{
		Wanted: 1, TemplateMark: "w2", Generation: 2, ObservedGeneration: 1, Replicas: 1}}
	later := ClusterObject{Name: "web", UID: "u2", Version: "18", Marks: marks, Rollout: &Rollout{
		Wanted: 1, TemplateMark: "w2", Generation: 2, ObservedGeneration: 2, Replicas: 1, ReadyReplicas: 1, UpdatedReplicas: 1}}
	lists := func(pods PodList, objects Asked, object ClusterObject) Lists {
		return Lists{Pods: pods, Objects: ObjectList{Resource: ResourceStatefulSets, Asked: objects, Items: ClusterObjects{object}}}
	}
	pause := Container{Name: "pause", State: StateRunning}
	return Round{Start: 19, End: 50,
		Before: lists(PodList{Asked: answered(20, 21), Items: Pods{pod, old}}, answered(22, 23), set),
		After:  lists(PodList{Asked: answered(36, 37), Items: Pods{pod, coming}}, answered(38, 39), later),
		Gets: Gets{
			{Resource: ResourceStatefulSets, Name: "web", Asked: answered(24, 25), Found: &yes, Object: &set},
			{Resource: ResourcePods, Name: "keep", Asked: answered(26, 27), Found: &yes, Pod: &pod},
			{Resource: ResourcePods, Name: "web-0", Asked: answered(28, 29), Found: &no},
			{Resource: ResourcePods, Name: "web-2", Asked: Asked{Start: 30, End: 31, Error: "refused"}},
		},
		Node: NodeReading{Asked: answered(32, 33), Items: NodePods{
			{Sandbox: "s1", Name: "keep", UID: "u1", Mark: "w1", Containers: Containers{pause}},
			{Sandbox: "s2", Name: "web-1", UID: "u5", Mark: "w2",
				Containers: Containers{pause, {Name: "web", Attempt: 1, State: StateRunning}}},
			{Sandbox: "s3", Name: "web-1", UID: "u5", Mark: "w2", Containers: Containers{}},
		}},
		Programs: ProgramReading{Asked: answered(34, 35), Programs: &Programs{
			APIServer:         StaticPod{Attempt: 1, State: StateRunning, Start: 11},
			Etcd:              StaticPod{State: StateRunning, Start: 12},
			ControllerManager: StaticPod{State: StateRunning, Start: 13},
			Scheduler:         StaticPod{State: StateRunning, Start: 14},
			Kubelet:           Service{State: ServiceActive, Start: 15}, Minus: Service{State: "failed", Start: 16}}},
	}
}

func TestClusterLinesAreReadAsTheseValues(t *testing.T) {
	run, lines, err := read(strings.NewReader(join(clusterLines())), "good", ClusterFile)
	if err != nil {
		t.Fatal(err)
	}
	no := false
	want := []Line{
		Request{Start: 1, End: 2, Who: "one", Op: OpCreate, Resource: ResourceStatefulSets, Name: "web", Mark: "w1", OK: true, Version: "10"},
		Request{Start: 3, End: 4, Who: "two", Op: OpUpdate, Resource: ResourceDeployments, Name: "web", Mark: "w2", Error: "refused"},
		Request{Start: 5, End: 6, Who: "one", Op: OpDelete, Resource: ResourceConfigMaps, Name: "ghost", OK: true},
		wantRound(),
	}
	if got := lines[:4]; run.Part != PartB || !reflect.DeepEqual(got, want) {
		t.Errorf("read %+v\nwant %+v", got, want)
	}
	blind := lines[4].(Round)
	node := NodeReading{Asked: Asked{Start: 53, End: 53, Error: "crictl: no answer"}, Items: NodePods{}}
	programs := ProgramReading{Asked: Asked{Start: 54, End: 54, Error: "systemctl: no answer"}}
	if !reflect.DeepEqual(blind.Node, node) || !reflect.DeepEqual(blind.Programs, programs) {
		t.Errorf("read %+v", blind)
	}
	want = []Line{
		Pair{Outage: WhatPutBackOld,
			List: PodList{Asked: answered(72, 73), Items: Pods{wantRound().Before.Pods.Items[0]}},
			Get:  Get{Resource: ResourcePods, Name: "ghost", Asked: answered(70, 71), Found: &no}},
		Step{What: StepAPIServer, Start: 74, Ready: 75},
		Outage{What: WhatCopy, Start: 76, Ready: 77},
	}
	if got := lines[6:]; !reflect.DeepEqual(got, want) {
		t.Errorf("read %+v\nwant %+v", got, want)
	}
}

func TestAlertLinesAreReadAsTheseValues(t *testing.T) {
	_, lines, err := read(strings.NewReader(join(alertLines())), "good", AlertsFile)
	want := []Line{
		Reading{T: 80, Data: true, Alerts: AlertList{
			{Name: "KubePodNotReady", State: AlertFiring, Object: "default/web-0"},
			{Name: "KubePodCrashLooping", State: AlertPending, Object: "default/web-1"}}},
		Reading{T: 81, Alerts: AlertList{}},
	}
	if err != nil || !reflect.DeepEqual(lines, want) {
		t.Errorf("read %+v, %v\nwant %+v", lines, err, want)
	}
}

// A gzipped file has two readers, and it is the file below that has to be closed.
func TestClosingClosesTheFile(t *testing.T) {
	// Enough bytes that do not pack, so that a reader cannot have them all buffered already.
	var zipped strings.Builder
	z := gzip.NewWriter(&zipped)
	seed := uint32(1)
	for range 1 << 18 {
		seed = seed*1664525 + 1013904223
		z.Write([]byte{byte(seed >> 24)})
	}
	z.Close()
	for _, name := range []string{"plain", "zipped.gz"} {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, []byte(zipped.String()), 0o600); err != nil {
			t.Fatal(err)
		}
		input, err := open(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := input.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadAll(input); !errors.Is(err, os.ErrClosed) {
			t.Errorf("%s: after Close, reading gave %v", name, err)
		}
	}
}

// Every state that systemd has for a service can be written down, above all those of one that stopped.
func TestEveryStateOfAServiceIsRead(t *testing.T) {
	for _, state := range []string{"active", "reloading", "inactive", "failed", "activating", "deactivating",
		"maintenance", "refreshing"} {
		data := editedIn(t, fullLines(ClusterFile), atRound, `"state":"failed"`, `"state":"`+state+`"`)
		if _, _, err := read(strings.NewReader(data), "some", ClusterFile); err != nil {
			t.Errorf("state %q: %v", state, err)
		}
	}
}
