package clusterrun

// lab/cluster/etcd.sh, which row 7 runs in the node, on a folder that stands for the node and with a
// crictl of our own. In a node it is tried by hand.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const etcdScript = "../../lab/cluster/etcd.sh"

// The etcd of this node runs for two more looks after its manifest is gone, and writes once more
// before it ends, as one that was asked to end may.
const fakeEtcdCrictl = `#!/bin/sh
echo "crictl $*" >>"$EM1_NODE/log"
[ ! -e "$EM1_NODE/broken" ] || exit 1
[ ! -e "$EM1_NODE/etc/kubernetes/manifests/etcd.yaml" ] || { echo e1; exit 0; }
looks=$(cat "$EM1_NODE/looks" 2>/dev/null || echo 0)
echo $((looks + 1)) >"$EM1_NODE/looks"
[ "$looks" -lt 2 ] && { echo e1; [ "$looks" -lt 1 ] || echo last >"$EM1_NODE/var/lib/etcd/last"; }
exit 0
`

type node struct {
	t    *testing.T
	root string
}

func newNode(t *testing.T) node {
	t.Helper()
	n := node{t, t.TempDir()}
	bin := t.TempDir()
	// The script's second between two looks is for a real etcd. Here it would cost each of the
	// hundreds of runs of the mutation tests ten seconds.
	for name, script := range map[string]string{"crictl": fakeEtcdCrictl, "sleep": "#!/bin/sh\n"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("EM1_NODE", n.root)
	for _, dir := range []string{"etc/kubernetes/manifests", "var/lib/etcd"} {
		if err := os.MkdirAll(filepath.Join(n.root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	n.write("etc/kubernetes/manifests/etcd.yaml", "manifest")
	n.write("var/lib/etcd/first", "first")
	return n
}

func (n node) write(name, text string) {
	n.t.Helper()
	if err := os.WriteFile(filepath.Join(n.root, name), []byte(text), 0o644); err != nil {
		n.t.Fatal(err)
	}
}

func (n node) has(name string) bool {
	_, err := os.Stat(filepath.Join(n.root, name))
	return err == nil
}

// etcd runs the script. Its etcd takes two looks to end each time.
func (n node) etcd(args ...string) error {
	os.Remove(filepath.Join(n.root, "looks"))
	out, err := exec.Command("bash", append([]string{etcdScript}, args...)...).CombinedOutput()
	if err != nil {
		n.t.Logf("etcd.sh %s: %s", strings.Join(args, " "), out)
	}
	if !n.has("etc/kubernetes/manifests/etcd.yaml") {
		n.t.Errorf("after %q the manifest is away", args)
	}
	return err
}

func TestPutBackTheOlderCopy(t *testing.T) {
	n := newNode(t)
	if err := n.etcd("copy"); err != nil {
		t.Fatal(err)
	}
	// The write of an etcd that was ending is in the copy: the copy waited until it was gone.
	if !n.has("var/lib/em1-etcd-copy/last") {
		t.Error("the copy was made while etcd still ran")
	}
	n.write("var/lib/etcd/later", "later")
	if err := n.etcd("put-back", "old"); err != nil {
		t.Fatal(err)
	}
	if n.has("var/lib/etcd/later") || !n.has("var/lib/etcd/first") {
		t.Error("the older copy is not in place")
	}
}

func TestPutBackACopyOfNow(t *testing.T) {
	n := newNode(t)
	if err := n.etcd("copy"); err != nil {
		t.Fatal(err)
	}
	n.write("var/lib/etcd/later", "later")
	if err := n.etcd("put-back", "now"); err != nil {
		t.Fatal(err)
	}
	if !n.has("var/lib/etcd/later") || !n.has("var/lib/etcd/first") {
		t.Error("something is lost")
	}
	// It is a copy that is in place, not the folder that was never moved.
	if !n.has("var/lib/em1-etcd-replaced/later") {
		t.Error("nothing was put back")
	}
}

func TestEtcdThatCannotBeDone(t *testing.T) {
	for name, c := range map[string]struct {
		args  []string
		plant func(node)
		stops bool // whether etcd was stopped before it failed
	}{
		"no such step":            {args: []string{"put-back", "new"}},
		"put back without a copy": {args: []string{"put-back", "old"}},
		"crictl fails":            {args: []string{"copy"}, plant: func(n node) { n.write("broken", "") }, stops: true},
		"etcd does not end": {args: []string{"copy"}, stops: true,
			plant: func(n node) { n.t.Setenv("EM1_WAIT", "0") }},
	} {
		t.Run(name, func(t *testing.T) {
			n := newNode(t)
			if c.plant != nil {
				c.plant(n)
			}
			if err := n.etcd(c.args...); err == nil {
				t.Error("no error")
			}
			if n.has("var/lib/em1-etcd-copy") || n.has("log") != c.stops {
				t.Errorf("a copy was made, or crictl was asked: %v", n.has("log"))
			}
		})
	}
}
