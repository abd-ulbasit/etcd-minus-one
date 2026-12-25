package replay

import (
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

const (
	stories = "../../specs/stories"
	noFlag  = time.Duration(-1)
	hide    = time.Duration(0)
	// The twin's delay in row 1. It is long, so that what a story sends after a held change is
	// sent while it is still held.
	twin = 2 * time.Second
)

// replay plays every step of a story and checks it. late < 0 means no flag, 0 hides the change and
// more than 0 is the twin.
func replay(t *testing.T, s story, late time.Duration) error {
	t.Helper()
	pl, err := planOf(s)
	if err != nil {
		return err
	}
	p, err := newPlayer(t, pl, late)
	if err != nil {
		return err
	}
	return p.play(s, late)
}

// play is replay on a player that the caller keeps, to read minus's log afterwards.
func (p *player) play(s story, late time.Duration) error {
	bothOpened := false
	for i := 1; i < len(s.States); i++ {
		err := p.step(s.States[i-1], s.States[i])
		if err == nil {
			err = p.compare(s.States[i])
		}
		if err == nil && s.Main == "intact" {
			if wrong := p.wrong(); len(wrong) != 0 {
				err = fmt.Errorf("%w: intact, but the copies of %v are wrong", errDiffers, wrong)
			}
		}
		if err != nil {
			return fmt.Errorf("%s, step %d (%s): %w", s.name, i, s.States[i].Action, err)
		}
		bothOpened = bothOpened || len(s.States[i].Open) == len(keys)
		p.played++
	}
	// No story can make this fail. It guards the loop itself: with a wrong bound, steps would be
	// left out and the rest could still agree.
	if p.played != len(s.States)-1 || p.played == 0 {
		return fmt.Errorf("%s: %d of %d steps were played", s.name, p.played, len(s.States)-1)
	}
	if s.Main != "intact" && len(p.wrong()) == 0 {
		return fmt.Errorf("%w: %s: the story of a break, but no copy is wrong at its end", errDiffers, s.name)
	}
	if err := p.flush(s.States[len(s.States)-1]); err != nil {
		return fmt.Errorf("%s, after the last step: %w", s.name, err)
	}
	if err := p.checkLog(late, bothOpened); err != nil {
		return fmt.Errorf("%s: %w", s.name, err)
	}
	return nil
}

// each runs a test for every saved story of one kind, side by side. It fails when every story was
// skipped: then nothing was judged, and that must not look like a pass.
func each(t *testing.T, main string, test func(t *testing.T, s story)) {
	t.Helper()
	all, err := readStories(stories)
	if err != nil {
		t.Fatal(err)
	}
	all = slices.DeleteFunc(all, func(s story) bool { return s.Main != main })
	var skipped atomic.Int32
	t.Cleanup(func() { // after the last story
		if int(skipped.Load()) == len(all) {
			t.Errorf("all %d %s stories were skipped: this run says nothing about them", len(all), main)
		}
	})
	for _, s := range all {
		t.Run(s.name, func(t *testing.T) {
			t.Parallel()
			defer func() {
				if t.Skipped() {
					skipped.Add(1)
				}
			}()
			test(t, s)
		})
	}
}

func agrees(late time.Duration) func(*testing.T, story) {
	return func(t *testing.T, s story) {
		err := replay(t, s, late)
		if errors.Is(err, errTooSlow) {
			t.Skip("not tested:", err)
		}
		if err != nil {
			t.Error(err)
		}
	}
}

func TestDropStoriesGoWrongAsTheModelSays(t *testing.T) { each(t, "drop", agrees(hide)) }

func TestIntactStoriesStayRight(t *testing.T) { each(t, "intact", agrees(noFlag)) }

func TestIntactStoriesStayRightWithTheTwin(t *testing.T) { each(t, "intact", agrees(twin)) }

// The overtake tests run side by side with the others: -early-progress holds its change for two
// seconds, so each of these stories takes at least that long.
func TestOvertakeStoriesGoWrongAsTheModelSays(t *testing.T) {
	t.Parallel()
	each(t, "overtake", agrees(hide))
}

// The twin holds the same change as long, but nothing passes it.
func TestOvertakeStoriesFailWithTheTwin(t *testing.T) {
	t.Parallel()
	each(t, "overtake", func(t *testing.T, s story) {
		err := replay(t, s, twin)
		if !errors.Is(err, errDiffers) {
			t.Errorf("replayed with the twin: %v, want the client and the model to differ", err)
		}
		t.Log(err)
	})
}

// Without the flag nothing is dropped, so the client gets the change the model says it never gets.
func TestDropStoriesFailWithoutTheFlag(t *testing.T) {
	each(t, "drop", func(t *testing.T, s story) {
		err := replay(t, s, noFlag)
		if !errors.Is(err, errDiffers) {
			t.Errorf("replayed without the flag: %v, want the client and the model to differ", err)
		}
		t.Log(err)
	})
}

// No saved story sends progress while a change is held, so none would see it overtake. This one is
// written by hand, by the rules of watch.qnt, and is not the model checker's.
func TestProgressWaitsBehindAHeldChange(t *testing.T) {
	t.Parallel()
	s, err := readStory("testdata/progress-behind-held.json")
	if err != nil {
		t.Fatal(err)
	}
	pl, err := planOf(s)
	if err != nil {
		t.Fatal(err)
	}
	// Longer than the twin's delay: the progress message has to reach minus while the change is
	// still held, or nothing could overtake and the test would say nothing.
	const held = 5 * time.Second
	p, err := newPlayer(t, pl, held)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.play(s, held); err != nil {
		t.Fatal(err)
	}
	met, err := p.progressMetHeld()
	if err != nil {
		t.Fatal(err)
	}
	if !met {
		t.Skip("not tested: the machine paused, and the change had left before the progress message came")
	}
}
