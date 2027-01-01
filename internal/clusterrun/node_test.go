package clusterrun

// What is read from crictl and systemd.

import (
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// One failed reading in a round that counts makes the step one that cannot be judged.
func TestTheNodeIsReadAgainAfterAnyFailure(t *testing.T) {
	for _, last := range []string{"ps -a -o json", "pods -o json"} {
		f := newFakeWith(t, false)
		w, file := newOut(t)
		c := f.client(w)
		c.config.Execute = failing(f, 1, last)
		round(t, c)
		r := readRounds(t, w, file)[0]
		if !r.Node.OK || !r.Programs.OK {
			t.Errorf("%s failed once: node %+v, programs %+v", last, r.Node, r.Programs)
		}
	}
}

// Of a program the container that was created last counts, and an ended one says so.
func TestTheLastContainerOfAProgram(t *testing.T) {
	f := newFakeWith(t, false)
	newer := static("kube-apiserver", 7000000)
	newer.attempt, newer.state, newer.id = 1, "CONTAINER_EXITED", "c-new"
	// In whatever order crictl lists them.
	for _, all := range [][]box{append([]box{newer}, statics()...), append(statics(), newer)} {
		f.put("ps.json", psJSON(all))
		w, file := newOut(t)
		round(t, f.client(w))
		got := readRounds(t, w, file)[0].Programs.APIServer
		if got != (record.StaticPod{Attempt: 1, State: record.StateExited, Start: 7000000}) {
			t.Errorf("%+v", got)
		}
	}
}

func TestCrictlFails(t *testing.T) {
	f := newFake(t)
	f.put("broken", "")
	w, file := newOut(t)
	round(t, f.client(w))
	r := readRounds(t, w, file)[0]
	if r.Node.OK || r.Programs.OK || !strings.Contains(r.Node.Error, "no answer from the runtime") || r.Programs.Error == "" {
		t.Errorf("node %+v, programs %+v", r.Node, r.Programs)
	}
}

func TestAReadingThatFails(t *testing.T) {
	for name, c := range map[string]struct {
		plant          func(*fakeNode)
		node, programs bool
	}{
		"ps prints nothing we know": {func(f *fakeNode) { f.put("ps.json", `{}`) }, false, false},
		"pods prints no JSON":       {func(f *fakeNode) { f.put("pods.json", `x`) }, false, true},
		"a program is not listed":   {func(f *fakeNode) { f.put("ps.json", `{"containers":[]}`) }, true, false},
		"a service is missing":      {func(f *fakeNode) { f.put("show.txt", "Id=kubelet.service\n") }, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeWith(t, false)
			c.plant(f)
			w, file := newOut(t)
			round(t, f.client(w))
			r := readRounds(t, w, file)[0]
			if r.Node.OK != c.node || r.Programs.OK != c.programs {
				t.Errorf("node %+v, programs %+v", r.Node, r.Programs)
			}
		})
	}
}

// The two are joined by the ID of the sandbox: one name may have two sandboxes.
func TestAContainerWhoseSandboxIsGone(t *testing.T) {
	orphan := inDefault("keep", "s-gone")
	t.Run("the second reading helps", func(t *testing.T) {
		f := newFakeWith(t, false)
		f.put("ps.once", psJSON(append(statics(), orphan)))
		w, file := newOut(t)
		round(t, f.client(w))
		r := readRounds(t, w, file)[0]
		if !r.Node.OK || len(r.Node.Items) != 0 {
			t.Errorf("%+v", r.Node)
		}
		if n := count(f.log(), "crictl --timeout 10s pods -o json"); n != 2 {
			t.Errorf("the node was read %d times", n)
		}
	})
	t.Run("it does not", func(t *testing.T) {
		f := newFakeWith(t, false)
		f.containers(orphan)
		f.sandboxes(sandbox{"s-keep", "default", "pause", "w1"})
		w, file := newOut(t)
		round(t, f.client(w))
		r := readRounds(t, w, file)[0]
		if r.Node.OK || len(r.Node.Items) != 0 || !strings.Contains(r.Node.Error, "s-gone") || !r.Programs.OK {
			t.Errorf("%+v, programs %+v", r.Node, r.Programs)
		}
		if n := count(f.log(), "crictl --timeout 10s ps -a -o json"); n != 2 {
			t.Errorf("the node was read %d times", n)
		}
	})
}

const goodContainer = `{"containers":[{"id":"c1","podSandboxId":"s1","state":"CONTAINER_RUNNING","createdAt":"1000",
"metadata":{"name":"kube-apiserver","attempt":0},"labels":{"io.kubernetes.pod.namespace":"kube-system"}}]}`

const goodSandbox = `{"items":[{"id":"s1","metadata":{"name":"keep","uid":"u1","namespace":"default"}}]}`

const goodService = "Id=kubelet.service\nActiveState=active\nExecMainStartTimestamp=Fri 2027-01-01 10:00:00.000001 UTC\n"

// broken gives the good text with one thing changed, and fails the test if that thing is not there.
func broken(t *testing.T, good, old, new string) []byte {
	t.Helper()
	if !strings.Contains(good, old) {
		t.Fatalf("%q is not in %q", old, good)
	}
	return []byte(strings.Replace(good, old, new, 1))
}

func TestWhatAContainerMustHave(t *testing.T) {
	if all, err := readContainers([]byte(goodContainer)); err != nil || len(all) != 1 || all[0].Created != 1 {
		t.Fatalf("%+v, %v", all, err)
	}
	for old, new := range map[string]string{
		`"1000"`: `"999"`, `"c1"`: `""`, `"s1"`: `""`, `"kube-apiserver"`: `""`, `"attempt":0`: `"attempt":-1`,
		`"kube-system"`: `""`, `"CONTAINER_RUNNING"`: `"RUNNING"`,
	} {
		if all, err := readContainers(broken(t, goodContainer, old, new)); err == nil {
			t.Errorf("%s as %s: %+v", old, new, all)
		}
	}
	if _, err := readContainers(broken(t, goodContainer, `"1000"`, `"soon"`)); err == nil {
		t.Error("a time that is no number")
	}
}

func TestWhatASandboxMustHave(t *testing.T) {
	if all, err := readSandboxes([]byte(goodSandbox)); err != nil || len(all) != 1 {
		t.Fatalf("%+v, %v", all, err)
	}
	for old, new := range map[string]string{`"s1"`: `""`, `"keep"`: `""`, `"u1"`: `""`, `"default"`: `""`} {
		if all, err := readSandboxes(broken(t, goodSandbox, old, new)); err == nil {
			t.Errorf("%s as %s: %+v", old, new, all)
		}
	}
	// One of another namespace is left out, and the ones after it are not.
	two := broken(t, goodSandbox, `[`, `[{"id":"s0","metadata":{"name":"dns","uid":"u0","namespace":"kube-system"}},`)
	if all, err := readSandboxes(two); err != nil || len(all) != 1 || all[0].Name != "keep" {
		t.Errorf("%+v, %v", all, err)
	}
}

func TestWhatAServiceMustHave(t *testing.T) {
	all, err := readServices([]byte(goodService))
	if err != nil || all["kubelet.service"].State != record.ServiceActive {
		t.Fatalf("%+v, %v", all, err)
	}
	for old, new := range map[string]string{
		" UTC": " CET", "ActiveState=active": "ActiveState=asleep", "Id=kubelet.service": "Id=",
		"Fri 2027-01-01 10:00:00.000001": "Thu 1970-01-01 00:00:00.000000", "Fri 2027": "2027",
	} {
		if all, err := readServices(broken(t, goodService, old, new)); err == nil {
			t.Errorf("%s as %s: %+v", old, new, all)
		}
	}
}

// A Pod of default may have a container with the name of a program of the cluster.
func TestAProgramIsOneOfKubeSystem(t *testing.T) {
	ours := container{ID: "a", Namespace: "kube-system", Name: "etcd", Created: 1}
	other := container{ID: "b", Namespace: "default", Name: "etcd", Created: 2}
	if got, err := newest([]container{ours, other}, "etcd"); err != nil || got.ID != "a" {
		t.Errorf("%+v, %v", got, err)
	}
}

// A Pod of a template carries the mark of the template, and rows 1 and 5 are judged by it. Beside
// it the mark of an earlier request may stand.
func TestTheMarkOfATemplateOnTheNode(t *testing.T) {
	if got := nodeMark(map[string]string{"em1/template": "w2", "em1/w1": ""}); got != "w2" {
		t.Errorf("%q", got)
	}
}
