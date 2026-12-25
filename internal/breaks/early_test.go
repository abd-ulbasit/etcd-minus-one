package breaks

import (
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func earlyBreak(late time.Duration) *Break { return flagged(record.FlagEarlyProgress, "CREATE", late) }

func heldUntil(data []byte, at time.Time) Out { return Out{Bytes: data, At: at, Did: record.DidHeld} }

func overtook(data []byte, at time.Time) Out {
	return Out{Bytes: data, At: at, Did: record.DidOvertook}
}

func upToDate(t *testing.T, watch int64) []byte {
	return control(t, &pb.WatchResponse{Header: &pb.ResponseHeader{Revision: 9}, WatchId: watch})
}

func TestEarlyProgressLetsOnlyUpToDatePass(t *testing.T) {
	b := earlyBreak(0)
	s := b.NewStream()
	progress := upToDate(t, 7)
	// Nothing is held yet, so nothing is overtaken.
	gives(t, s, ms(0), progress, plain(0, progress, ms(0)))
	change, later := encode(t, created(ghost, 3)), encode(t, put(keep, 4))
	gives(t, s, ms(100), change, heldUntil(change, ms(2100)))
	gives(t, s, ms(200), later, plain(0, later, ms(2100)))
	gives(t, s, ms(300), progress, overtook(progress, ms(300)))
	all := upToDate(t, -1)
	gives(t, s, ms(400), all, overtook(all, ms(400)))
	// The word that a watch was made or ended is not "up to date".
	for i, r := range []*pb.WatchResponse{{WatchId: 8, Created: true}, {WatchId: 7, Canceled: true}} {
		word := control(t, r)
		gives(t, s, ms(500+i), word, plain(0, word, ms(2100)))
	}
	// Overtaking does not move the line that the others wait in.
	gives(t, s, ms(600), later, plain(0, later, ms(2100)))
	gives(t, s, ms(2100), progress, plain(0, progress, ms(2100)))
	gives(t, s, ms(2200), progress, plain(0, progress, ms(2200)))
}

func TestEarlyProgressHoldsEveryStreamUntilTheSameTime(t *testing.T) {
	b := earlyBreak(0)
	change, progress := encode(t, created(ghost, 3)), upToDate(t, 7)
	gives(t, b.NewStream(), ms(0), change, heldUntil(change, ms(2000)))
	quiet := b.NewStream()
	gives(t, quiet, ms(500), progress, plain(0, progress, ms(500)))
	gives(t, quiet, ms(1000), change, heldUntil(change, ms(2000)))
	gives(t, quiet, ms(1500), progress, overtook(progress, ms(1500)))
	// A watch opened after the change was released is free.
	free := b.NewStream()
	gives(t, free, ms(3000), change, plain(0, change, ms(3000)))
	gives(t, free, ms(3001), progress, plain(0, progress, ms(3001)))
}

func TestEarlyProgressTwinLetsNothingPass(t *testing.T) {
	s := earlyBreak(2 * time.Second).NewStream()
	change, progress := encode(t, created(ghost, 3)), upToDate(t, 7)
	gives(t, s, ms(0), change, heldUntil(change, ms(2000)))
	gives(t, s, ms(300), progress, plain(0, progress, ms(2000)))
}

// The break holds the change for as long as the twin of the row does.
func TestEarlyProgressHoldsTwoSeconds(t *testing.T) {
	f, err := ParseEarlyProgress("CREATE:"+ghost, 0)
	if err != nil {
		t.Fatal(err)
	}
	change := encode(t, created(ghost, 3))
	gives(t, New(f).NewStream(), ms(0), change, heldUntil(change, ms(2000)))
}

func TestTheRowFlagsReadTheirOwnType(t *testing.T) {
	for _, c := range []struct {
		parse     func(string, time.Duration) (Flag, error)
		name, typ string
		wrong     []string
	}{
		{ParseSwap, record.FlagSwapChange, "UPDATE", []string{"CREATE:k", "PUT:k", "DELETE:k"}},
		{ParseDouble, record.FlagDoubleChange, "CREATE", []string{"UPDATE:k", "PUT:k", "DELETE:k"}},
		{ParseEarlyProgress, record.FlagEarlyProgress, "CREATE", []string{"UPDATE:k", "PUT:k", "DELETE:k"}},
	} {
		got, err := c.parse(c.typ+":a:b", time.Second)
		if want := (Flag{Name: c.name, Type: c.typ, Key: "a:b", Late: time.Second}); err != nil || got != want {
			t.Errorf("%s: got %+v, %v", c.name, got, err)
		}
		for _, value := range append(c.wrong, "", c.typ, c.typ+":", ":k") {
			if _, err := c.parse(value, 0); err == nil {
				t.Errorf("%s: %q gave no error", c.name, value)
			}
		}
		if _, err := c.parse(c.typ+":k", -time.Second); err == nil {
			t.Errorf("%s: a negative delay gave no error", c.name)
		}
	}
}
