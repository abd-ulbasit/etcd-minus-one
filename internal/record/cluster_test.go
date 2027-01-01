package record

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// without gives every copy of value that lacks exactly one field, at any depth, by its path.
func without(value any, path string) map[string]any {
	copies := map[string]any{}
	switch v := value.(type) {
	case map[string]any:
		for name := range v {
			less := maps.Clone(v)
			delete(less, name)
			copies[path+"."+name] = less
			for at, changed := range without(v[name], path+"."+name) {
				other := maps.Clone(v)
				other[name] = changed
				copies[at] = other
			}
		}
	case []any:
		for i, item := range v {
			for at, changed := range without(item, path+"."+strconv.Itoa(i)) {
				other := slices.Clone(v)
				other[i] = changed
				copies[at] = other
			}
		}
	}
	return copies
}

// refusalFor is what the reader says when this field is left out. Naming it keeps one rule from
// hiding behind another: a field read as 0 would often be refused by a later check too.
func refusalFor(path string) string {
	field := path[strings.LastIndex(path, ".")+1:]
	switch field {
	case "format":
		return `no "format"`
	case "mark":
		// A node Pod always has one, if only "". A request has one if its op adds one.
		if !strings.Contains(path, ".node.") {
			return "needs a mark"
		}
	case "apiserver", "etcd", "controller_manager", "scheduler", "kubelet", "minus":
		return "the six programs"
	case "found":
		return "has found"
	case "pod", "object":
		// An alert has an object too.
		if !strings.Contains(path, ".alerts.") {
			return "the Pod or the object"
		}
	case "wanted", "generation", "observed_generation", "replicas", "ready_replicas", "updated_replicas":
		return "all of them"
	case "template_mark":
		if strings.HasSuffix(path, ".object.template_mark") || strings.Contains(path, ".objects.items.") {
			return "all of them"
		}
	}
	return `missing field "` + field + `"`
}

// Every field of every new line, at any depth: left out, the line is refused.
func TestEveryFieldLeftOutIsRefused(t *testing.T) {
	tried := 0
	for _, f := range []File{ClusterFile, AlertsFile} {
		good := fullLines(f)
		for i, line := range good {
			var value any
			if err := json.Unmarshal([]byte(line), &value); err != nil {
				t.Fatal(err)
			}
			for path, less := range without(value, "") {
				data, err := json.Marshal(less)
				if err != nil {
					t.Fatal(err)
				}
				lines := slices.Clone(good)
				lines[i] = string(data)
				_, _, err = read(strings.NewReader(join(lines)), "some", f)
				if want := refusalFor(path); err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("file %d, line %d without %s: %v, want %q", f, i+1, path, err, want)
				}
				tried++
			}
		}
	}
	if tried < 200 {
		t.Errorf("only %d fields were tried", tried)
	}
}

// The parts of a round that the issue names, taken out of a good one by name.
func TestARoundWithoutOneOfItsPartsIsRefused(t *testing.T) {
	var round map[string]any
	if err := json.Unmarshal([]byte(fullRound), &round); err != nil {
		t.Fatal(err)
	}
	copies := without(round, "")
	// The object of the row has its get first.
	paths := []string{".gets.0", ".before", ".after", ".before.pods", ".before.objects", ".after.pods", ".after.objects", ".node",
		".programs", ".programs.apiserver", ".programs.etcd", ".programs.controller_manager", ".programs.scheduler",
		".programs.kubelet", ".programs.minus", ".node.items", ".gets"}
	copies[".gets.0"] = withoutFirstGet(t)
	for _, path := range paths {
		data, err := json.Marshal(copies[path])
		if err != nil || copies[path] == nil {
			t.Fatalf("no copy without %s: %v", path, err)
		}
		lines := []string{clusterRun, string(data), `{"kind":"end","lines":2}`}
		want := refusalFor(path)
		if path == ".gets.0" {
			want = "one get of the object of the row"
		}
		_, _, err = read(strings.NewReader(join(lines)), "some", ClusterFile)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("a round without %s: %v, want %q", path, err, want)
		}
	}
}

func withoutFirstGet(t *testing.T) any {
	t.Helper()
	var round any
	if err := json.Unmarshal([]byte(strings.Replace(fullRound, jsonSetGet+",", "", 1)), &round); err != nil {
		t.Fatal(err)
	}
	return round
}

// A StatefulSet and a Deployment each lack each of their numbers once, in each place of a round.
func TestAWorkloadWithoutOneOfItsNumbersIsRefused(t *testing.T) {
	numbers := []string{"wanted", "generation", "observed_generation", "replicas", "ready_replicas",
		"updated_replicas", "template_mark"}
	for _, resource := range []string{ResourceStatefulSets, ResourceDeployments} {
		good := strings.ReplaceAll(fullRound, ResourceStatefulSets, resource)
		var round any
		if err := json.Unmarshal([]byte(good), &round); err != nil {
			t.Fatal(err)
		}
		copies := without(round, "")
		for _, place := range []string{".before.objects.items.0", ".after.objects.items.0", ".gets.0.object"} {
			for _, number := range numbers {
				less, err := json.Marshal(copies[place+"."+number])
				if err != nil || copies[place+"."+number] == nil {
					t.Fatalf("no copy without %s.%s: %v", place, number, err)
				}
				lines := []string{clusterRun, string(less), `{"kind":"end","lines":2}`}
				_, _, err = read(strings.NewReader(join(lines)), "some", ClusterFile)
				if err == nil || !strings.Contains(err.Error(), "all of them") {
					t.Errorf("%s without %s.%s: %v", resource, place, number, err)
				}
			}
		}
		lines := []string{clusterRun, good, `{"kind":"end","lines":2}`}
		if _, _, err := read(strings.NewReader(join(lines)), "some", ClusterFile); err != nil {
			t.Errorf("%s with all numbers: %v", resource, err)
		}
	}
}

// What one edit of one line cannot show.
func TestWrongRoundsOfTwoEditsAreRefused(t *testing.T) {
	// A Pod in the list is not got just because an object of its name is.
	listed := strings.Replace(mapRound, `"items":[]},"objects"`, `"items":[`+strings.Replace(jsonPod, `"keep"`, `"ghost"`, 1)+`]},"objects"`, 1)
	listed = strings.Replace(listed, `,`+jsonNoGhost, ``, 1)
	// The programs are looked at also when the node was not read.
	blind := strings.Replace(fullRound, jsonNode, jsonBlindNode, 1)
	programs := strings.Replace(blind, `"start":11`, `"start":0`, 1)
	for round, want := range map[string]string{listed: `no get of the Pod "ghost"`, programs: `time start`} {
		lines := []string{clusterRun, round, `{"kind":"end","lines":2}`}
		_, _, err := read(strings.NewReader(join(lines)), "some", ClusterFile)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %q for %s", err, want, round)
		}
	}
	// Each reading fails on its own.
	lines := []string{clusterRun, blind, `{"kind":"end","lines":2}`}
	if _, _, err := read(strings.NewReader(join(lines)), "some", ClusterFile); err != nil {
		t.Errorf("a failed node and programs that were read: %v", err)
	}
}

// Every value the design allows, and the edges of the numbers.
func TestEveryValueOfAClusterFieldIsAccepted(t *testing.T) {
	change := func(f File, line int, old string, values ...string) {
		for _, new := range values {
			data := editedIn(t, fullLines(f), line, old, new)
			if _, _, err := read(strings.NewReader(data), "good", f); err != nil {
				t.Errorf("%s: %v", new, err)
			}
		}
	}
	change(ClusterFile, atCreate, `"statefulsets"`, `"pods"`, `"configmaps"`, `"deployments"`)
	change(ClusterFile, atDelete, `"version":""`, `"version":"14"`)
	change(ClusterFile, atUpdate, `"op":"update"`, `"op":"create"`)
	change(ClusterFile, atRound, `"phase":"Running"`, `"phase":"Pending"`, `"phase":"Succeeded"`, `"phase":"Failed"`, `"phase":"Unknown"`)
	change(ClusterFile, atRound, `"template_mark":""`, `"template_mark":"w3"`)
	change(ClusterFile, atRound, `"uid":"u5","mark":"w2"`, `"uid":"u5","mark":""`)
	change(ClusterFile, atRound, `"apiserver":{"attempt":1,"state":"CONTAINER_RUNNING"`,
		`"apiserver":{"attempt":1,"state":"CONTAINER_CREATED"`, `"apiserver":{"attempt":1,"state":"CONTAINER_EXITED"`,
		`"apiserver":{"attempt":1,"state":"CONTAINER_UNKNOWN"`)
	// The reader does not judge the order of the times.
	change(ClusterFile, atRound, `"start":32,"end":33`, `"start":99,"end":1`)
	change(ClusterFile, atRound, `"start":34,"end":35`, `"start":99,"end":1`)
	change(ClusterFile, atRound, `"wanted":1`, `"wanted":0`)
	change(ClusterFile, atRound, `"generation":2`, `"generation":1`)
	change(ClusterFile, atRound, `"observed_generation":1`, `"observed_generation":0`)
	change(ClusterFile, atRound, `"replicas":1,"ready`, `"replicas":0,"ready`)
	change(ClusterFile, atRound, `"attempt":0,"state"`, `"attempt":3,"state"`)
	change(ClusterFile, atRound, `CONTAINER_RUNNING`, `CONTAINER_CREATED`, `CONTAINER_EXITED`, `CONTAINER_UNKNOWN`)
	change(ClusterFile, atRound, `"apiserver":{"attempt":1`, `"apiserver":{"attempt":0`)
	change(ClusterFile, atStep, `"apiserver"`, `"kubelet"`)
	change(ClusterFile, atPair, `"put-back-old"`, `"copy"`, `"put-back-now"`)
	change(ClusterFile, atOutageLine, `"copy"`, `"put-back-old"`, `"put-back-now"`)
	change(AlertsFile, 2, `"firing"`, `"pending"`)
	change(MinusFile, 1, `"late_us":0`, `"late_us":0,"after":"/registry/configmaps/default/go"`)
}

func TestAfterIsReadAndWrittenBack(t *testing.T) {
	data := editedIn(t, fullLines(MinusFile), 1, `"late_us":0`, `"late_us":0,"after":"/go"`)
	run, lines, err := read(strings.NewReader(data), "good", MinusFile)
	if err != nil || run.After != "/go" {
		t.Fatalf("%+v, %v", run, err)
	}
	if got := string(write(t, MinusFile, run, lines)); got != data {
		t.Errorf("wrote\n%s\nwant\n%s", got, data)
	}
}

func TestClusterAndAlertsAreReadFromFiles(t *testing.T) {
	put := func(name string, lines []string) string {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, []byte(join(lines)), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	c, err := ReadCluster(put("cluster.jsonl", clusterLines()))
	if err != nil || c.Run.ID != "r1" || len(c.Lines) != 9 {
		t.Errorf("cluster: %+v, %v", c, err)
	}
	a, err := ReadAlerts(put("alerts.jsonl", alertLines()))
	if err != nil || a.Run.ID != "r1" || len(a.Lines) != 2 || a.Lines[0].T != 80 {
		t.Errorf("alerts: %+v, %v", a, err)
	}
	if _, err := ReadCluster("absent"); err == nil {
		t.Error("a missing cluster.jsonl was accepted")
	}
	if _, err := ReadAlerts("absent"); err == nil {
		t.Error("a missing alerts.jsonl was accepted")
	}
}
