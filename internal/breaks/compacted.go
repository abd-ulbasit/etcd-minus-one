package breaks

import (
	"fmt"
	"strings"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"google.golang.org/protobuf/proto"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const methodRangeStream = "/etcdserverpb.KV/RangeStream"

// ParseAnswerCompacted reads the value of -answer-compacted, a prefix of keys.
func ParseAnswerCompacted(value string, late time.Duration) (Flag, error) {
	// Our keys start with a slash. Without this a TYPE:KEY given here by mistake would match nothing.
	if !strings.HasPrefix(value, "/") {
		return Flag{}, fmt.Errorf("reading the value %q of %s: want a prefix of keys, starting with /",
			value, record.FlagAnswerCompacted)
	}
	return withDelay(Flag{Name: record.FlagAnswerCompacted, Key: value}, late)
}

// answerCompacted acts every time etcd refuses a read under the prefix because its history is
// gone. The break asks the same again without the revision. The twin holds the refusal.
func (b *Break) answerCompacted(method string) Call {
	if method != methodRange && method != methodRangeStream {
		return Call{}
	}
	var asked []byte // the request of this call, if it reads under the prefix. Guarded by b.mu.
	return Call{
		Request: func(_ time.Time, request []byte) (Verdict, error) {
			var read pb.RangeRequest
			if err := proto.Unmarshal(request, &read); err != nil {
				return Verdict{}, fmt.Errorf("decoding a Range request of %d bytes: %w", len(request), err)
			}
			b.mu.Lock()
			defer b.mu.Unlock()
			if strings.HasPrefix(string(read.Key), b.flag.Key) {
				asked = request
			}
			return Verdict{}, nil
		},
		Answer: func(now time.Time, _ []byte, refused error) (Verdict, error) {
			b.mu.Lock()
			defer b.mu.Unlock()
			// The status alone would also match a revision that is still to come.
			if asked == nil || !Compacted(refused) {
				return Verdict{}, nil
			}
			if b.flag.Late > 0 {
				return Verdict{Until: now.Add(b.flag.Late)}, nil
			}
			newest, err := without(asked, revisionField)
			if err != nil {
				return Verdict{}, fmt.Errorf("removing the revision of a read under %s: %w", b.flag.Key, err)
			}
			return Verdict{Instead: &Ask{Method: method, Request: newest}}, nil
		},
	}
}
