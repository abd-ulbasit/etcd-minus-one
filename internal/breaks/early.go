package breaks

import (
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// earlyHold is how long -early-progress keeps the change back: as long as the twins do
// (docs/milestones/2.md), so that break and twin differ only in what passes.
const earlyHold = 2 * time.Second

// ParseEarlyProgress reads the value of -early-progress, CREATE:KEY.
func ParseEarlyProgress(value string, late time.Duration) (Flag, error) {
	return parseAs(record.FlagEarlyProgress, "CREATE", value, late)
}

// early holds the picked change and what is behind it, and lets "up to date" pass. A response
// without events says that, unless it says that a watch was created or cancelled.
func (s *Stream) early(now time.Time, response []byte, decoded *pb.WatchResponse, hasChange bool) Out {
	upToDate := len(decoded.Events) == 0 && !decoded.Created && !decoded.Canceled
	// Only a held change makes the line wait. s.last stays, so the others still wait in it.
	if upToDate && s.last.After(now) {
		return Out{Bytes: response, At: now, Did: record.DidOvertook}
	}
	return s.hold(now, response, earlyHold, hasChange)
}
