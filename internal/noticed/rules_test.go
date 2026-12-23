package noticed

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

const chart = `{{- if .Values.defaultRules.create }}
spec:
  groups:
  - name: kube-apiserver
    rules:
    # - alert: CommentedOut
    - record: code:apiserver_request_total:rate5m
      expr: sum(apiserver_request_total)
{{- if not .Values.x }}
    - alert: Latency
      annotations:
        summary: slow
      expr: |-
        histogram_quantile(0.9, rate(request_seconds_bucket{job="x"}[5m])) > 1
{{- end }}
    - alert: Recorded
      expr: code:apiserver_request_total:rate5m > 0
    - alert: Terminations
      expr: rate(apiserver_request_terminations_total[5m]) > 0
    - alert: LongerName
      expr: planted_total_seconds > 1 or request_seconds_count_total > 1
    - alert: Sum
      expr: rate(request_seconds_sum[5m]) > 1
    - record: other
      expr: planted_total
  - name: next
    rules:
    - alert: Planted
      expr: increase(planted_total{a="b"}[1m]) > 0
    - alert: Planted
      expr: planted_total > 9
  - name: planted_in_a_group_name_total
`

func rulesFrom(t *testing.T, files map[string]string) (Rules, error) {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return ReadRules(dir)
}

func TestNaming(t *testing.T) {
	rules, err := rulesFrom(t, map[string]string{"templates/rules/a.yaml": chart, "README.md": "planted_total"})
	if err != nil {
		t.Fatal(err)
	}
	for metric, want := range map[string][]string{
		"planted_total":                        {"Planted"},
		"apiserver_request_total":              nil, // only a recording rule, and its name, hold it
		"apiserver_request_terminations_total": {"Terminations"},
		"request_seconds_count":                {"Latency", "Sum"}, // read through its buckets or sum
		"seconds_count":                        nil,
		"planted_in_a_group_name_total":        nil,
		"request_seconds_total":                nil,
	} {
		if got := rules.Naming(metric); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", metric, got, want)
		}
	}
}

func TestNoRulesIsAnError(t *testing.T) {
	if _, err := rulesFrom(t, map[string]string{"a.yaml": "# - alert: No\n"}); err == nil {
		t.Error("a folder with no alert rule was accepted")
	}
	if _, err := ReadRules(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("a missing folder was accepted")
	}
}

// The alerts of the other files must not stand in for those of a file that cannot be read.
func TestUnreadableRuleFileIsAnError(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.yaml"), []byte(chart), 0o644); err != nil {
		t.Fatal(err)
	}
	// A link to nothing cannot be read by any user, root included.
	if err := os.Symlink(filepath.Join(dir, "gone"), filepath.Join(dir, "b.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadRules(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("got %v", err)
	}
}
