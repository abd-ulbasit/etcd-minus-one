package cluster

import (
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// EndName is the ConfigMap that our client makes after its last round. The logs of the API server and
// of minus must hold it, which shows that neither was cut off before the end of the run.
const EndName = "end"

// EndWrite says which of these lines is that request, or -1. It is no request of the row, so the time
// of the last request must not be taken from it: no round follows it, and nothing could be judged.
//
// Only one line is left out: the create of the ConfigMap end that was sent first after the last round
// had ended, wherever its line is. Every answer of a round was in by then, so it can change none. The
// pairs after an outage are not looked at: a pair shows only Pods, and its time is never held against
// the last request. Any other late request counts, a second such create too.
func EndWrite(lines []record.ClusterLine) int {
	var over int64
	for _, line := range lines {
		if r, ok := line.(record.Round); ok {
			over = max(over, r.End)
		}
	}
	first := -1
	for i, line := range lines {
		q, ok := line.(record.Request)
		if ok && q.Op == record.OpCreate && q.Resource == record.ResourceConfigMaps && q.Name == EndName &&
			q.Start > over && (first < 0 || q.Start < lines[first].(record.Request).Start) {
			first = i
		}
	}
	return first
}
