package agree

// What package clusterverdict asks of the nine runs of a cluster too. It is here so that each of
// these rules is written once.

import (
	"strings"
	"time"
)

// PerVariant is how many runs of each variant a row has.
const PerVariant = runsPerVariant

// KnownCommit says that a program was built from a known commit without changes. Package record
// refuses an empty commit already, so no test of a folder reaches that part. It stays, for whoever
// asks about a commit that no record file held.
func KnownCommit(commit string) bool {
	return commit != "unknown" && commit != "" && !strings.HasSuffix(commit, "-modified")
}

// FiveMinutesApart looks at the Compact calls from from to to. found says that two in a row are
// about 5 minutes apart, and between is how many there are. times must be in order.
func FiveMinutesApart(times []int64, from, to int64) (between int, found bool) {
	var last int64
	for _, t := range times {
		if t < from || t > to {
			continue
		}
		if gap := time.Duration(t-last) * time.Microsecond; between > 0 && gap >= cleanupLow && gap <= cleanupHigh {
			found = true
		}
		last = t
		between++
	}
	return between, found
}
