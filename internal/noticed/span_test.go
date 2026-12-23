package noticed

import (
	"strings"
	"testing"
	"time"
)

func TestSpan(t *testing.T) {
	near := time.Date(2026, 12, 23, 13, 0, 0, 0, time.UTC).UnixMicro()
	log := "no header\nI1223 13:00:02.000000   1 a.go:1] later\nE1223 13:00:01.000000   1 a.go:1] earlier\n"
	oldest, newest, err := Span(strings.NewReader(log), near)
	if err != nil || oldest != near+1_000_000 || newest != near+2_000_000 {
		t.Errorf("got %d, %d, %v", oldest-near, newest-near, err)
	}
	for _, bad := range []string{"", "no header\n", "I9999 13:00:00.000000   1 a.go:1] no date\n"} {
		if _, _, err := Span(strings.NewReader(bad), near); err == nil {
			t.Errorf("%q: want an error", bad)
		}
	}
}
