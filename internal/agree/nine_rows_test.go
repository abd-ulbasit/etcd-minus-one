package agree

// verdict agree ROW: nine folders of one row, and no other.

import (
	"strconv"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// nineOf writes three good runs of each variant of a row. edit may change the one at index i first.
func nineOf(t *testing.T, number int, edit func(i int, f *folder)) []string {
	t.Helper()
	var dirs []string
	for i := range allRuns {
		f := oneOfNine(number, i, "id"+strconv.Itoa(i))
		if edit != nil {
			edit(i, f)
		}
		dirs = append(dirs, f.write(t))
	}
	return dirs
}

// oneOfNine is the good run at index i of the nine of a row.
func oneOfNine(number, i int, id string) *folder {
	f := goodRow(number, variants[i/runsPerVariant], id)
	// No two real runs change ghost in the same microsecond.
	for j, line := range f.observation.Lines {
		if w, ok := line.(record.Write); ok && w.Name == ghost && w.Start == at(39) {
			// The rows get times of their own too: a table wants 81 different ones.
			shift := int64(10*number + i)
			w.Start, w.End = w.Start+shift, w.End+shift
			f.observation.Lines[j] = w
		}
	}
	return f
}

// The set of row 1 is tried in nine_test.go. Rows 2 and 8 stand for the others: row 8 has four answers.
// The one folder of each row and variant is tried in rows_test.go.
func TestNineGoodRunsOfARowAgree(t *testing.T) {
	t.Parallel()
	for _, number := range []int{2, 8} {
		t.Run("row "+strconv.Itoa(number), func(t *testing.T) {
			t.Parallel()
			a := AgreeRow(rows.All()[number-1], nineOf(t, number, nil), "")
			if len(a.Refusals) > 0 || !strings.Contains(a.String(), "the nine runs agree") {
				t.Errorf("refused: %q", a.Refusals)
			}
		})
	}
}

func TestAgreeRefusesAFolderOfAnotherRow(t *testing.T) {
	t.Parallel()
	// The clean runs of rows 3 and 4 differ in want.json alone.
	dirs := nineOf(t, 3, only(8, func(f *folder) { *f = *goodRow(4, fired.Clean, "id8") }))
	if run := Judge(dirs[8]); len(run.Refusals) > 0 {
		t.Fatalf("want a good run of row 4: %q", run.Refusals)
	}
	a := AgreeRow(rows.All()[2], dirs, "")
	wantReason(t, a, "want.json says row 4, and row 3 was asked for")
	if len(a.Refusals) != 1 {
		t.Errorf("the folder of another row breaks no other rule: %q", a.Refusals)
	}
	// The form without a row is for row 1.
	wantReason(t, Agree(dirs[:1], ""), "want.json says row 3, and row 1 was asked for")
}

func TestAgreeRowRefuses(t *testing.T) {
	t.Parallel()
	row2 := rows.All()[1]
	dirs := nineOf(t, 2, nil)
	dirs[1] = dirs[0]
	wantReason(t, AgreeRow(row2, dirs, ""), `have the same run ID "id0"`)
	marked := write(record.OpUpdate, "ghost", "30", 1000, 1001)
	marked.Mark = "w30"
	wantReason(t, AgreeRow(row2, nineOf(t, 2, only(7, func(f *folder) {
		f.observation.Lines = append(f.observation.Lines, marked)
	})), ""), "after the last write that row 2 has")
}

// The runs of a set are in one format, in row 1 too.
func TestAgreeWantsOneFormat(t *testing.T) {
	t.Parallel()
	dirs := nine(t, only(8, func(f *folder) { f.metrics.Run.Format = record.Format2 }))
	wantReason(t, Agree(dirs, ""), "want one format in every file of every run")
}
