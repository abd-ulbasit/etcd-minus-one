package observe

import (
	"fmt"
	"slices"
)

// The variants of a run. Only the row that stops etcd does something else in each.
const (
	variantBreak = "break"
	variantTwin  = "twin"
	variantClean = "clean"
)

// Work says which row a run B does, and the commands it needs for that.
type Work struct {
	Row     int    // 1 to 9, and 0 is row 1
	Variant string // break, twin or clean. Row 7 needs it, the others do the same in all three
	// RestartCommand restarts the API server and returns when it is ready. Run by sh.
	RestartCommand string
	// EtcdCommand is lab/etcd.sh as sh reads it, without its argument. Only the break and the twin
	// of row 7 stop etcd.
	EtcdCommand string
}

func (w Work) row() int {
	if w.Row == 0 {
		return 1
	}
	return w.Row
}

// Check refuses work that could not give the run it says. It is asked before anything is written or
// sent: a row 7 without its stops would otherwise look like a row that survived them.
func (w Work) Check() error {
	p, known := plans[w.row()]
	stops := p.stopsEtcd && (w.Variant == variantBreak || w.Variant == variantTwin)
	switch {
	case !known:
		return fmt.Errorf("there is no row %d", w.Row)
	case !slices.Contains([]string{"", variantBreak, variantTwin, variantClean}, w.Variant):
		return fmt.Errorf("variant %q: want %s, %s or %s", w.Variant, variantBreak, variantTwin, variantClean)
	case p.stopsEtcd && w.Variant == "":
		return fmt.Errorf("row %d needs a variant: it stops etcd in two of them", w.row())
	case stops && w.EtcdCommand == "":
		return fmt.Errorf("the %s of row %d needs the command for lab/etcd.sh", w.Variant, w.row())
	case !stops && w.EtcdCommand != "":
		return fmt.Errorf("this run of row %d does not stop etcd: it takes no command for lab/etcd.sh", w.row())
	}
	return nil
}
