package observe

import (
	"net/http"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// The second patch of row 5 is sent half a second after the first, whether or not that one has come
// back. Here the first is answered only once the second has arrived, so a client that waits for it
// gets no answer at all.
func TestBothPatchesOfRowFiveAreUnderWayAtOnce(t *testing.T) {
	// Long, so that a machine that pauses between the two sends does not look like a client that did
	// not wait.
	const gap = 2 * time.Second
	arrived := make(chan struct{})
	_, o, err := playRow(t, 5, "break", func(c *cluster) {
		c.plays.Gap = gap
		c.fault = func(what string, before int, _ http.ResponseWriter, r *http.Request) bool {
			switch {
			case what == "PATCH ghost" && before == 0:
				select {
				case <-arrived:
				case <-r.Context().Done():
				}
			case what == "PATCH ghost" && before == 1:
				close(arrived)
			}
			return false
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	var patches []record.Write
	for _, w := range o.Writes() {
		if w.Name == Ghost && w.Op == record.OpUpdate {
			patches = append(patches, w)
		}
	}
	if len(patches) != 2 {
		t.Fatalf("patches %+v", patches)
	}
	a, b := patches[0], patches[1]
	if a.Mark == "w3" {
		a, b = b, a
	}
	if a.Mark != "w2" || b.Mark != "w3" || b.Start >= a.End {
		t.Errorf("the patches are %+v and %+v, want both in flight at once", a, b)
	}
	if d := time.Duration(b.Start-a.Start) * time.Microsecond; d < gap {
		t.Errorf("the second was sent %s after the first, want %s or more", d, gap)
	}
}
