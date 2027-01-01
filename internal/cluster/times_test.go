package cluster

import (
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// us are the microseconds of so many seconds.
func us(seconds int64) int64 { return seconds * 1_000_000 }

func timed() *run {
	return &run{firstRequest: us(1), lastRequest: us(10),
		outages: []record.Outage{{Start: us(20), Ready: us(30)}},
		restarts: []record.Step{{What: record.StepAPIServer, Start: us(1000), Ready: us(1060)},
			{What: record.StepKubelet, Start: us(2000), Ready: us(2020)}}}
}

func TestListsCountFrom30Seconds(t *testing.T) {
	r := timed()
	for at, want := range map[int64]bool{us(39): false, us(40) - 1: false, us(40): true, us(41): true,
		// A restart starts no new wait.
		us(1061): true} {
		if got := r.listsCount(at); got != want {
			t.Errorf("at %d: %v", at, got)
		}
	}
}

func TestNodeCountsFrom3Minutes(t *testing.T) {
	r := timed()
	cases := map[int64]bool{
		// The outage ends after the last request, so it is what counts.
		us(210) - 1: false, us(210): true,
		// Until the restart of the API server begins, nothing new has been stopped.
		us(1000) - 1: true, us(1000): false, us(1030): false,
		us(1240) - 1: false, us(1240): true,
		us(2000) - 1: true, us(2000): false,
		us(2200) - 1: false, us(2200): true,
	}
	for at, want := range cases {
		if got := r.nodeCounts(at); got != want {
			t.Errorf("at %d: %v", at, got)
		}
	}
	// Without a stop it is the last request that counts.
	r.outages = nil
	if r.nodeCounts(us(190)-1) || !r.nodeCounts(us(190)) {
		t.Error("3 minutes after the last request")
	}
}

func TestExcused(t *testing.T) {
	r := timed()
	cases := map[int64]bool{us(20) - 1: false, us(20): true, us(30): true, us(30) + 1: false,
		us(999): false, us(1000): true, us(1060): true, us(1060) + 1: false, us(2010): true}
	for at, want := range cases {
		if got := r.excused(at); got != want {
			t.Errorf("at %d: %v", at, got)
		}
	}
}

func TestStepOf(t *testing.T) {
	r := timed()
	cases := map[int64]int{us(1) - 1: -1, us(1): 0, us(1000) - 1: 0, us(1000): 1, us(2000) - 1: 1, us(2000): 2}
	for at, want := range cases {
		if got := r.stepOf(at); got != want {
			t.Errorf("at %d: step %d, want %d", at, got, want)
		}
	}
}
