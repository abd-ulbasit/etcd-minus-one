package main

import (
	"slices"
	"strings"
	"testing"

	logs "github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// Keys and names written out by hand from docs/milestones/3.md.
func TestPlanOfAClusterRow(t *testing.T) {
	stops := func(back string) []string { return []string{logs.WhatCopy, back} }
	for _, c := range []struct {
		args        string
		row         int
		expect, key string
		outages     []string
	}{
		{"-cluster-row 1 -variant break", 1, "Reliable", "/registry/pods/default/web-0", nil},
		{"-cluster-row 1 -variant twin", 1, "pass", "/registry/pods/default/web-0", nil},
		{"-cluster-row 4 -variant break", 4, "Bookmarkable", "/registry/configmaps/default/ghost", nil},
		{"-cluster-row 5 -variant break", 5, "linearization", "/registry/deployments/default/web", nil},
		{"-cluster-row 5 -variant clean", 5, "pass", "/registry/deployments/default/web", nil},
		{"-cluster-row 7 -variant break -etcd-command e", 7, "linearization", "/registry/pods/default/ghost",
			stops(logs.WhatPutBackOld)},
		{"-cluster-row 7 -variant twin -etcd-command e", 7, "pass", "/registry/pods/default/ghost",
			stops(logs.WhatPutBackNow)},
		{"-cluster-row 7 -variant clean", 7, "pass", "/registry/pods/default/ghost", nil},
	} {
		p, err := planFrom(c.args)
		if err != nil || p.cluster == nil || p.row.Number != c.row || p.expect != c.expect || p.key != c.key ||
			!slices.Equal(p.outages(), c.outages) {
			t.Errorf("%q: got row %d, %q, %q, %q, %v", c.args, p.row.Number, p.expect, p.key, p.outages(), err)
		}
	}
	if p, err := planFrom("-row 5 -variant break"); err != nil || p.cluster != nil {
		t.Errorf("a row of milestone 2 is none of a cluster: %+v, %v", p.cluster, err)
	}
}

func TestPlanRefusesWhatContradictsAClusterRow(t *testing.T) {
	for args, want := range map[string]string{
		"-cluster-row 1 -row 1 -variant twin":          "cannot go together",
		"-cluster-row 1":                               "-cluster-row 1 needs -variant",
		"-cluster-row 2 -variant twin":                 "no such row",
		"-cluster-row one -variant twin":               "reading -cluster-row",
		"-cluster-row 1 -variant twin -expect pass":    "-expect cannot go with it",
		"-cluster-row 1 -variant twin -load d":         "cannot go with -row",
		"-cluster-row 1 -variant twin -etcd-command e": "would be ignored",
		"-cluster-row 7 -variant break":                "needs -etcd-command",
		"-cluster-row 1 -cluster-row 5 -variant twin":  "given twice",
	} {
		if _, err := planFrom(args); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: want an error with %q, got %v", args, want, err)
		}
	}
}

func TestEveryClusterRowHasItsPart(t *testing.T) {
	for _, row := range rows.Cluster() {
		if clusterParts[row.Number] == nil {
			t.Errorf("cluster row %d has no part", row.Number)
		}
	}
}

// What etcd is sent, in order, for the object and GO. The two writes of row 5 both name the
// revision of the update before GO.
func TestTrafficOfRows1And5OfACluster(t *testing.T) {
	const (
		pod, deploy = "/registry/pods/default/web-0", "/registry/deployments/default/web"
		gone        = "/registry/configmaps/default/go"
	)
	for row, want := range map[int][]string{
		1: {pod, pod, pod, gone, pod, pod, pod},
		5: {deploy, deploy, gone, deploy, deploy},
	} {
		s := &standIn{}
		story, _, err := against(t, s, -row)
		if err != nil {
			t.Fatalf("row %d: %v", row, err)
		}
		var got []string
		for _, event := range s.log {
			if key := string(event.Kv.Key); key != keep {
				got = append(got, key)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("row %d: etcd stored %q, want %q", row, got, want)
		}
		if story.last != int64(len(s.log))+1 {
			t.Errorf("row %d: the run waited for revision %d, not the last", row, story.last)
		}
	}
}

// Row 7 of a cluster creates a Pod between the two stops, where milestone 2 creates a ConfigMap.
func TestTrafficOfRow7OfAClusterCreatesThePod(t *testing.T) {
	s := &standIn{}
	if _, _, err := against(t, s, -7, "copy", "put-back now"); err != nil {
		t.Fatal(err)
	}
	if s.keys["/registry/pods/default/ghost"] == nil || s.keys[ghost] != nil {
		t.Errorf("etcd has %v", s.keys)
	}
}

// Row 4 creates the key of its plan, which clusterPlan takes from the table.
func TestTrafficOfRow4OfAClusterCreatesTheKeyOfItsPlan(t *testing.T) {
	p := planned(t, -4)
	p.key = "/registry/configmaps/default/other"
	s := &standIn{}
	if _, _, err := againstPlan(t, s, p); err != nil {
		t.Fatal(err)
	}
	if s.keys[p.key] == nil || s.keys[ghost] != nil {
		t.Errorf("etcd has %v", s.keys)
	}
}
