package agree

// What agree holds of one run folder. Package runfolder reads it.

import (
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/runfolder"
)

// files is a folder as it was read, and what agree makes of it.
type files struct {
	*runfolder.Folder
	deletedAt int64         // when the delete of ghost was asked for
	row       Row           // the zero Row when want.json does not name one
	flagB     *fired.Report // of run B, nil when package fired refused it or was not asked
}

func readFolder(dir string) *files {
	numbers := make([]int, len(rows))
	for i, row := range rows {
		numbers[i] = row.Number
	}
	f := &files{Folder: runfolder.Read(dir, numbers)}
	i := slices.IndexFunc(rows, func(r Row) bool { return r.Number == f.RowNumber })
	if i >= 0 {
		f.row = rows[i]
	}
	return f
}
