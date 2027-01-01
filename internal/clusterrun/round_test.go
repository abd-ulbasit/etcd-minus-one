package clusterrun

// One round and its line.

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func TestTheOrderOfARound(t *testing.T) {
	f := newFake(t)
	f.addPod("keep")
	w, file := newOut(t)
	c := f.client(w)
	round(t, c)
	want := []string{
		"api LIST pods", "api LIST configmaps", "api GET configmaps/ghost", "api GET pods/keep",
		"crictl --timeout 10s ps -a -o json", "crictl --timeout 10s pods -o json", "api LIST pods", "api LIST configmaps",
		"systemctl show kubelet.service minus.service --property=Id,ActiveState,ExecMainStartTimestamp --timestamp=us+utc",
	}
	if got := f.log(); !slices.Equal(got, want) {
		t.Fatalf("asked in this order:\n%s", strings.Join(got, "\n"))
	}
	r := readRounds(t, w, file)[0]
	times := []int64{r.Start, r.Before.Pods.Start, r.Before.Pods.End, r.Before.Objects.Start, r.Before.Objects.End,
		r.Gets[0].Start, r.Gets[0].End, r.Gets[1].Start, r.Gets[1].End, r.Node.Start, r.Node.End,
		r.After.Pods.Start, r.After.Pods.End, r.After.Objects.Start, r.After.Objects.End, r.Programs.End, r.End}
	if !slices.IsSorted(times) {
		t.Errorf("the times are not in the order of the requests: %v", times)
	}
	// A list with a resourceVersion of 0 is answered from the cache at once, without asking etcd.
	for _, url := range f.urls {
		if strings.Contains(url, "?") {
			t.Errorf("%s has a query", url)
		}
	}
}

func TestWhatARoundShows(t *testing.T) {
	f := newFake(t)
	f.addPod("keep")
	f.maps["ghost"] = f.object("ConfigMap", "ghost", map[string]string{"em1/w2": "", "em1/w1": "", "other": "x"})
	f.maps["kube-root-ca.crt"] = f.object("ConfigMap", "kube-root-ca.crt", nil)
	f.pods["web"] = f.object("Pod", "web", map[string]string{"em1/template": "w2"})
	meta := f.pods["web"]["metadata"].(map[string]any)
	meta["deletionTimestamp"] = "2027-01-01T00:00:00Z"
	f.pods["web"]["status"] = map[string]any{"phase": "Pending"}
	old := inDefault("keep", "s-old")
	old.state, old.id = "CONTAINER_EXITED", "c-old"
	again := inDefault("keep", "s-keep")
	again.attempt = 1
	f.containers(old, again)
	f.sandboxes(sandbox{"s-keep", "default", "keep", "w1"}, sandbox{"s-old", "default", "keep", ""},
		sandbox{"s-dns", "kube-system", "coredns", ""})
	w, file := newOut(t)
	round(t, f.client(w))
	r := readRounds(t, w, file)[0]

	pods := r.Before.Pods.Items
	if len(pods) != 2 || !slices.Equal(pods[0].Marks, []string{"w1"}) || !pods[0].Ready || pods[0].Deleting ||
		pods[1].TemplateMark != "w2" || len(pods[1].Marks) != 0 || pods[1].Ready || !pods[1].Deleting ||
		pods[1].Phase != record.PhasePending || pods[1].UID != "uid-web" {
		t.Errorf("pods: %+v", pods)
	}
	objects := r.Before.Objects
	if objects.Resource != record.ResourceConfigMaps || len(objects.Items) != 1 ||
		objects.Items[0].Name != "ghost" || !slices.Equal(objects.Items[0].Marks, []string{"w1", "w2"}) {
		t.Errorf("objects: %+v", objects)
	}
	if g := r.Gets[0]; !*g.Found || g.Object == nil || g.Object.Version != objects.Items[0].Version {
		t.Errorf("the get of ghost: %+v", g)
	}
	node := r.Node.Items
	if !r.Node.OK || len(node) != 2 || node[0].Sandbox != "s-keep" || node[0].Mark != "w1" || node[0].UID != "uid-keep" ||
		len(node[0].Containers) != 1 || node[0].Containers[0] != (record.Container{Name: "pause", Attempt: 1, State: record.StateRunning}) ||
		node[1].Sandbox != "s-old" || node[1].Containers[0].State != record.StateExited {
		t.Errorf("node: %+v", r.Node)
	}
	want := record.Programs{
		APIServer:         record.StaticPod{State: record.StateRunning, Start: 5000000},
		Etcd:              record.StaticPod{State: record.StateRunning, Start: 5000000},
		ControllerManager: record.StaticPod{State: record.StateRunning, Start: 5000000},
		Scheduler:         record.StaticPod{State: record.StateRunning, Start: 5000000},
		Kubelet:           record.Service{State: "active", Start: 1798797600000001},
		Minus:             record.Service{State: "active", Start: 1798794000500000},
	}
	if !r.Programs.OK || *r.Programs.Programs != want {
		t.Errorf("programs: %+v %+v", r.Programs, r.Programs.Programs)
	}
}

// A get is asked for every name that a list, the node in the round before, or a request of ours
// has. Each case has a name that one source alone knows.
func TestAGetForEveryNameOfEverySource(t *testing.T) {
	for source, plant := range map[string]func(*fakeNode, *Client){
		"the list": func(f *fakeNode, _ *Client) { f.addPod("x") },
		"the node": func(f *fakeNode, _ *Client) {
			f.containers(inDefault("x", "s-x"))
			f.sandboxes(sandbox{"s-x", "default", "x", "w1"})
		},
		"a request": func(_ *fakeNode, c *Client) { c.expect("x") },
	} {
		t.Run(source, func(t *testing.T) {
			f := newFakeWith(t, false)
			w, file := newOut(t)
			c := f.client(w)
			plant(f, c)
			round(t, c)
			round(t, c)
			r := readRounds(t, w, file)[1]
			if len(r.Gets) != 2 || r.Gets[1].Resource != record.ResourcePods || r.Gets[1].Name != "x" {
				t.Fatalf("gets: %+v", r.Gets)
			}
			// Not found is an answer.
			if source != "the list" && (!r.Gets[1].OK || *r.Gets[1].Found) {
				t.Errorf("the get: %+v", r.Gets[1])
			}
		})
	}
}

func TestAPodThatChangesInTheMiddleOfARound(t *testing.T) {
	f := newFakeWith(t, false)
	f.addPod("keep")
	f.fault = func(what string, _ http.ResponseWriter) bool {
		if what == "GET configmaps/ghost" {
			f.addPod("keep")
			f.addPod("new")
		}
		return false
	}
	w, file := newOut(t)
	round(t, f.client(w))
	r := readRounds(t, w, file)[0]
	if len(r.Before.Pods.Items) != 1 || len(r.After.Pods.Items) != 2 ||
		r.Before.Pods.Items[0].Version == r.After.Pods.Items[0].Version {
		t.Errorf("before %+v, after %+v", r.Before.Pods.Items, r.After.Pods.Items)
	}
	// Nothing is asked again.
	if n := len(f.urls); n != 6 {
		t.Errorf("%d requests: %q", n, f.urls)
	}
}

func TestAFailedRequestIsWrittenDown(t *testing.T) {
	f := newFakeWith(t, false)
	f.addPod("keep")
	f.fault = func(_ string, w http.ResponseWriter) bool {
		reply(w, 500, map[string]any{"kind": "Status", "message": "dial tcp 10.1.2.3:2379: refused"})
		return true
	}
	w, file := newOut(t)
	round(t, f.client(w))
	r := readRounds(t, w, file)[0]
	for _, a := range []record.Asked{r.Before.Pods.Asked, r.Before.Objects.Asked, r.After.Pods.Asked, r.After.Objects.Asked, r.Gets[0].Asked} {
		if a.OK || !strings.Contains(a.Error, "500") || strings.Contains(a.Error, "10.1.2.3") || a.Start == 0 || a.End < a.Start {
			t.Errorf("%+v", a)
		}
	}
	if r.Gets[0].Found != nil || !r.Node.OK {
		t.Errorf("%+v", r)
	}
}

// Answers that are no success for us are failures, not empty answers.
func TestAnAnswerThatCannotBeRead(t *testing.T) {
	for name, body := range map[string]string{
		"not JSON":              `{`,
		"another kind":          `{"kind":"Status","metadata":{"name":"ghost"}}`,
		"a part of the list":    `{"kind":"PodList","metadata":{"resourceVersion":"1","continue":"x"},"items":[]}`,
		"no items":              `{"kind":"PodList","metadata":{"resourceVersion":"1"}}`,
		"an object with no uid": `{"kind":"PodList","metadata":{"resourceVersion":"1"},"items":[{"metadata":{"name":"a","resourceVersion":"1"},"status":{"phase":"Running"}}]}`,
		"twice":                 `{"kind":"PodList","metadata":{"resourceVersion":"1"},"items":[{"metadata":{"name":"a","uid":"u","resourceVersion":"1"},"status":{"phase":"Running"}},{"metadata":{"name":"a","uid":"u","resourceVersion":"1"},"status":{"phase":"Running"}}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeWith(t, false)
			f.fault = func(_ string, w http.ResponseWriter) bool { w.Write([]byte(body)); return true }
			w, file := newOut(t)
			round(t, f.client(w))
			r := readRounds(t, w, file)[0]
			if r.Before.Pods.OK || r.Gets[0].OK || r.Before.Pods.Error == "" {
				t.Errorf("%+v", r.Before.Pods)
			}
		})
	}
}

func count(log []string, line string) int {
	n := 0
	for _, l := range log {
		if l == line {
			n++
		}
	}
	return n
}

// Every start is read before the other side saw the request or command, every end after it.
func TestTheTimes(t *testing.T) {
	f := newFakeWith(t, false)
	f.addPod("keep")
	w, file := newOut(t)
	client := f.client(w)
	var clock int64 // moves at each read
	tick := func() int64 { clock++; return clock }
	client.config.Now = tick
	var seen []int64 // when each was asked, in order
	f.fault = func(string, http.ResponseWriter) bool { seen = append(seen, tick()); return false }
	client.config.Execute = func(ctx context.Context, o, e io.Writer, name string, args ...string) error {
		seen = append(seen, tick())
		return f.execute(ctx, o, e, name, args...)
	}
	client.expect("keep")
	round(t, client)
	r := readRounds(t, w, file)[0]
	parts := []record.Asked{r.Before.Pods.Asked, r.Before.Objects.Asked, r.Gets[0].Asked, r.Gets[1].Asked,
		r.Node.Asked, r.Node.Asked, r.After.Pods.Asked, r.After.Objects.Asked, r.Programs.Asked}
	if len(seen) != len(parts) {
		t.Fatalf("%d requests and commands", len(seen))
	}
	for i, a := range parts {
		if seen[i] <= a.Start || seen[i] >= a.End {
			t.Errorf("part %d was asked at %d and is written as %d to %d", i, seen[i], a.Start, a.End)
		}
	}
}

// The programs of the containers are those of the reading of crictl, so their time begins there.
func TestTheProgramsAreAsOldAsTheReadingOfTheNode(t *testing.T) {
	f := newFakeWith(t, false)
	w, file := newOut(t)
	round(t, f.client(w))
	if r := readRounds(t, w, file)[0]; r.Programs.Start != r.Node.Start {
		t.Errorf("node from %d, programs from %d", r.Node.Start, r.Programs.Start)
	}
}

// Each request and command of a round fails alone: that part says so, and no other.
func TestEachPartFailsAlone(t *testing.T) {
	names := []string{"LIST pods", "LIST configmaps", "GET configmaps/ghost", "GET pods/keep", "LIST pods", "LIST configmaps", "pods -o json", "show"}
	for i, name := range names {
		f := newFakeWith(t, false)
		f.addPod("keep")
		w, file := newOut(t)
		c := f.client(w)
		n := 0
		f.fault = func(what string, w http.ResponseWriter) bool {
			n++
			if n == i+1 {
				reply(w, 500, map[string]any{"kind": "Status", "message": "no"})
				return true
			}
			return false
		}
		if i >= 6 {
			c.config.Execute = func(ctx context.Context, o, e io.Writer, p string, args ...string) error {
				if strings.Contains(strings.Join(args, " "), name) {
					return errors.New("no")
				}
				return f.execute(ctx, o, e, p, args...)
			}
		}
		c.expect("keep")
		round(t, c)
		r := readRounds(t, w, file)[0]
		ok := []bool{r.Before.Pods.OK, r.Before.Objects.OK, r.Gets[0].OK, r.Gets[1].OK, r.After.Pods.OK, r.After.Objects.OK, r.Node.OK, r.Programs.OK}
		for j, got := range ok {
			if got == (i == j) {
				t.Errorf("%s failed: part %d says ok %v", name, j, got)
			}
		}
	}
}
