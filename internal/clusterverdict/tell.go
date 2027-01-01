package clusterverdict

// Telling a verdict. As for rows 2 to 9 on one API server, everything goes into a file and the screen
// gets one line: accepted or refused. The file is JSON, so that a table can read it.

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/agree"
)

// TellRun judges one folder into file and returns the exit code.
func TellRun(dir, file string, out, stderr io.Writer) int {
	return tell(file, out, stderr, func() (string, any, bool) {
		run := Judge(dir)
		variant := "unknown variant"
		// want.json may hold any text there, and the line must not repeat it.
		if slices.Contains(variants, run.Variant) {
			variant = string(run.Variant)
		}
		return fmt.Sprintf("cluster, row %d, %s", run.Row, variant), run, run.Accepted
	})
}

// TellRow is Agree into file. It returns the exit code.
func TellRow(number int, dirs []string, rulesDir, file string, out, stderr io.Writer) int {
	// Without a file, tell says so, which is the first thing to set right.
	if file != "" && rulesDir == "" {
		fmt.Fprintln(stderr, "a row of a cluster is judged with the alert rules: give -rules DIR, the folder of the pinned chart (lab/fetch.sh rules)")
		return agree.ExitUsage
	}
	return tell(file, out, stderr, func() (string, any, bool) {
		row := Agree(number, dirs, rulesDir)
		return fmt.Sprintf("cluster, row %d, all variants", number), row, row.Accepted
	})
}

func tell(file string, out, stderr io.Writer, judge func() (about string, verdict any, accepted bool)) int {
	if file == "" {
		fmt.Fprintln(stderr, "runs of a cluster are judged only into a file: give -o FILE")
		return agree.ExitUsage
	}
	return agree.Deliver(file, true, out, stderr, func() agree.Telling {
		// etcd's validator prints a diff of watch events, which would spoil the JSON.
		nowhere, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
		if err != nil {
			return agree.Telling{About: "not judged", Text: err.Error() + "\n", Code: agree.ExitRefused}
		}
		defer nowhere.Close()
		stdout, errors := os.Stdout, os.Stderr
		defer func() { os.Stdout, os.Stderr = stdout, errors }()
		os.Stdout, os.Stderr = nowhere, nowhere
		about, verdict, accepted := judge()
		data, err := json.MarshalIndent(verdict, "", "  ")
		if err != nil {
			return agree.Telling{About: about, Text: err.Error() + "\n", Code: agree.ExitRefused}
		}
		code := agree.ExitRefused
		if accepted {
			code = agree.ExitOK
		}
		return agree.Telling{About: about, Text: string(data) + "\n", Code: code}
	})
}
