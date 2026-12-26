package main

// verdict table and verdict stop-rule: the nine rows together. Package internal/table holds them.

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/abd-ulbasit/etcd-minus-one/internal/agree"
	"github.com/abd-ulbasit/etcd-minus-one/internal/table"
)

// writeTable writes the table of the folders in args. It returns the exit code.
func writeTable(args []string, stderr io.Writer) int {
	set := flag.NewFlagSet("table", flag.ContinueOnError)
	set.SetOutput(stderr)
	rules := set.String("rules", "", "folder with the alert rules of kube-prometheus-stack")
	file := set.String("o", "", "the file of the table, which is replaced")
	if set.Parse(args) != nil || *rules == "" || *file == "" {
		fmt.Fprint(stderr, usage)
		return agree.ExitUsage
	}
	if !allFolders(set.Args(), stderr) {
		return agree.ExitUsage
	}
	var text string
	var err error
	quiet := quietly(func() {
		var sets []table.Set
		if sets, err = table.Read(set.Args(), *rules); err == nil {
			text, err = table.Markdown(sets)
		}
	})
	if err = errors.Join(quiet, err); err == nil {
		err = publish(*file, text)
	}
	if err != nil {
		fmt.Fprintf(stderr, "no table was written:\n%v\n", err)
		return agree.ExitRefused
	}
	fmt.Fprintf(stderr, "wrote %s\n", *file)
	return agree.ExitOK
}

// stopRule prints one line. When it cannot answer it does not say why: the reasons name rows.
func stopRule(dirs []string, out, stderr io.Writer) int {
	if !allFolders(dirs, stderr) {
		return agree.ExitUsage
	}
	var line string
	var err error
	quiet := quietly(func() {
		var sets []table.Set
		if sets, err = table.Read(dirs, ""); err == nil {
			line = table.StopRule(sets)
		}
	})
	if errors.Join(quiet, err) != nil {
		fmt.Fprintln(stderr, "cannot tell: the runs are not complete or some are refused, and verdict table says which")
		return agree.ExitRefused
	}
	fmt.Fprintln(out, line)
	return agree.ExitOK
}

// allFolders refuses a flag behind the folders: Go stops reading flags at the first folder.
func allFolders(args []string, stderr io.Writer) bool {
	for _, dir := range args {
		if strings.HasPrefix(dir, "-") {
			fmt.Fprintf(stderr, "flags go before the folders: %s\n%s", dir, usage)
			return false
		}
	}
	return true
}

// quietly runs judge with all it prints thrown away: etcd's validator prints a diff of watch events,
// which says what was wrong in a run.
func quietly(judge func()) error {
	nowhere, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		return fmt.Errorf("throwing away what judging prints: %w", err)
	}
	stdout, stderr := os.Stdout, os.Stderr
	defer func() { os.Stdout, os.Stderr = stdout, stderr }()
	os.Stdout, os.Stderr = nowhere, nowhere
	judge()
	return nowhere.Close()
}

// publish puts text into path in one step, so that a half written table is never left.
func publish(path, text string) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".table-*")
	if err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	defer os.Remove(f.Name()) // after the rename there is nothing left to remove
	_, err = f.WriteString(text)
	if err = errors.Join(err, f.Chmod(0o644), f.Close()); err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}
