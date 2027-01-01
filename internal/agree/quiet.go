package agree

// Telling a verdict. A reader may want to predict the answers of rows 2 to 9 before seeing them, and
// the logs of GitHub runs are public. So for those rows everything goes into a file, and the screen
// gets one line that says accepted or refused.

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// Telling is a verdict that is ready to be told.
type Telling struct {
	About string // the row and the variant, for the one line
	Text  string
	Code  int
}

// TellRun judges one folder. file is what -o names, or "". It returns the exit code.
func TellRun(dir, file string, out, stderr io.Writer) int {
	// The row is read before anything else: judging already makes etcd's validator print.
	row := namedRow(dir)
	return Deliver(file, row > 1, out, stderr, func() Telling {
		run := Judge(dir)
		variant := "unknown variant"
		// want.json may hold any text there, and the line must not repeat it.
		if slices.Contains([]fired.Variant{fired.Break, fired.Twin, fired.Clean}, run.files.Variant) {
			variant = string(run.files.Variant)
		}
		return Telling{fmt.Sprintf("row %d, %s", row, variant), run.String(), run.ExitCode()}
	})
}

// TellRow is AgreeRow, told. file is what -o names, or "". It returns the exit code.
func TellRow(row rows.Row, dirs []string, rulesDir, file string, out, stderr io.Writer) int {
	// A folder of rows 2 to 9 has answers to hide, also when row 1 was asked for.
	quiet := row.Number > 1 || slices.ContainsFunc(dirs, func(dir string) bool { return namedRow(dir) > 1 })
	return Deliver(file, quiet, out, stderr, func() Telling {
		a := AgreeRow(row, dirs, rulesDir)
		return Telling{fmt.Sprintf("row %d, all variants", row.Number), a.String(), a.ExitCode()}
	})
}

// Deliver judges and tells: to out, or with a file into that file. quiet is for rows 2 to 9: they need
// a file, and nothing that judging prints may reach the screen. ExitUsage means that no verdict was
// given.
func Deliver(file string, quiet bool, out, stderr io.Writer, judge func() Telling) int {
	if file == "" {
		if quiet {
			fmt.Fprintln(stderr, "rows 2 to 9 are judged only into a file: give -o FILE")
			return ExitUsage
		}
		verdict := judge()
		fmt.Fprint(out, verdict.Text)
		return verdict.Code
	}
	// The file must be new: an old verdict must not be taken for a new one. It is asked first,
	// because judging takes long.
	if _, err := os.Lstat(file); !errors.Is(err, fs.ErrNotExist) {
		if err == nil {
			err = &fs.PathError{Op: "open", Path: file, Err: fs.ErrExist}
		}
		fmt.Fprintf(stderr, "writing the verdict: %v\n", err)
		return ExitUsage
	}
	// The verdict is written beside the file, and gets its name only when it is whole. So a program
	// that is killed leaves no file that a later call would take for a verdict.
	f, err := os.CreateTemp(filepath.Dir(file), ".verdict-*")
	if err != nil {
		fmt.Fprintf(stderr, "writing the verdict: %v\n", err)
		return ExitUsage
	}
	var verdict Telling
	if quiet {
		verdict = printingInto(f, judge)
	} else {
		verdict = judge()
	}
	_, err = f.WriteString(verdict.Text)
	if err = errors.Join(err, f.Close()); err == nil {
		// A link, not a rename: it fails where a file has appeared meanwhile.
		err = os.Link(f.Name(), file)
	}
	if err = errors.Join(err, os.Remove(f.Name())); err != nil {
		fmt.Fprintf(stderr, "writing the verdict: %v\n", err)
		return ExitUsage
	}
	if quiet {
		word := "accepted"
		if verdict.Code != ExitOK {
			word = "refused"
		}
		fmt.Fprintf(out, "%s: %s, see %s\n", verdict.About, word, file)
	}
	return verdict.Code
}

// printingInto judges with standard output and standard error turned into f. etcd's validator prints
// a diff of watch events with fmt.Print, which says what was wrong.
func printingInto(f *os.File, judge func() Telling) Telling {
	stdout, stderr := os.Stdout, os.Stderr
	defer func() { os.Stdout, os.Stderr = stdout, stderr }()
	os.Stdout, os.Stderr = f, f
	return judge()
}
