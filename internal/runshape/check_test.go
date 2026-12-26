package runshape

import (
	"strings"
	"testing"

	"go.etcd.io/etcd/tests/v3/robustness/model"
	"go.etcd.io/etcd/tests/v3/robustness/report"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

var variants = []fired.Variant{fired.Break, fired.Twin, fired.Clean}

func TestShapeAcceptsTheRunOfEveryRow(t *testing.T) {
	for _, row := range rows.All() {
		for _, variant := range variants {
			reports, stored := tell(row.Number, variant, "")
			if err := Check(row.Number, variant, reports, stored); err != nil {
				t.Errorf("row %d, %s: %v", row.Number, variant, err)
			}
		}
	}
}

// A rule that has nothing to look at must not pass.
func TestShapeRefusesNothing(t *testing.T) {
	for _, row := range rows.All() {
		for _, variant := range variants {
			if shapes[row.Number] == nil {
				t.Fatalf("row %d has no rule", row.Number)
			}
			if err := Check(row.Number, variant, nil, nil); err == nil {
				t.Errorf("row %d, %s: nothing was accepted", row.Number, variant)
			}
			reports, stored := tell(row.Number, variant, "")
			reports[1].Watch = nil
			if err := Check(row.Number, variant, reports, stored); err == nil {
				t.Errorf("row %d, %s: a run without a watch was accepted", row.Number, variant)
			}
		}
	}
}

func TestShapeRefusesNoWriteAfterTheRowsPart(t *testing.T) {
	for _, row := range rows.All() {
		for _, variant := range variants {
			reports, stored := tell(row.Number, variant, "no last write")
			refused(t, row.Number, variant, reports, stored, "no write after the row's part")
		}
	}
}

func refused(t *testing.T, row int, variant fired.Variant, reports []report.ClientReport,
	stored []model.EtcdRequest, want string,
) {
	t.Helper()
	err := Check(row, variant, reports, stored)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("row %d, %s: want an error with %q, got %v", row, variant, want, err)
		return
	}
	t.Logf("row %d, %s: %v", row, variant, err)
}

// Each mistake is refused by the rule that is there for it.
func TestShapeRefusesEachMistake(t *testing.T) {
	all, held := variants, []fired.Variant{fired.Break, fired.Twin}
	unheld := []fired.Variant{fired.Twin, fired.Clean}
	only := []fired.Variant{fired.Break}
	for _, c := range []struct {
		row      int
		variants []fired.Variant
		mistake  string
		want     string
	}{
		{1, all, "another key deleted", "deleted 0 times"},
		{2, all, "no update", `are ["create" "delete"]`},
		{2, all, "no delete", `are ["create" "update"]`},
		{2, all, "a change in between", "between the update"},
		{3, all, "no create", `are [], want ["create"]`},
		{4, all, "updated too", `are ["create" "update"], want ["create"]`},
		{5, all, "one update", `want ["create" "update" "update"]`},
		{5, all, "one client", "only one client"},
		{5, all, "another revision", "not from one"},
		{5, all, "second too soon", "less than 500ms"},
		{5, held, "second after the first came back", "never both in flight"},
		{5, held, "second as the first came back", "never both in flight"},
		{6, all, "no create", `the changes of`},
		{6, all, "no read", "no read of " + Ghost + " after its create"},
		{6, only, "not deleted", `want ["create" "delete"]`},
		{6, all, "read at an old revision", "no read of " + Ghost + " after its create"},
		{6, all, "read is a list", "no read of " + Ghost + " after its create"},
		{6, all, "read of another key", "no read of " + Ghost + " after its create"},
		{6, all, "read failed", "no read of " + Ghost + " after its create"},
		{7, all, "no write after the put-back", "0 writes of " + Keep + " after the put-back"},
		{7, only, "copy after the create", "did not keep"},
		{7, only, "other writes lost", "did not keep"},
		{7, unheld, "lost in a twin", "did not keep"},
		{7, all, "create before the updates", "0 of the 5 updates"},
		{7, all, "four updates", "4 of the 5 updates"},
		{7, all, "update before the create refused", "4 of the 5 updates"},
		{7, all, "update after the put-back refused", "19 writes of " + Keep},
		{7, all, "no read", "no read of " + Ghost},
		{7, all, "read before the create only", "no read of " + Ghost},
		{8, all, "no first list", "no list of"},
		{8, all, "no second list", "no second list"},
		{8, all, "nothing written", "was written after the list"},
		{8, all, "only a refused write", "was written after the list"},
		{8, all, "compaction not answered", "the old list is still there"},
		{8, all, "second list from another start", "no second list"},
		{8, all, "no compaction", "the old list is still there"},
		{8, all, "still there", "the old list is still there"},
		{8, unheld, "answered", "want the old list refused"},
		{8, only, "refused", "but it was refused"},
		{8, all, "written before the first list", "was written after the list"},
		{8, all, "compaction after the second list", "the old list is still there"},
		{8, all, "compaction before the first list", "the old list is still there"},
		{8, all, "compaction refused", "the old list is still there"},
		{8, all, "compaction not stored", "the old list is still there"},
		{8, all, "second list to another end", "no second list"},
		{8, unheld, "refused with another error", "want the old list refused"},
		{9, all, "no update", "was updated"},
		{9, all, "no read", "not two reads"},
		{9, all, "one read", "not two reads"},
		{9, all, "read at an old revision", "not two reads"},
		{9, all, "read is a list", "not two reads"},
		{9, all, "read of another key", "not two reads"},
		{9, all, "read failed", "not two reads"},
		{9, all, "a write before the reads", "not two reads"},
		{9, all, "update not stored", `are ["create"], want ["create" "update"]`},
		{9, all, "deleted after the reads", `are ["create" "update" "delete"], want ["create" "update"]`},
	} {
		for _, variant := range c.variants {
			reports, stored := tell(c.row, variant, c.mistake)
			refused(t, c.row, variant, reports, stored, c.want)
		}
	}
}

// Row 8 wants a write under its list, of either key.
func TestOneWriteUnderTheListIsEnough(t *testing.T) {
	for _, mistake := range []string{"only ghost written", "only keep written"} {
		reports, stored := tell(8, fired.Twin, mistake)
		if err := Check(8, fired.Twin, reports, stored); err != nil {
			t.Errorf("%s: %v", mistake, err)
		}
	}
}

// What cannot be seen: in a twin nothing is lost, wherever the copy was made.
func TestShapeCannotSeeWhereTheCopyOfATwinWasMade(t *testing.T) {
	reports, stored := tell(7, fired.Twin, "copy after the create")
	if err := Check(7, fired.Twin, reports, stored); err != nil {
		t.Error(err)
	}
}
