package replay

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const init0 = `{"action":"init","at":{"a":0,"b":0},"copy":{"a":0,"b":0},"sent":{"a":0,"b":0},` +
	`"happened":[],"log":[],"open":[],"ready":[],"stream":[]}`

// step is a state after an action, with what planOf reads.
func step(action, key string, sent int) state {
	return state{Action: action, K: key, Sent: map[string]int{key: sent}}
}

func TestRefusesAStoryOurFlagCannotPlay(t *testing.T) {
	for want, steps := range map[string][]state{
		"drops 2 changes":          {step("dropChange", "a", 1), step("dropChange", "a", 2)},
		"sends the dropped change": {step("dropChange", "a", 1), step("sendChange", "a", 1)},
		"0 dropChange steps":       {step("sendChange", "a", 1)},
	} {
		_, err := planOf(story{Main: "drop", States: append([]state{{Action: "init"}}, steps...)})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("planOf: %v, want %q", err, want)
		}
	}
	_, err := planOf(story{Main: "intact", States: []state{{Action: "init"}, {Action: "receive"}}})
	if err == nil || !strings.Contains(err.Error(), "sends no change") {
		t.Errorf("planOf of an intact story without a change: %v", err)
	}
}

func TestRefusesABadStoryFile(t *testing.T) {
	file := func(second string) string {
		return `{"main":"drop","seed":1,"states":[` + init0 + `,` + second + `]}`
	}
	next := strings.Replace(init0, `"init"`, `"receive"`, 1)
	for want, content := range map[string]string{
		`unknown action "vanish"`: file(strings.Replace(next, "receive", "vanish", 1)),
		`"copy" is missing`:       file(strings.Replace(next, `"copy":{"a":0,"b":0},`, "", 1)),
		`"k" is missing`:          file(strings.Replace(next, "receive", "sendChange", 1)),
		`want only`:               file(strings.Replace(next, `"log":[]`, `"log":[],"k":"a"`, 1)),
		`want the keys`:           file(strings.Replace(next, `"at":{"a":0,"b":0}`, `"at":{"a":0}`, 1)),
		`unknown message "Gone"`:  file(strings.Replace(next, `"stream":[]`, `"stream":[{"tag":"Gone","value":1}]`, 1)),
		`"revision" is missing`:   file(strings.Replace(next, `"stream":[]`, `"stream":[{"tag":"Change","value":{"key":"a"}}]`, 1)),
		`"seed" is missing`:       strings.Replace(file(next), `"seed":1,`, "", 1),
		`want one of`:             strings.Replace(file(next), `"drop"`, `"unsynced"`, 1),
		`sent is`:                 file(strings.Replace(next, `"sent":{"a":0,"b":0}`, `"sent":{"a":1,"b":0}`, 1)),
		`at least one step`:       `{"main":"drop","seed":1,"states":[` + init0 + `]}`,
	} {
		path := filepath.Join(t.TempDir(), "story.json")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := readStory(path); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("reading %s: %v, want %q", content, err, want)
		}
	}
}

func TestRefusesAFolderWithoutStories(t *testing.T) {
	if _, err := readStories(t.TempDir()); err == nil || !strings.Contains(err.Error(), "want all of") {
		t.Errorf("reading an empty folder: %v", err)
	}
}

// A file the fuzzer makes must be read or refused, never crash the reader or the planner.
func FuzzReadStory(f *testing.F) {
	paths, err := filepath.Glob(stories + "/*.json")
	if err != nil || len(paths) == 0 {
		f.Fatalf("no stories to start from: %v", err)
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		path := filepath.Join(t.TempDir(), "story.json")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		if s, err := readStory(path); err == nil {
			_, _ = planOf(s)
		}
	})
}

// Taking one line out of a saved story, or changing one "sent", must not leave a story that is read.
func TestRefusesAStoryWhoseStatesDoNotFollow(t *testing.T) {
	without := func(i int) func([]state) []state {
		return func(s []state) []state { return slices.Delete(s, i, i+1) }
	}
	for _, c := range []struct {
		story string
		edit  func([]state) []state
		want  string
	}{
		{"drop-30.json", without(8), "sent is"},
		{"drop-30.json", without(12), "sent is"},
		// Not step 11: the reconnect right after it undoes it, so without it nothing that the replay
		// reads is different.
		{"intact-3.json", without(13), "sent is"},
		{"intact-12.json", without(15), "sent is"},
		{"intact-3.json", without(1), "the log is"},
		{"intact-3.json", func(s []state) []state { s[11].Sent["a"] = 2; return s }, "sent is"},
	} {
		s, err := readStory(stories + "/" + c.story)
		if err != nil {
			t.Fatal(err)
		}
		if err := follows(c.edit(s.States)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s, edited: %v, want %q", c.story, err, c.want)
		}
	}
}
