package fired

import (
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// write puts a log on disk as minus would, so that no test log holds a line minus could not write.
func write(t testing.TB, l record.Log) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "minus.jsonl")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := writeTo(file, l); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// writeTo fails where the writer of minus refuses a line of the log.
func writeTo(out io.Writer, l record.Log) error {
	w, err := record.NewWriter(out, record.MinusFile, l.Run)
	if err != nil {
		return err
	}
	for _, line := range l.Lines {
		if err := w.Add(line); err != nil {
			return err
		}
	}
	return w.End()
}

func TestGoodLogsAreRealFiles(t *testing.T) {
	for _, variants := range goodRows {
		for _, build := range variants {
			write(t, build())
		}
	}
}

// minus writes a line when it is done with a message, so streams and directions mix in the file
// in any order. The verdict must not depend on it.
func TestOrderOfLinesDoesNotMatter(t *testing.T) {
	seed := uint64(time.Now().UnixNano())
	t.Logf("seed %d", seed)
	random := rand.New(rand.NewPCG(seed, 0))
	for number, variants := range goodRows {
		for variant, build := range variants {
			want, err := CheckRow(build(), row(number), variant)
			if err != nil {
				t.Fatal(err)
			}
			for range 500 {
				l := shuffled(build(), random)
				got, err := CheckRow(l, row(number), variant)
				if err != nil || !reflect.DeepEqual(got, want) {
					t.Fatalf("row %d, %s, seed %d: %v\ngot  %+v\nwant %+v", number, variant, seed, err, got, want)
				}
			}
		}
	}
}

// shuffled mixes the lines. The open lines go first: a stream is opened before anything else
// is written of it.
func shuffled(l record.Log, random *rand.Rand) record.Log {
	var opens, rest []record.LogLine
	for _, line := range l.Lines {
		if _, ok := line.(record.Open); ok {
			opens = append(opens, line)
		} else {
			rest = append(rest, line)
		}
	}
	random.Shuffle(len(rest), func(i, j int) { rest[i], rest[j] = rest[j], rest[i] })
	l.Lines = append(opens, rest...)
	return l
}

// Whatever file is read, Check and CheckRow must not panic. A break that Check accepts gave the
// change to nobody, one of rows 2 to 4 is about a change that did arrive, and what is accepted of
// rows 5 to 9 has the property that checkAccepted asks of it.
func FuzzCheck(f *testing.F) {
	for _, l := range nearMisses() {
		f.Add(write(f, l))
	}
	for _, variants := range goodRows {
		for _, build := range variants {
			f.Add(write(f, build()))
		}
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		path := filepath.Join(t.TempDir(), "minus.jsonl")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		l, err := record.ReadLog(path)
		if err != nil {
			return
		}
		for _, want := range wants {
			report, err := Check(l, want)
			if err == nil && want.Variant == Break && len(report.Got) != 0 {
				t.Errorf("accepted a break that was delivered: %+v", report)
			}
		}
		// A break of rows 2 to 4 is about a change that did arrive.
		for number := 2; number <= 4; number++ {
			report, err := CheckRow(l, row(number), Break)
			if err == nil && len(report.Got) == 0 {
				t.Errorf("accepted a break of row %d that no watch got: %+v", number, report)
			}
		}
		for number := 5; number <= 9; number++ {
			for _, variant := range []Variant{Break, Twin, Clean} {
				if report, err := CheckRow(l, row(number), variant); err == nil {
					checkAccepted(t, l, number, variant, report)
				}
			}
		}
	})
}

// nearMisses are logs that one rule each refuses. As seeds they make the fuzz test fail, without
// any fuzzing, if that rule is gone and checkAccepted asks for what the rule gives.
func nearMisses() []record.Log {
	edited := func(build func() record.Log, e edit) record.Log {
		l := build()
		e(&l)
		return l
	}
	held := did(1, 2, record.DidHeld)
	// A second altered get on a higher stream: the first marked message is still the one of the
	// good break, so only the rule that one is marked refuses these.
	second := rpc(9, get, 8, read(keep), shows(5, 2))
	theCall(second, record.DirRequest, func(m record.Message) record.Message {
		return altered(m, func(r *record.CallRequest) { r.Asked = 4 })
	})
	twoMarks := add(second...)
	return []record.Log{
		edited(lostBreak, add(answer(2, 3, 2.6, 7, created))),
		edited(conditionalBreak, twoMarks),
		edited(staleBreak, twoMarks),
		edited(restoreTwin, held),
		edited(refusedBreak, held),
		edited(lostClean, held),
	}
}

// checkAccepted asks of an accepted log of rows 5 to 9 what must hold of it. It reads the lines
// itself, so that it shares no code with the check.
func checkAccepted(t *testing.T, l record.Log, number int, variant Variant, report Report) {
	var marks []string
	own, delivered := 0, false
	for _, line := range l.Lines {
		switch each := line.(type) {
		case record.Open:
			if each.For != 0 {
				own++
			}
		case record.Message:
			if each.Did != record.DidNothing {
				marks = append(marks, each.Did)
			}
			if each.WatchResponse != nil {
				for _, e := range each.EventsOut {
					delivered = delivered || e.Revision == report.Revision
				}
			}
		}
	}
	var broken bool
	switch {
	case variant == Clean || number == 7 || number == 8:
		broken = len(marks) != 0
	case number == 6 && variant == Break:
		broken = delivered || own != 1
	case variant == Break: // rows 5 and 9
		broken = !slices.Equal(marks, []string{record.DidAltered})
	default: // the twins of rows 5, 6 and 9
		broken = !slices.Equal(marks, []string{record.DidHeld})
	}
	if broken {
		t.Errorf("accepted a %s of row %d with marks %q, %d calls of minus, create sent: %t",
			variant, number, marks, own, delivered)
	}
}
