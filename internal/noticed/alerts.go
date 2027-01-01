package noticed

// The alerts of one run. An alert that was not seen because nothing was measured must never look
// like an alert that did not fire.

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// AlertSignal is the kind of a signal that is an alert. Its name is that of the alert.
const AlertSignal = "alert"

// OwnAlert is our rule that is true all the time. It shows that the rules were loaded: a reading
// without it firing is no data, whatever it says. No table counts it as an alert.
const OwnAlert = "EtcdMinusOneKeepExists"

// Alerts are asked for every 30 seconds. A longer silence than this is a lost reading.
const maxReadingGap = 45 * time.Second

const restart = "restart of the API server"

// Heard is what Prometheus said about one run.
type Heard struct {
	// Answered says that there was data all through the window. Without it the run says nothing
	// about which alerts fired in the window, also not that none did.
	Answered bool
	Why      string // why there is no answer
	Fired    Set    // in the window. Empty without an answer.
	// Unanswered is what fired in the window of a run without an answer. It did fire, and that is
	// all it says: it is listed and never counted.
	Unanswered Set
	Later      Set // after the restart of the API server: listed, never counted
	// Pending is what was pending in the last reading before that restart: an alert that waits longer
	// than the window may still have fired. Listed, never counted. Without an answer it is all that
	// was seen, as Unanswered is.
	Pending Set
	// HeardLater says that a reading after that restart had data. LaterGap says that one had none, or
	// that there is a hole around the restart or between it and the end of the run. LaterWhy says
	// which. Only with the first and without the second may a reader take an alert that Later lacks
	// as one that did not fire.
	HeardLater, LaterGap bool
	LaterWhy             string
}

// end is when the run ended, which the readings cannot say themselves.
func hear(w Window, end int64, readings []record.Reading) Heard {
	sorted := slices.Clone(readings)
	slices.SortStableFunc(sorted, func(a, b record.Reading) int { return cmp.Compare(a.T, b.T) })
	heard := Heard{Fired: Set{}, Unanswered: Set{}, Later: Set{}}
	hole := holeAtRestart(w, sorted)
	heard.Why = cmp.Or(gap(w, sorted), hole)
	heard.Answered = heard.Why == ""
	heard.Pending = pendingBefore(w, sorted)
	heard.LaterWhy = cmp.Or(hole, laterGap(w, end, sorted))
	for _, r := range sorted {
		if r.T < w.From {
			continue
		}
		into := heard.Later
		switch {
		case r.T > w.To:
			why := noData(Window{Change: restart, From: w.To}, r)
			heard.HeardLater = heard.HeardLater || why == ""
			// laterGap stops at the end of the run. A later reading without data counts too.
			heard.LaterWhy = cmp.Or(heard.LaterWhy, why)
		case heard.Answered:
			into = heard.Fired
		default:
			into = heard.Unanswered
		}
		for _, a := range r.Alerts {
			if a.State == record.AlertFiring && a.Name != OwnAlert {
				into[Signal{Kind: AlertSignal, Name: a.Name}] = true
			}
		}
	}
	heard.LaterGap = heard.LaterWhy != ""
	return heard
}

// pendingBefore gives what was pending in the last reading of the window. The readings are sorted.
// With data false too: what was seen there is listed and not counted.
func pendingBefore(w Window, readings []record.Reading) Set {
	var last int64
	for _, r := range readings {
		if r.T >= w.From && r.T <= w.To {
			last = r.T
		}
	}
	pending := Set{}
	for _, r := range readings {
		if r.T != last {
			continue
		}
		for _, a := range r.Alerts {
			if a.State == record.AlertPending && a.Name != OwnAlert {
				pending[Signal{Kind: AlertSignal, Name: a.Name}] = true
			}
		}
	}
	return pending
}

func ownRule(r record.Reading) bool {
	return slices.ContainsFunc(r.Alerts, func(a record.Alert) bool {
		return a.Name == OwnAlert && a.State == record.AlertFiring
	})
}

// gap says why the readings, sorted by time, do not cover the window, or "" when they do.
func gap(w Window, readings []record.Reading) string {
	previous := w.From
	silent := func(t int64) bool { return t-previous > maxReadingGap.Microseconds() }
	for _, r := range readings {
		if r.T < w.From || r.T > w.To {
			continue
		}
		if why := noData(w, r); why != "" {
			return why
		}
		if silent(r.T) {
			break
		}
		previous = r.T
	}
	if silent(w.To) {
		return fmt.Sprintf("no reading for more than %s, from %s after the %s", maxReadingGap,
			since(w, previous), w.Change)
	}
	return ""
}

// holeAtRestart says why the readings, sorted by time, have a hole around the restart of the API
// server, where w ends, or "" when they have none. gap and laterGap each measure from the restart, so
// by themselves they would pass twice the silence there. An alert that fired in such a hole may have
// fired before the restart or after it, so neither time is covered. A side without any reading is
// theirs to name; without one after it, after is 0.
func holeAtRestart(w Window, readings []record.Reading) string {
	var before, after int64
	for _, r := range readings {
		switch {
		case r.T >= w.From && r.T <= w.To:
			before = r.T
		case r.T > w.To && after == 0:
			after = r.T
		}
	}
	if before == 0 || after-before <= maxReadingGap.Microseconds() {
		return ""
	}
	return fmt.Sprintf("no reading for more than %s around the %s: from %s before it to %s after it",
		maxReadingGap, restart, time.Duration(w.To-before)*time.Microsecond, since(Window{From: w.To}, after))
}

// noData says why a reading is no data, or "" when it is.
func noData(w Window, r record.Reading) string {
	switch {
	case !r.Data:
		return fmt.Sprintf("data is false %s after the %s", since(w, r.T), w.Change)
	case !ownRule(r):
		return fmt.Sprintf("our own rule is not firing %s after the %s", since(w, r.T), w.Change)
	}
	return ""
}

// laterGap is gap for the time from the restart of the API server, where w ends, to the end of the
// run.
func laterGap(w Window, end int64, readings []record.Reading) string {
	if end <= w.To {
		return "cluster.jsonl has no round after the " + restart
	}
	return gap(Window{Change: restart, From: w.To, To: end}, readings)
}

func since(w Window, t int64) time.Duration { return time.Duration(t-w.From) * time.Microsecond }
