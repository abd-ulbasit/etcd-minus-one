package kinds

import (
	"strings"
	"testing"
)

const (
	sum        = "00c837f75f279a60e28a25647977bf507d7210ab14459f3d06517e14b0c2a7a2"
	goodStore  = `{"version":"kine version v0.18.0","sha256":"` + sum + `","ended":"asked"}`
	goodKill   = `{"what":"store","start":5,"end":9,"started_before":"a","started_after":"b"}`
	goodFiller = `{"n":7,"start":5,"end":9}`
)

// with returns text with one part of it replaced. A part that is not there would leave the case
// testing the good file, so it stops the test.
func with(t *testing.T, text, old, new string) string {
	t.Helper()
	if !strings.Contains(text, old) {
		t.Fatalf("%q is not in %q", old, text)
	}
	return strings.Replace(text, old, new, 1)
}

func TestReadsGoodFiles(t *testing.T) {
	store, err := ReadStore([]byte(goodStore))
	if want := (StoreFile{"kine version v0.18.0", sum, "asked"}); err != nil || store != want {
		t.Errorf("store.json: got %+v, %v", store, err)
	}
	for _, ended := range []string{"itself", "memory"} {
		store, err = ReadStore([]byte(with(t, goodStore, "asked", ended)))
		if err != nil || store.Ended != ended {
			t.Errorf("store.json ended %s: got %+v, %v", ended, store, err)
		}
	}
	kill, err := ReadKill([]byte(goodKill + "\n"))
	if want := (KillFile{"store", 5, 9, "a", "b"}); err != nil || kill != want {
		t.Errorf("kill.json: got %+v, %v", kill, err)
	}
	// The smallest times there are.
	kill, err = ReadKill([]byte(`{"what":"database","start":1,"end":2,"started_before":"a","started_after":"b"}`))
	if err != nil || kill.What != "database" {
		t.Errorf("kill.json of the database: got %+v, %v", kill, err)
	}
	filler, err := ReadFiller([]byte(goodFiller))
	if want := (FillerFile{7, 5, 9}); err != nil || filler != want {
		t.Errorf("filler.json: got %+v, %v", filler, err)
	}
	if _, err := ReadFiller([]byte(`{"n":1,"start":1,"end":2}`)); err != nil {
		t.Errorf("filler.json with the smallest values: %v", err)
	}
}

type refusal struct{ text, words string }

func refused(t *testing.T, file string, read func([]byte) error, cases []refusal) {
	t.Helper()
	for _, c := range cases {
		err := read([]byte(c.text))
		if err == nil || !strings.Contains(err.Error(), "reading "+file+": ") || !strings.Contains(err.Error(), c.words) {
			t.Errorf("%s: got %v, want %q", c.text, err, c.words)
		}
	}
}

func TestRefusesStoreFiles(t *testing.T) {
	g := goodStore
	refused(t, "store.json", func(b []byte) error { _, err := ReadStore(b); return err }, []refusal{
		{with(t, g, `"sha256":"`+sum+`",`, ""), `missing field "sha256"`},
		{with(t, g, `"version":"kine version v0.18.0",`, ""), `missing field "version"`},
		{with(t, g, `,"ended":"asked"`, ""), `missing field "ended"`},
		{with(t, g, `"asked"`, `"asked","row":1`), `unknown field "row"`},
		{with(t, g, `"ended"`, `"Ended"`), `unknown field "Ended"`},
		{with(t, g, `"asked"`, `"asked","ended":"itself"`), `field "ended" twice`},
		{with(t, g, `"asked"`, `null`), `field "ended" is null`},
		{with(t, g, `kine version v0.18.0`, ""), "no version"},
		{with(t, g, sum, sum[1:]), "is not a sha256"},
		{with(t, g, sum, sum+"0"), "is not a sha256"},
		{with(t, g, sum, "x"+sum[1:]), "is not a sha256"},
		{with(t, g, sum, strings.ToUpper(sum)), "is not a sha256"},
		{with(t, g, sum, ""), "is not a sha256"},
		{with(t, g, "asked", "killed"), `ended "killed"`},
		{with(t, g, `"asked"`, `1`), "cannot unmarshal"},
		{g + "{}", "something after the object"},
		{g[:len(g)-1], "unexpected end"},
		{`{"version":`, "unexpected end"},
		{`{"version"`, "unexpected"},
		{`[1]`, "not an object"},
		{``, "not an object"},
		{`{1:2}`, "invalid character"},
	})
}

func TestRefusesKillFiles(t *testing.T) {
	g := goodKill
	refused(t, "kill.json", func(b []byte) error { _, err := ReadKill(b); return err }, []refusal{
		{with(t, g, `"started_after":"b"`, `"started_after":"a"`), `the process that started at "a" was not killed`},
		{with(t, g, `"end":9`, `"end":4`), "the end 4 is not after the start 5"},
		{with(t, g, `"end":9`, `"end":5`), "the end 5 is not after the start 5"},
		{with(t, g, `"store"`, `"minus"`), `what "minus"`},
		{with(t, g, `"start":5`, `"start":0`), "the start 0 is not a time"},
		{with(t, g, `"start":5`, `"start":-1`), "the start -1 is not a time"},
		{with(t, g, `"start":5`, `"start":5.5`), "cannot unmarshal"},
		{with(t, g, `"started_before":"a"`, `"started_before":""`), "no start time of the process"},
		{with(t, g, `"started_after":"b"`, `"started_after":""`), "no start time of the process"},
		{with(t, g, `"end":9,`, ""), `missing field "end"`},
		{with(t, g, `"started_before"`, `"startedBefore"`), `unknown field "startedBefore"`},
		{with(t, g, `"end":9`, `"end":9,"seed":1`), `unknown field "seed"`},
	})
}

func TestRefusesFillerFiles(t *testing.T) {
	g := goodFiller
	refused(t, "filler.json", func(b []byte) error { _, err := ReadFiller(b); return err }, []refusal{
		{with(t, g, `"n":7`, `"n":0`), "n is 0"},
		{with(t, g, `"n":7`, `"n":-7`), "n is -7"},
		{with(t, g, `"n":7`, `"n":"7"`), "cannot unmarshal"},
		{with(t, g, `"n":7,`, ""), `missing field "n"`},
		{with(t, g, `"n":7`, `"n":7,"key":"gap-7"`), `unknown field "key"`},
		{with(t, g, `"end":9`, `"end":4`), "the end 4 is not after the start 5"},
		{with(t, g, `"end":9`, `"end":5`), "the end 5 is not after the start 5"},
		{with(t, g, `"start":5`, `"start":0`), "the start 0 is not a time"},
	})
}
