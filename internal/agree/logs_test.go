package agree

import (
	"strings"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func TestLogsOfAnotherRestart(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		want string
		edit func(*folder)
	}{
		"log 1 ends before the restart": {"apiserver-1.log: it does not cover",
			func(f *folder) { f.log1 = klogAt(-60, "started") + klogAt(1240, "last") }},
		"log 1 starts after the delete": {"apiserver-1.log: it does not cover",
			func(f *folder) { f.log1 = klogAt(39.5, "started") + klogAt(1246, "stopping") }},
		"log 1 goes on after the restart": {"apiserver-1.log: it goes on after",
			func(f *folder) { f.log1 += klogAt(1252, "more") }},
		"log 2 begins before the restart": {"apiserver-2.log: it does not begin at the restart",
			func(f *folder) { f.log2 = klogAt(1240, "early") + f.log2 }},
		"log 2 begins after the restart": {"apiserver-2.log: it does not begin at the restart",
			func(f *folder) { f.log2 = klogAt(1252, "late") }},
		"log 2 begins before log 1 ends": {"apiserver-2.log: it does not begin at the restart",
			func(f *folder) { f.log2 = klogAt(1244, "early") }},
		"log 2 has no time": {"apiserver-2.log: no log line with a klog header",
			func(f *folder) { f.log2 = "text\n" }},
		"the logs swapped": {"apiserver-1.log: it goes on after",
			func(f *folder) { f.log1, f.log2 = f.log2+klogAt(1900, "on"), f.log1 }},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := good(fired.Break, "id1")
			c.edit(f)
			refused(t, f.write(t), c.want)
		})
	}
}

// shiftLog moves every time of the log of B.
func shiftLog(f *folder, by time.Duration) {
	for i, line := range f.logB.Lines {
		switch l := line.(type) {
		case record.Open:
			l.T += by.Microseconds()
			f.logB.Lines[i] = l
		case record.Message:
			l.TIn += by.Microseconds()
			if l.TOut != 0 {
				l.TOut += by.Microseconds()
			}
			f.logB.Lines[i] = l
		case record.Close:
			l.T += by.Microseconds()
			if l.Ending != nil {
				end := *l.Ending
				end.TIn += by.Microseconds()
				l.Ending = &end
			}
			f.logB.Lines[i] = l
		}
	}
}

// minus first saw the delete between the call and a few seconds after its answer.
func TestLogOfBOfAnotherDelete(t *testing.T) {
	t.Parallel()
	// The delete runs from second 39 to 40, and minus saw it at second 40.
	for by, refusedToo := range map[time.Duration]bool{
		-time.Second - time.Microsecond: true, -time.Second: false, 5 * time.Second: false,
		5*time.Second + time.Microsecond: true, 5 * time.Minute: true, time.Hour: true,
	} {
		f := good(fired.Clean, "id1")
		shiftLog(f, by)
		reasons := strings.Join(Judge(f.write(t)).Refusals, " ")
		if strings.Contains(reasons, "not of this delete") != refusedToo {
			t.Errorf("shifted by %s: %q", by, reasons)
		}
	}
}
