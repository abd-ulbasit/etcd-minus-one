package runfolder

// The folder of a run in a whole cluster. want.json says "cluster": true, and the files are those
// that lab/collect.sh wants of such a run:
//
//	want.json  a/minus.jsonl  a/saved/  b/minus.jsonl  b/cluster.jsonl  b/audit.jsonl
//	b/metrics.jsonl  b/alerts.jsonl  b/apiserver-1.log  b/apiserver-2.log

import (
	"encoding/json"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// threeNumbers is the shape of a version of etcd. Only want.json says the version, and "latest" or "?"
// in all nine runs would pass for one.
var threeNumbers = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

// Cluster is what the folder of a cluster run holds. Observation of the Folder stays empty.
type Cluster struct {
	*Folder
	Network string // the IPv4 network of kind
	// Kubernetes and Etcd are the versions that want.json names.
	Kubernetes, Etcd string
	Lines            record.Cluster
	Audit            []record.AuditEvent
	Alerts           record.Alerts
}

// IsCluster says that want.json of the folder speaks of a cluster, whatever it says of it. Such a
// folder is judged by the rules of a cluster run, which refuse it if want.json is not as it must be.
func IsCluster(dir string) bool {
	data, err := os.ReadFile(filepath.Join(dir, "want.json"))
	if err != nil {
		return false
	}
	names, err := fieldNames(data)
	return err == nil && slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, "cluster") })
}

// ReadCluster reads the folder of a cluster run. known are the numbers of the rows of a cluster.
// As Read, it reads everything, and leaves what run A saved alone under the same conditions.
func ReadCluster(dir string, known []int) *Cluster {
	c := &Cluster{Folder: &Folder{Dir: dir}}
	f := c.Folder
	c.readWant(filepath.Join(dir, "want.json"), known)
	c.LogA = readLines(f, dir, "a/minus.jsonl", record.PartA, record.ReadLog, func(l record.Log) record.Run { return l.Run })
	c.LogB = readLines(f, dir, "b/minus.jsonl", record.PartB, record.ReadLog, func(l record.Log) record.Run { return l.Run })
	c.Lines = readLines(f, dir, "b/cluster.jsonl", record.PartB, record.ReadCluster,
		func(l record.Cluster) record.Run { return l.Run })
	c.readAudit(dir)
	c.Metrics = readLines(f, dir, "b/metrics.jsonl", record.PartB, record.ReadMetrics,
		func(m record.Metrics) record.Run { return m.Run })
	c.Alerts = readLines(f, dir, "b/alerts.jsonl", record.PartB, record.ReadAlerts,
		func(a record.Alerts) record.Run { return a.Run })
	if c.RowNumber != 0 && c.isOneRun() && c.ranTheClusterFlag() {
		c.readSaved(filepath.Join(dir, "a", "saved"))
	}
	c.readRest(dir)
	return c
}

func (c *Cluster) readWant(path string, known []int) {
	c.Folder.readWant(path, known, "cluster", "network", "kubernetes", "etcd")
	data, err := os.ReadFile(path)
	var want map[string]json.RawMessage
	if err != nil || json.Unmarshal(data, &want) != nil {
		return // Folder.readWant has said why
	}
	if got := string(want["cluster"]); got != "true" {
		c.Fail(`want.json: rule: a cluster run says "cluster": true, found %q`, got)
	}
	// An error leaves Network empty, which is no IPv4 network either.
	_ = json.Unmarshal(want["network"], &c.Network)
	if network, err := netip.ParsePrefix(c.Network); err != nil || !network.Addr().Is4() {
		c.Fail("want.json: rule: a cluster run names the IPv4 network of kind, found %q", c.Network)
	}
	c.Kubernetes, c.Etcd = text(want["kubernetes"]), text(want["etcd"])
	if c.Kubernetes == "" {
		c.Fail(`want.json: rule: a cluster run names the version of Kubernetes, found ""`)
	}
	if !threeNumbers.MatchString(c.Etcd) {
		c.Fail("want.json: rule: a cluster run names the version of etcd as three numbers, like 3.7.0: found %q", c.Etcd)
	}
}

// text is the string that a field of want.json holds, or "" when it holds none.
func text(field json.RawMessage) string {
	var s string
	if json.Unmarshal(field, &s) != nil {
		return ""
	}
	return s
}

// readAudit reads the audit log. Kubernetes writes it, so it names no run and no commit.
func (c *Cluster) readAudit(dir string) {
	path, err := plainOrZipped(filepath.Join(dir, "b", "audit.jsonl"))
	if err == nil {
		c.Audit, err = record.ReadAudit(path)
	}
	if err != nil {
		c.Fail("b/audit.jsonl: %v", err)
	}
}

// ranTheClusterFlag is ranTheFlagOfTheRow for a row of a cluster. Row 7 has no flag in any variant.
func (c *Cluster) ranTheClusterFlag() bool {
	setting := c.LogA.Run.Setting
	if setting == nil {
		return false
	}
	row, err := rows.ClusterByNumber(c.RowNumber)
	stopped := slices.ContainsFunc(c.Lines.Lines, func(l record.ClusterLine) bool {
		_, outage := l.(record.Outage)
		return outage
	})
	clean := setting.Flag == "" && c.Variant == fired.Clean && c.Lines.Run.ID != "" && !stopped
	return clean || (err == nil && setting.Flag == row.Flag)
}
