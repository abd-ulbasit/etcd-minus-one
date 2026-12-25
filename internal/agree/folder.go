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
	// formats is the format of each file of lines that could be read. It outlives the lines.
	formats []fileFormat
}

// fileFormat is what the run line of a file says: record.Format2, or 0 for format 1.
type fileFormat struct {
	file   string
	format int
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
	for _, file := range []struct {
		name string
		run  record.Run
	}{{"a/minus.jsonl", f.LogA.Run}, {"b/minus.jsonl", f.LogB.Run},
		{"b/observation.jsonl", f.Observation.Run}, {"b/metrics.jsonl", f.Metrics.Run}} {
		// A file that was not read has no ID, and is a problem already.
		if file.run.ID != "" {
			f.formats = append(f.formats, fileFormat{file.name, file.run.Format})
		}
	}
	return f
}
