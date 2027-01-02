package main

import (
	"context"
	"encoding/base64"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/clusterrun"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func encoded(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

// The form of /etc/kubernetes/admin.conf, as kubeadm writes it. The values are made up.
var adminConf = `apiVersion: v1
clusters:
- cluster:
    certificate-authority-data: ` + encoded("ca") + `
    server: https://node:6443
  name: kubernetes
contexts:
- context:
    cluster: kubernetes
    user: kubernetes-admin
  name: kubernetes-admin@kubernetes
current-context: kubernetes-admin@kubernetes
kind: Config
users:
- name: kubernetes-admin
  user:
    client-certificate-data: ` + encoded("cert") + `
    client-key-data: ` + encoded("key") + `
`

func kubeconfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "admin.conf")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// The form of lab/cluster/rules.yaml: the names of alerts, and other lines.
const rulesYAML = `groups:
- name: a
  rules:
  - alert: First
    expr: up == 0
  - record: not:this
    expr: sum(up)
- name: em1
  rules:
  - alert: EtcdMinusOneKeepExists
    annotations:
      summary: "- alert: NotThis"
`

func rulesFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rules.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTheCommandLine(t *testing.T) {
	conf := kubeconfig(t, adminConf)
	good := []string{"-row", "4", "-run", "r", "-out", "o", "-image", "pause:1", "-kubeconfig", conf,
		"-prometheus", "http://prom:9090", "-rules", rulesFile(t, rulesYAML)}
	s, err := parse(good, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	c := s.config
	if c.Server != "https://node:6443" || string(c.CA) != "ca" || string(c.Cert) != "cert" || string(c.Key) != "key" ||
		c.Row.Number != 4 || c.Dir != "o" || c.Image != "pause:1" || c.Health != "http://127.0.0.1:10248/healthz" ||
		s.run.ID != "r" || s.run.Part != record.PartB || s.run.Commit == "" ||
		s.lengths != (clusterrun.Lengths{First: 20 * time.Minute, AfterAPIServer: 5 * time.Minute, AfterKubelet: 5 * time.Minute}) {
		t.Errorf("%+v", s)
	}
	if c.Prometheus != "http://prom:9090" || !slices.Equal(c.Rules, []string{"First", "not:this", "EtcdMinusOneKeepExists"}) {
		t.Errorf("Prometheus %q, rules %q", c.Prometheus, c.Rules)
	}
	s, err = parse(append(slices.Clone(good), "-minutes", "4,3,2"), io.Discard)
	if err != nil || s.lengths != (clusterrun.Lengths{First: 4 * time.Minute, AfterAPIServer: 3 * time.Minute, AfterKubelet: 2 * time.Minute}) {
		t.Errorf("-minutes 4,3,2: %+v, %v", s.lengths, err)
	}
	// Row 7 needs the variant and etcd.sh, which is beside the client in the node.
	if c.Variant != "" || c.EtcdScript != "/em1/etcd.sh" {
		t.Errorf("variant %q, script %q", c.Variant, c.EtcdScript)
	}
	s, err = parse(append(slices.Clone(good), "-variant", "twin", "-etcd", "/x.sh"), io.Discard)
	if err != nil || s.config.Variant != clusterrun.Twin || s.config.EtcdScript != "/x.sh" {
		t.Errorf("%+v, %v", s.config, err)
	}
	bad := map[string][]string{
		"-variant brake":         append(slices.Clone(good), "-variant", "brake"),
		"-row is missing":        good[2:],
		"-run is missing":        append(good[:2:2], good[4:]...),
		"-out is missing":        append(good[:4:4], good[6:]...),
		"-image is missing":      append(good[:6:6], good[8:]...),
		"-prometheus is missing": append(good[:10:10], good[12:]...),
		"-rules is missing":      good[:12],
		"names no rule":          append(good[:12:12], "-rules", rulesFile(t, "groups: []\n")),
		"reading the rules":      append(good[:12:12], "-rules", "nothing"),
		"there is no such row":   append([]string{"-row", "2"}, good[2:]...),
		"want three":             append(slices.Clone(good), "-minutes", "4,4"),
		"below 1":                append(slices.Clone(good), "-minutes", "4,0,4"),
		"invalid syntax":         append(slices.Clone(good), "-minutes", "4,x,4"),
		"given twice":            append(slices.Clone(good), "-run", "s"),
		"would be ignored: more": append(slices.Clone(good), "more"),
		"no such file":           append(append(good[:8:8], good[10:]...), "-kubeconfig", "nothing"),
		"flag provided but not":  {"-nonsense"},
	}
	for says, args := range bad {
		if _, err := parse(args, io.Discard); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%q: error %v, want %q in it", args, err, says)
		}
	}
}

func TestAKubeconfigThatCannotBeRead(t *testing.T) {
	for says, content := range map[string]string{
		`no "server"`:              strings.Replace(adminConf, "server:", "address:", 1),
		`no "client-key-data"`:     strings.Replace(adminConf, "client-key-data:", "client-key:", 1),
		`"server" is there twice`:  adminConf + "    server: https://other:6443\n",
		"certificate-authority-da": strings.Replace(adminConf, encoded("ca"), "!!", 1),
	} {
		if _, err := readKubeconfig([]byte(content)); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("error %v, want %q in it", err, says)
		}
	}
}

func FuzzReadKubeconfig(f *testing.F) {
	f.Add([]byte(adminConf))
	f.Add([]byte("server: x\nclient-key-data:"))
	f.Fuzz(func(t *testing.T, data []byte) {
		k, err := readKubeconfig(data)
		if err == nil && (k.server == "" || len(k.ca) == 0 || len(k.cert) == 0 || len(k.key) == 0) {
			t.Fatalf("%q read as %+v", data, k)
		}
	})
}

func TestTheCommit(t *testing.T) {
	if got := commitFrom(nil); got != "unknown" {
		t.Errorf("%q", got)
	}
	built := settings("vcs.revision", "abc", "vcs.modified", "true")
	if got := commitFrom(built); got != "abc-modified" {
		t.Errorf("%q", got)
	}
}

// A run that cannot reach its server ends with an error and no file with an end line.
func TestRunWithCertificatesThatAreNone(t *testing.T) {
	out := t.TempDir()
	args := []string{"-row", "4", "-run", "r", "-out", out, "-image", "pause:1", "-kubeconfig", kubeconfig(t, adminConf),
		"-prometheus", "http://prom:9090", "-rules", rulesFile(t, rulesYAML)}
	err := run(context.Background(), args, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "the CA holds no certificate") {
		t.Fatalf("error %v", err)
	}
	if _, err := record.ReadCluster(filepath.Join(out, "cluster.jsonl")); err == nil {
		t.Error("the file has its end line")
	}
}

func settings(pairs ...string) []debug.BuildSetting {
	var all []debug.BuildSetting
	for i := 0; i < len(pairs); i += 2 {
		all = append(all, debug.BuildSetting{Key: pairs[i], Value: pairs[i+1]})
	}
	return all
}
