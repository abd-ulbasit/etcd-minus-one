package fired

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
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
	w, err := record.NewWriter(file, record.MinusFile, l.Run)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range l.Lines {
		if err := w.Add(line); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.End(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestGoodLogsAreRealFiles(t *testing.T) {
	for _, build := range good {
		write(t, build())
	}
}

// minus writes a line when it is done with a message, so streams and directions mix in the file
// in any order. The verdict must not depend on it.
func TestOrderOfLinesDoesNotMatter(t *testing.T) {
	seed := uint64(time.Now().UnixNano())
	t.Logf("seed %d", seed)
	random := rand.New(rand.NewPCG(seed, 0))
	for variant, build := range good {
		want, err := Check(build(), wants[variant])
		if err != nil {
			t.Fatal(err)
		}
		for range 500 {
			l := build()
			// The open lines go first: a stream is opened before anything else is written of it.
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
			got, err := Check(l, wants[variant])
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("%s, seed %d: %v\ngot  %+v\nwant %+v", variant, seed, err, got, want)
			}
		}
	}
}

// Whatever file is read, Check must not panic, and a break it accepts gave the change to nobody.
func FuzzCheck(f *testing.F) {
	for _, build := range good {
		f.Add(write(f, build()))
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
	})
}
