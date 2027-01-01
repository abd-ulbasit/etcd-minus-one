// Package replay plays the model's saved stories, step by step, through the scripted etcd, the real
// minus, etcd's own client and package follow, and compares the client with the model after every step.
//
// It exists to tie the model to the code: a story the model says goes wrong must go wrong with the
// real programs, and a story it says is fine must be fine. It holds tests only.
//
// If it were wrong, the model and the code could disagree unseen: by skipping a step, by reading a
// story loosely, or by comparing the client with something it built itself.
package replay

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// keys are the model's KEYS. Each is also the name of the watch that follows it.
var keys = []string{"a", "b"}

// args are the arguments each action of watch.qnt takes, as specs/stories.sh writes them.
var args = map[string][]string{
	"init": nil, "write": {"k"}, "openWatch": {"k", "r"}, "sendChange": {"k"}, "dropChange": {"k"},
	"sendProgress": nil, "receive": nil, "reconnect": nil,
}

type story struct {
	name   string
	Main   string  `json:"main"`
	Seed   int     `json:"seed"`
	States []state `json:"states"`
}

// state is one state of the model: the action that led to it, and then watch.qnt's variables.
type state struct {
	Action   string         `json:"action"`
	K        string         `json:"k"`
	R        int64          `json:"r"`
	At       map[string]int `json:"at"`
	Copy     map[string]int `json:"copy"`
	Sent     map[string]int `json:"sent"`
	Happened []string       `json:"happened"`
	Log      []string       `json:"log"`
	Open     []string       `json:"open"`
	Ready    []string       `json:"ready"`
	Stream   []message      `json:"stream"`
}

// message is one of the model's messages on the way. Only the fields of its tag are set.
type message struct {
	tag      string
	key      string // Created and Change
	revision int    // Change and Progress
}

// exactly says whether a JSON object has these fields and no other, none of them null.
func exactly(data []byte, names ...string) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	for _, name := range names {
		if v, ok := fields[name]; !ok || string(v) == "null" {
			return fmt.Errorf("the field %q is missing", name)
		}
	}
	if len(fields) != len(names) {
		return fmt.Errorf("%d fields, want only %v", len(fields), names)
	}
	return nil
}

func (s *state) UnmarshalJSON(data []byte) error {
	var head struct{ Action string }
	if err := json.Unmarshal(data, &head); err != nil {
		return err
	}
	more, known := args[head.Action]
	if !known {
		return fmt.Errorf("unknown action %q", head.Action)
	}
	names := []string{"action", "at", "copy", "sent", "happened", "log", "open", "ready", "stream"}
	if err := exactly(data, append(names, more...)...); err != nil {
		return fmt.Errorf("a state after %q: %w", head.Action, err)
	}
	type plain state
	if err := json.Unmarshal(data, (*plain)(s)); err != nil {
		return err
	}
	for _, m := range []map[string]int{s.At, s.Copy, s.Sent} {
		for _, k := range keys {
			if _, ok := m[k]; !ok || len(m) != len(keys) {
				return fmt.Errorf("a state after %q: at, copy and sent want the keys %v", s.Action, keys)
			}
		}
	}
	return nil
}

func (m *message) UnmarshalJSON(data []byte) error {
	var raw struct {
		Tag   string
		Value json.RawMessage
	}
	if err := exactly(data, "tag", "value"); err != nil {
		return fmt.Errorf("a message: %w", err)
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	m.tag = raw.Tag
	switch raw.Tag {
	case "Created":
		return json.Unmarshal(raw.Value, &m.key)
	case "Progress":
		return json.Unmarshal(raw.Value, &m.revision)
	case "Change":
		var change struct {
			Key      string
			Revision int
		}
		if err := exactly(raw.Value, "key", "revision"); err != nil {
			return fmt.Errorf("a change: %w", err)
		}
		err := json.Unmarshal(raw.Value, &change)
		m.key, m.revision = change.Key, change.Revision
		return err
	}
	return fmt.Errorf("unknown message %q", raw.Tag)
}

func readStory(path string) (story, error) {
	s := story{name: filepath.Base(path)}
	data, err := os.ReadFile(path)
	if err != nil {
		return s, err
	}
	if err = exactly(data, "main", "seed", "states"); err == nil {
		err = json.Unmarshal(data, &s)
	}
	if err == nil && !slices.Contains(kindsOfStory, s.Main) {
		err = fmt.Errorf("main is %q, want one of %v", s.Main, kindsOfStory)
	}
	if err == nil && (len(s.States) < 2 || s.States[0].Action != "init") {
		err = fmt.Errorf("want init and at least one step")
	}
	if err == nil {
		err = follows(s.States)
	}
	if err != nil {
		return s, fmt.Errorf("reading the story %s: %w", s.name, err)
	}
	return s, nil
}

// kindsOfStory are the modules of watch.qnt that specs/stories.sh saves stories of.
var kindsOfStory = []string{"drop", "intact", "overtake"}

// readStories reads every story of a folder. Every kind must be there: a replay of nothing passes.
func readStories(dir string) ([]story, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	var stories []story
	kinds := map[string]int{}
	for _, path := range paths {
		s, err := readStory(path)
		if err != nil {
			return nil, err
		}
		stories = append(stories, s)
		kinds[s.Main]++
	}
	for _, kind := range kindsOfStory {
		if kinds[kind] == 0 {
			return nil, fmt.Errorf("reading the stories in %s: %v by kind, want all of %v", dir, kinds, kindsOfStory)
		}
	}
	return stories, nil
}
