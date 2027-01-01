package agree

// What agree holds of one run folder. Package runfolder reads it.

import (
	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
	"github.com/abd-ulbasit/etcd-minus-one/internal/runfolder"
)

// files is a folder as it was read, and what agree makes of it.
type files struct {
	*runfolder.Folder
	row    rows.Row      // the zero Row when want.json does not name one
	change record.Write  // the row's change in run B, the zero Write when it was not found
	flagB  *fired.Report // of run B, nil when package fired refused it or was not asked
}

func rowNumbers() []int {
	var numbers []int
	for _, row := range rows.All() {
		numbers = append(numbers, row.Number)
	}
	return numbers
}

// namedRow is the row that want.json of the folder names, or 0. It reads nothing else.
func namedRow(dir string) int { return runfolder.RowOf(dir, rowNumbers()) }

func readFolder(dir string) *files {
	f := &files{Folder: runfolder.Read(dir, rowNumbers())}
	// Without a row the zero Row is left, and runfolder has said why.
	if row, err := rows.ByNumber(f.RowNumber); err == nil {
		f.row = row
	}
	return f
}
