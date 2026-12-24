package rows

import (
	"reflect"
	"testing"
	"time"
)

const ghostKey = "/registry/configmaps/default/ghost"

// Written out by hand from docs/milestones/2.md ("The breaks" and "Row 7"), and row 1 from
// docs/milestones/1.md. Not from rows.go.
var want = []Row{
	{Number: 1, Flag: "skip-change", Target: "DELETE:" + ghostKey, Late: 2 * time.Second, Name: "Reliable",
		Steps: []Step{"delete"}},
	{Number: 2, Flag: "swap-change", Target: "UPDATE:" + ghostKey, Late: 2 * time.Second, Name: "Ordered",
		Steps: []Step{"update", "delete"}},
	{Number: 3, Flag: "double-change", Target: "CREATE:" + ghostKey, Late: 2 * time.Second, Name: "Unique",
		Steps: []Step{"create"}},
	{Number: 4, Flag: "early-progress", Target: "CREATE:" + ghostKey, Late: 2 * time.Second, Name: "Bookmarkable",
		Steps: []Step{"create"}},
	{Number: 5, Flag: "drop-condition", Target: "UPDATE:" + ghostKey, Late: 2 * time.Second, Name: "linearization",
		Steps: []Step{"two updates"}},
	{Number: 6, Flag: "lose-write", Target: "CREATE:" + ghostKey, Late: 2 * time.Second, Name: "linearization",
		Steps: []Step{"create"}},
	{Number: 7, Name: "linearization", Steps: []Step{"create", "put back"},
		BreakOutages: []string{"copy", "put-back-old"}, TwinOutages: []string{"copy", "put-back-now"}},
	{Number: 8, Flag: "answer-compacted", Target: "/registry/configmaps/", Late: 2 * time.Second, Name: "linearization",
		Steps: []Step{"page one", "update"}},
	{Number: 9, Flag: "stale-read", Target: "UPDATE:" + ghostKey, Late: 2 * time.Second, Name: "linearization",
		Steps: []Step{"update", "get"}},
}

func TestEveryRowIsAsTheDesignSays(t *testing.T) {
	got := All()
	if len(got) != len(want) {
		t.Fatalf("%d rows, want %d", len(got), len(want))
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("row %d:\n got %+v\nwant %+v", i+1, got[i], want[i])
		}
		row, err := ByNumber(want[i].Number)
		if err != nil || !reflect.DeepEqual(row, want[i]) {
			t.Errorf("ByNumber(%d) = %+v, %v", want[i].Number, row, err)
		}
	}
}

func TestThereIsNoOtherRow(t *testing.T) {
	for _, number := range []int{-1, 0, 10} {
		if row, err := ByNumber(number); err == nil {
			t.Errorf("ByNumber(%d) = %+v", number, row)
		}
	}
}

func TestACallerCannotChangeTheTable(t *testing.T) {
	All()[0].Steps[0] = "get"
	All()[6].TwinOutages[0] = "put-back-old"
	if got := All(); got[0].Steps[0] != "delete" || got[6].TwinOutages[0] != "copy" {
		t.Errorf("the table was changed: %+v %+v", got[0], got[6])
	}
}
