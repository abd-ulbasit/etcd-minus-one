package cluster

import (
	"os"
	"runtime/debug"
	"testing"
)

// The tests make hundreds of runs of 240 rounds each and drop them at once, and the mutation tests
// run them once for each mutant. With the usual setting a third of that time goes to collecting the
// garbage, so it is collected less often.
func TestMain(m *testing.M) {
	debug.SetGCPercent(1000)
	os.Exit(m.Run())
}
