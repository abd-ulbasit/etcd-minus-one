package kinds

import (
	"encoding/json"
	"testing"
)

// What a reader accepts must read the same after it was written out again: a value that changes on
// the way would mean that the reader took something else than what is in the file.

func FuzzStore(f *testing.F) {
	fuzzReader(f, ReadStore, goodStore, `{"version":"\ud800","sha256":"`+sum+`","ended":"itself"}`)
}

func FuzzKill(f *testing.F) {
	fuzzReader(f, ReadKill, goodKill, `{"what":"database","start":1e3,"end":1,"started_before":"a","started_after":"a"}`)
}

func FuzzFiller(f *testing.F) {
	fuzzReader(f, ReadFiller, goodFiller, `{"n":9223372036854775808,"start":1,"end":2}`)
}

// fuzzReader gives one reader any bytes. It is generic because the three readers give three types.
func fuzzReader[T comparable](f *testing.F, read func([]byte) (T, error), seeds ...string) {
	for _, seed := range append(seeds, `{}`, `[1]`, `{`, `null`, ``) {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		got, err := read(data)
		if err != nil {
			return
		}
		written, err := json.Marshal(got)
		if err != nil {
			t.Fatalf("accepted %q, and cannot write it: %v", data, err)
		}
		again, err := read(written)
		if err != nil || again != got {
			t.Errorf("accepted %q as %+v, which reads back as %+v, %v", data, got, again, err)
		}
	})
}
