package cluster

import (
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// endName is the ConfigMap that our client makes after its last round. The logs of the API server and
// of minus must hold it, which shows that neither was cut off before the end of the run.
const endName = "end"

// EndWrite says which of these lines is that request, or -1. It is no request of the row, so the time
// of the last request must not be taken from it: no round follows it, and nothing could be judged.
//
// Only one line is left out: the first create of the ConfigMap end in the file that was sent after
// the last round had ended. Every answer of a round was in by then, so it can change none. The pairs
// after an outage are not looked at: a pair shows only Pods, and its time is never held against the
// last request. Any other late request counts, a second such create too.
func EndWrite(lines []record.ClusterLine) int {
	var over int64
	for _, line := range lines {
		if r, ok := line.(record.Round); ok {
			over = max(over, r.End)
		}
	}
	return slices.IndexFunc(lines, func(line record.ClusterLine) bool {
		q, ok := line.(record.Request)
		return ok && q.Op == record.OpCreate && q.Resource == record.ResourceConfigMaps &&
			q.Name == endName && q.Start > over
	})
}
