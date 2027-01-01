package situation

import (
	"slices"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// written says that the event or the call is a write, or a line of one.
func written(w *world, stream int) bool {
	return slices.ContainsFunc(w.Log.Messages(), func(m record.Message) bool {
		return m.Stream == stream && m.Dir == record.DirRequest && m.CallIn != nil && m.CallIn.Op != record.CallRange &&
			m.CallIn.Key != keyOf(object{"leases", "node"})
	})
}

// A write that one of the two logs lacks is noticed, whichever it is.
func TestEveryMissingWriteIsNoticed(t *testing.T) {
	for number, good := range goodRows {
		for _, variant := range variants {
			full, report := good(variant)
			for i, e := range full.Audit {
				if e.Verb == verbWatch {
					continue
				}
				w, _ := good(variant)
				w.Audit = slices.Delete(w.Audit, i, i+1)
				if _, err := Check(w.Files, rowOf(number), variant, report); err == nil {
					t.Errorf("row %d, %s: accepted without the %s of %s %s", number, variant, e.Verb, e.Resource, e.Name)
				}
			}
			for i, line := range full.Log.Lines {
				m, ok := line.(record.Message)
				// A write that etcd refused is no write.
				if !ok || !written(full, m.Stream) || m.Dir != record.DirResponse || !m.CallIn.Accepted {
					continue
				}
				w, _ := good(variant)
				w.Log.Lines = slices.Delete(w.Log.Lines, i, i+1)
				if _, err := Check(w.Files, rowOf(number), variant, report); err == nil {
					t.Errorf("row %d, %s: accepted without the answer of stream %d", number, variant, m.Stream)
				}
			}
		}
	}
}

// Whatever is taken out of or twice in the files, Check does not panic, and a refused run has no list.
func FuzzCheck(f *testing.F) {
	f.Add(uint8(0), uint8(0), uint16(3), uint16(5), false)
	f.Add(uint8(2), uint8(1), uint16(9), uint16(1), true)
	f.Add(uint8(3), uint8(2), uint16(0), uint16(0), true)
	f.Fuzz(func(t *testing.T, row, variant uint8, audit, line uint16, twice bool) {
		number := []int{1, 4, 5, 7}[int(row)%4]
		v := variants[int(variant)%3]
		w, report := goodRows[number](v)
		i, j := int(audit)%len(w.Audit), int(line)%len(w.Log.Lines)
		if twice {
			w.Audit = append(w.Audit, w.Audit[i])
			w.Log.Lines = append(w.Log.Lines, w.Log.Lines[j])
		} else {
			w.Audit = slices.Delete(w.Audit, i, i+1)
			w.Log.Lines = slices.Delete(w.Log.Lines, j, j+1)
		}
		list, err := Check(w.Files, rowOf(number), v, report)
		if err != nil && list != nil {
			t.Errorf("refused with %v and a list of %d", err, len(list))
		}
	})
}
