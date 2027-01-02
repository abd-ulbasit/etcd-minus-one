package main

// verdict cluster-table: the second table, of rows 1, 4, 5 and 7 in a whole cluster. Package
// internal/table holds it.

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/abd-ulbasit/etcd-minus-one/internal/agree"
)

// clusterReader judges the 36 folders and gives the text. It is table.Cluster, except in a test.
type clusterReader func(dirs []string, rulesDir, loadedRules string) (string, error)

// writeClusterTable writes the second table of the folders in args. It returns the exit code.
func writeClusterTable(read clusterReader, args []string, stderr io.Writer) int {
	set := flag.NewFlagSet("cluster-table", flag.ContinueOnError)
	set.SetOutput(stderr)
	rules := set.String("rules", "", "folder of the pinned chart of kube-prometheus-stack")
	loaded := set.String("loaded", "", "file of the alert rules that a cluster loads: lab/cluster/rules.yaml")
	file := set.String("o", "", "the file of the table, which is replaced")
	if set.Parse(args) != nil || *rules == "" || *loaded == "" || *file == "" {
		fmt.Fprint(stderr, usage)
		return agree.ExitUsage
	}
	if !allFolders(set.Args(), stderr) {
		return agree.ExitUsage
	}
	var text string
	var err error
	quiet := quietly(func() { text, err = read(set.Args(), *rules, *loaded) })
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
