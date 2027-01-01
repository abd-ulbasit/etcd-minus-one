package clusterrun

// The node of the fake: what crictl and systemctl say about it.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func (f *fakeNode) put(name, content string) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, name), []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

// A container of the fake node. The program is the name of its container.
type box struct {
	id, sandbox, namespace, program, state string
	attempt                                int
	created                                int64 // microseconds
}

func static(name string, created int64) box {
	return box{id: "c-" + name, sandbox: "s-" + name, namespace: "kube-system", program: name,
		state: "CONTAINER_RUNNING", created: created}
}

// statics are the four programs that crictl knows.
func statics() []box {
	var all []box
	for _, name := range []string{"kube-apiserver", "etcd", "kube-controller-manager", "kube-scheduler"} {
		all = append(all, static(name, 5000000))
	}
	return all
}

func inDefault(pod, sandbox string) box {
	return box{id: "c-" + sandbox, sandbox: sandbox, namespace: "default", program: "pause",
		state: "CONTAINER_RUNNING", created: 6000000}
}

func psJSON(all []box) string {
	items := []any{}
	for _, b := range all {
		items = append(items, map[string]any{"id": b.id, "podSandboxId": b.sandbox,
			"metadata": map[string]any{"name": b.program, "attempt": b.attempt}, "state": b.state,
			"createdAt": strconv.FormatInt(b.created*1000, 10),
			"labels":    map[string]string{"io.kubernetes.pod.namespace": b.namespace}})
	}
	data, _ := json.Marshal(map[string]any{"containers": items})
	return string(data)
}

// containers sets what crictl ps says: the four programs and these.
func (f *fakeNode) containers(more ...box) {
	all := statics()
	if f.born != 0 {
		all[0].created = f.born
	}
	f.put("ps.json", psJSON(append(all, more...)))
}

type sandbox struct{ id, namespace, name, mark string }

func podsJSON(all []sandbox) string {
	items := []any{}
	for _, s := range all {
		item := map[string]any{"id": s.id, "metadata": map[string]any{"name": s.name, "uid": "uid-" + s.name, "namespace": s.namespace}}
		if mark, ofTemplate := strings.CutPrefix(s.mark, "template:"); ofTemplate {
			item["annotations"] = map[string]string{"em1/template": mark}
		} else if s.mark != "" {
			item["annotations"] = map[string]string{"em1/" + s.mark: ""}
		}
		items = append(items, item)
	}
	data, _ := json.Marshal(map[string]any{"items": items})
	return string(data)
}

func (f *fakeNode) sandboxes(all ...sandbox) { f.put("pods.json", podsJSON(all)) }

func (f *fakeNode) services(kubelet, minus string) {
	f.put("show.txt", fmt.Sprintf("Id=kubelet.service\nActiveState=%s\nExecMainStartTimestamp=Fri 2027-01-01 10:00:00.000001 UTC\n\n"+
		"Id=minus.service\nActiveState=%s\nExecMainStartTimestamp=Fri 2027-01-01 09:00:00.500000 UTC\n", kubelet, minus))
}

// crictl prints ps.once or pods.once one time, if it is there, and then the usual reply.
const fakeCrictl = `#!/bin/sh
echo "crictl $*" >>"$FAKE/log"
[ "$1" != --timeout ] || shift 2
[ ! -e "$FAKE/broken" ] || { echo "crictl: no answer from the runtime" >&2; exit 1; }
case "$1" in
  stop)
    if [ "$2 $3" = "-t 70" ]; then echo "by itself" >"$FAKE/ended"; else echo killed >"$FAKE/ended"; fi
    : >"$FAKE/stopped" ;;
  logs) echo "I0101 10:00:00.000000       1 server.go:1] the log of $2" >&2 ;;
  ps|pods)
    if [ -e "$FAKE/$1.once" ]; then cat "$FAKE/$1.once"; rm "$FAKE/$1.once"; else cat "$FAKE/$1.json"; fi ;;
  *) echo "fake crictl: $*" >&2; exit 2 ;;
esac
`

const fakeSystemctl = `#!/bin/sh
echo "systemctl $*" >>"$FAKE/log"
case "$1" in
  show) [ ! -e "$FAKE/noshow" ] || exit 1
    cat "$FAKE/show.txt" ;;
  restart) : >"$FAKE/restarting" ;;
  *) echo "fake systemctl: $*" >&2; exit 2 ;;
esac
`

// execute is the two scripts again, without a process.
func (f *fakeNode) execute(ctx context.Context, out, said io.Writer, name string, args ...string) error {
	f.note(name + " " + strings.Join(args, " "))
	if args[0] == "--timeout" {
		args = args[2:]
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if name == "crictl" && f.exists("broken") {
		fmt.Fprintln(said, "crictl: no answer from the runtime")
		return errors.New("exit status 1")
	}
	what := name + " " + args[0]
	switch what {
	case "crictl stop":
		how := "killed\n"
		if args[1] == "-t" && args[2] == "70" {
			how = "by itself\n"
		}
		f.put("ended", how)
		f.put("stopped", "")
	case "crictl logs":
		fmt.Fprintln(said, "I0101 10:00:00.000000       1 server.go:1] the log of "+args[1])
	case "systemctl restart":
		f.put("restarting", "")
	case "crictl ps", "crictl pods", "systemctl show":
		if what == "systemctl show" && f.exists("noshow") {
			return errors.New("exit status 1")
		}
		file := map[string]string{"ps": "ps.json", "pods": "pods.json", "show": "show.txt"}[args[0]]
		once := args[0] + ".once"
		if f.exists(once) {
			file = once
			defer os.Remove(filepath.Join(f.dir, once))
		}
		data, err := os.ReadFile(filepath.Join(f.dir, file))
		out.Write(data)
		return err
	default:
		return fmt.Errorf("fake: %s", what)
	}
	return nil
}

func (f *fakeNode) exists(name string) bool {
	_, err := os.Stat(filepath.Join(f.dir, name))
	return err == nil
}

type executor = func(context.Context, io.Writer, io.Writer, string, ...string) error

// failing makes the first n calls fail whose last words say so.
func failing(f *fakeNode, n int, last string) executor {
	return func(ctx context.Context, out, said io.Writer, name string, args ...string) error {
		if n > 0 && strings.HasSuffix(name+" "+strings.Join(args, " "), last) {
			n--
			return errors.New("context deadline exceeded")
		}
		return f.execute(ctx, out, said, name, args...)
	}
}
