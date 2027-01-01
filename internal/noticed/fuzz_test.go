package noticed

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func FuzzReadLog(f *testing.F) {
	f.Add(before + "E1223 13:00:01.000000   1 a.go:1] x 12\n" + after)
	f.Add("W0229 23:59:59.999999 1 ] \n\n\tmore")
	f.Fuzz(func(t *testing.T, text string) {
		window := Window{Change: "delete", From: deleted.UnixMicro(), To: restarted.UnixMicro()}
		set := Set{}
		if err := addLogLines(set, window, strings.NewReader(text)); err != nil {
			return
		}
		for signal := range set {
			if signal.Kind != LogLine || strings.ContainsAny(signal.Name, "0123456789\n") {
				t.Fatalf("bad signal %q", signal)
			}
		}
	})
}

func FuzzAlerts(f *testing.F) {
	f.Add(chart, "planted_total")
	f.Fuzz(func(t *testing.T, text, metric string) {
		// A metric's name comes from metrics.jsonl, whose reader refuses one that is not UTF-8.
		if !utf8.ValidString(metric) {
			t.Skip()
		}
		rules := alertsIn(text)
		for _, name := range (Rules{rules}).Naming(metric) {
			if !strings.Contains(text, name) {
				t.Fatalf("alert %q is not in the text", name)
			}
		}
	})
}
