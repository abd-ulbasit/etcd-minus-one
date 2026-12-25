package breaks

import (
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func doubled(data []byte, at time.Time) Out { return Out{Bytes: data, At: at, Did: record.DidDoubled} }

func TestDoublePutsTheCreateTwiceAndCopiesEveryByte(t *testing.T) {
	b := flagged(record.FlagDoubleChange, "CREATE", 0)
	s := b.NewStream()
	in := encode(t, put(keep, 2), created(ghost, 3), put(keep, 4))
	want := encode(t, put(keep, 2), created(ghost, 3), created(ghost, 3), put(keep, 4))
	gives(t, s, ms(0), in, doubled(want, ms(0)))
	// The update of the key is another change.
	later := encode(t, updated(ghost, 5))
	gives(t, s, ms(1), later, plain(0, later, ms(1)))
	// Another stream, and a watch that comes back later, get it twice too.
	alone, twice := encode(t, created(ghost, 3)), encode(t, created(ghost, 3), created(ghost, 3))
	hour := t0.Add(time.Hour)
	gives(t, b.NewStream(), hour, alone, doubled(twice, hour))
}

// An update seen first is not the create, and is left alone.
func TestDoublePicksTheCreateNotTheUpdate(t *testing.T) {
	s := flagged(record.FlagDoubleChange, "CREATE", 0).NewStream()
	in := encode(t, updated(ghost, 3))
	gives(t, s, ms(0), in, plain(0, in, ms(0)))
	gives(t, s, ms(1), encode(t, created(ghost, 7)),
		doubled(encode(t, created(ghost, 7), created(ghost, 7)), ms(1)))
}

func TestDoubleTwinSendsItOnce(t *testing.T) {
	s := flagged(record.FlagDoubleChange, "CREATE", 2*time.Second).NewStream()
	in := encode(t, created(ghost, 3))
	gives(t, s, ms(0), in, Out{Bytes: in, At: ms(2000), Did: record.DidHeld})
}
