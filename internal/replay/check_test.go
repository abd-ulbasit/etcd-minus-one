package replay

import (
	"fmt"
	"maps"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// compare says whether every copy is what the model says after a step.
func (p *player) compare(s state) error {
	if len(p.copies) != len(s.Open) {
		return fmt.Errorf("%w: %d watches are open, the model has %v", errDiffers, len(p.copies), s.Open)
	}
	for _, key := range keys {
		copied := p.copies[key]
		if !slices.Contains(s.Open, key) {
			if copied != nil || s.At[key] != 0 || s.Copy[key] != 0 {
				return fmt.Errorf("%w: watch %s is not open", errDiffers, key)
			}
			continue
		}
		if copied == nil {
			return fmt.Errorf("%w: watch %s has no copy", errDiffers, key)
		}
		// copy 0 is the object as the story found it, if there was one. A copy of the DELETE is no
		// object.
		want := map[string]string{}
		if found, ok := p.initial[key]; ok {
			want[path(key)] = version(found)
		}
		if c := (change{key, s.Copy[key]}); c == p.plan.target && !p.plan.early {
			want = map[string]string{}
		} else if c.revision > 0 {
			want[path(key)] = version(p.revision(c.revision))
		}
		at := version(p.revision(s.At[key]))
		if copied.At() != at || !maps.Equal(copied.Copy(), want) {
			return fmt.Errorf("%w: watch %s is at %s with %v, the model says %s with %v",
				errDiffers, key, copied.At(), copied.Copy(), at, want)
		}
	}
	return nil
}

// wrong lists the watches whose copy is not what etcd had at the revision the copy is at. It asks
// the scripted etcd, not the model.
func (p *player) wrong() []string {
	var found []string
	for _, key := range keys {
		copied := p.copies[key]
		if copied == nil {
			continue
		}
		var at int64
		if _, err := fmt.Sscan(copied.At(), &at); err != nil {
			return []string{key + ": no revision"}
		}
		want := map[string]string{}
		if revision, exists := p.etcd.At(path(key), at); exists {
			want[path(key)] = version(revision)
		}
		if !maps.Equal(copied.Copy(), want) {
			found = append(found, key)
		}
	}
	return found
}

// flush takes what the model still has on the way, then writes once more and sends one more progress
// message. It has to be the next thing on every watch: a message the model does not have would come
// before it. The write gives it a revision that no earlier message has, so that a progress message
// left over from the story cannot pass for it.
func (p *player) flush(last state) error {
	for ; len(last.Stream) > 0; last.Stream = last.Stream[1:] {
		if err := p.receive(last); err != nil {
			return err
		}
		if m := last.Stream[0]; m.tag == "Created" {
			last.Ready = append(slices.Clone(last.Ready), m.key)
		}
	}
	if len(last.Open) == 0 {
		return nil
	}
	fresh := p.etcd.Write(record.EventPut, path(keys[0]))
	p.etcd.Progress()
	for _, key := range last.Open {
		if err := p.progressed(key, fresh); err != nil {
			return err
		}
	}
	return nil
}
