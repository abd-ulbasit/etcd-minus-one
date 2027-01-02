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

// The mv of this node ends the script, once, right after it moved the folder of etcd away. It notes
// when the manifest goes back while the folder is not there: etcd would begin with an empty one.
const fakeMv = `#!/bin/sh
case "$2" in */manifests/etcd.yaml) [ -e "$EM1_NODE/var/lib/etcd" ] || echo "$*" >>"$EM1_NODE/early" ;; esac
/bin/mv "$@"
case "$2" in *replaced) [ ! -e "$EM1_NODE/cut" ] || { rm "$EM1_NODE/cut"; exit 1; } ;; esac
`

// The cp of this node notes when it is called while etcd may run: the manifest is there, or crictl
// was not asked until it said that the container is gone. On a full disk it stops half way.
const fakeCp = `#!/bin/sh
[ ! -e "$EM1_NODE/etc/kubernetes/manifests/etcd.yaml" ] && [ "$(cat "$EM1_NODE/looks")" -ge 3 ] || echo "$*" >>"$EM1_NODE/early"
/bin/cp "$@"
[ ! -e "$EM1_NODE/full" ] || { for last in "$@"; do :; done; rm "$last/first"; exit 1; }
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
	for name, script := range map[string]string{"crictl": fakeEtcdCrictl, "cp": fakeCp, "mv": fakeMv, "sleep": "#!/bin/sh\n"} {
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
	// go test keeps its last answer unless a file changed that the test itself looked at.
	if _, err := os.Stat(etcdScript); err != nil {
		n.t.Fatal(err)
	}
	os.Remove(filepath.Join(n.root, "looks"))
	there := n.has("etc/kubernetes/manifests/etcd.yaml")
	out, err := exec.Command("bash", append([]string{etcdScript}, args...)...).CombinedOutput()
	if err != nil {
		n.t.Logf("etcd.sh %s: %s", strings.Join(args, " "), out)
	}
	if there && !n.has("etc/kubernetes/manifests/etcd.yaml") {
		n.t.Errorf("after %q the manifest is away", args)
	}
	if n.has("early") {
		n.t.Errorf("%q touched the folder while etcd may have run", args)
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
		"no manifest": {args: []string{"copy"},
			plant: func(n node) { os.Remove(filepath.Join(n.root, "etc/kubernetes/manifests/etcd.yaml")) }},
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

// A put back that ends between its two moves leaves etcd the folder that it had.
func TestAPutBackCutBetweenItsMoves(t *testing.T) {
	n := newNode(t)
	if err := n.etcd("copy"); err != nil {
		t.Fatal(err)
	}
	n.write("cut", "")
	if err := n.etcd("put-back", "old"); err == nil || !n.has("var/lib/etcd/first") {
		t.Errorf("error %v, and etcd starts without its folder", err)
	}
}

// A put back of now that was cut left its copy. A second one would put that back, which is older.
func TestNoSecondCopyOfNow(t *testing.T) {
	n := newNode(t)
	n.write("cut", "")
	if err := n.etcd("put-back", "now"); err == nil {
		t.Error("it was cut, and there is no error")
	}
	n.write("var/lib/etcd/later", "later")
	if err := n.etcd("put-back", "now"); err == nil || !n.has("var/lib/etcd/later") {
		t.Errorf("error %v, and the older copy is in place", err)
	}
}

// A second copy, or a second put back, would change what the row is about.
func TestEtcdOnlyOnce(t *testing.T) {
	n := newNode(t)
	for _, c := range []struct {
		args []string
		ok   bool
	}{{[]string{"copy"}, true}, {[]string{"copy"}, false}, {[]string{"put-back", "old"}, true}, {[]string{"put-back", "now"}, false}} {
		if err := n.etcd(c.args...); (err == nil) != c.ok {
			t.Errorf("%q: %v", c.args, err)
		}
	}
}

// A copy that failed half way is neither taken for a whole one nor left for etcd to start on.
func TestACopyThatFailsHalfWay(t *testing.T) {
	n := newNode(t)
	n.write("full", "")
	if err := n.etcd("copy"); err == nil || n.has("var/lib/em1-etcd-copy") {
		t.Errorf("error %v, and half a copy is there as a whole one", err)
	}
	os.Remove(filepath.Join(n.root, "full"))
	if err := n.etcd("copy"); err != nil {
		t.Fatal(err)
	}
	n.write("full", "")
	if err := n.etcd("put-back", "old"); err == nil || !n.has("var/lib/etcd/first") {
		t.Errorf("error %v, and etcd starts on half a folder", err)
	}
}
