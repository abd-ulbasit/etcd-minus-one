package clusterverdict

import (
	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/noticed"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/storejudge"
)

// Run is the verdict on one folder. "verdict run -o FILE DIR" writes it into FILE as JSON.
// A field that could not be read is left empty, and Refusals says why.
type Run struct {
	Dir     string        `json:"dir"` // the last part of the path of the folder
	Row     int           `json:"row"`
	Variant fired.Variant `json:"variant"`
	ID      string        `json:"id"`
	// Accepted is true only when Refusals is empty.
	Accepted bool     `json:"accepted"`
	Refusals []string `json:"refusals"` // each names the folder, the rule, what was found and what was wanted

	Commits []Commit `json:"commits"` // the commit that each file names
	// want.json names both versions. The metrics of the API server must name the same Kubernetes.
	Kubernetes string `json:"kubernetes"`
	Etcd       string `json:"etcd"`
	// Checker is what etcd's checker said about run A, the zero Result when it was not asked.
	Checker storejudge.Result `json:"checker"`

	FirstRequest int64 `json:"first_request"` // our first request of run B
	// LastStart is when the last request was answered or the last outage ended, whichever is later.
	LastStart int64     `json:"last_start"`
	Restarts  []Restart `json:"restarts"` // those that we asked for, in the order of their times
	End       int64     `json:"end"`      // when the last round ended
	Cleanups  []int64   `json:"cleanups"` // the Compact calls of run B that succeeded

	// Steps are the three steps of healing, in order. There are none when the run was not judged.
	Steps []Step `json:"steps"`

	// The rest decides nothing.
	Watches []Watch `json:"watches"` // opened after a restart of ours, from the audit log
	// Signals are counters that grew and warning or error lines. A file of a row leaves them out.
	Signals []Signal `json:"signals,omitempty"`
	Alerts  Alerts   `json:"alerts"`
	// heard is what package noticed said, as it is. A row compares this and not the fields above, so
	// that nothing that package adds is lost on the way.
	heard noticed.Raised
}

// Commit is the commit that one file of a run names.
type Commit struct {
	File   string `json:"file"`
	Commit string `json:"commit"`
}

// Restart is one restart that we asked for: of "apiserver" or of "kubelet".
type Restart struct {
	What  string `json:"what"`
	Start int64  `json:"start"`
	Ready int64  `json:"ready"`
}

// The words of an Answer.
const (
	Yes         = "yes"
	No          = "no"
	CannotJudge = "cannot judge"
)

// Answer is the answer to one question in one step. A yes has no reason.
type Answer struct {
	Verdict string `json:"verdict"`
	Reason  string `json:"reason"`
}

// Step is one step of healing: 20 minutes, then a restart of the API server, then one of the kubelet.
type Step struct {
	Number int   `json:"step"` // 1, 2 or 3
	From   int64 `json:"from"` // the first request, or the start of the restart that opens the step
	To     int64 `json:"to"`   // the start of the next restart, or the end of the run
	// The questions, by their numbers in the PRD.
	Confirmed Answer `json:"question_1"`
	Runs      Answer `json:"question_5"`
	Agrees    Answer `json:"question_6"`
	// RightFrom is when the round began from which on every answer of the step was right, 0 for none.
	RightFrom int64 `json:"right_from"`
	// Unasked are the restarts of the controller manager and the scheduler that are not judged.
	Unasked []Unasked `json:"restarts_not_judged"`
	// Numbers are those of the StatefulSet or Deployment at the end of the step, nil for none.
	Numbers *record.Rollout `json:"numbers"`
	// Pods are those of default in the last round of the step, with what the node ran.
	Pods Pods `json:"pods"`
}

// Unasked is a restart that our own stop of etcd or of the API server may have caused.
type Unasked struct {
	Program string `json:"program"`
	What    string `json:"what"`
	At      int64  `json:"at"`
}

// Watch is one line of the audit log about a watch, with every field that the reader takes. A watch
// has a line when its answer starts and another when it ends, which Stage tells apart.
type Watch struct {
	After       string              `json:"after"` // the restart it was opened after
	Stage       string              `json:"stage"`
	Verb        string              `json:"verb"`
	User        string              `json:"user"`
	Resource    string              `json:"resource"`
	Namespace   string              `json:"namespace"`
	Name        string              `json:"name"`
	Subresource string              `json:"subresource"`
	URI         string              `json:"uri"`
	Start       int64               `json:"start"`
	End         int64               `json:"end"`
	Code        int64               `json:"code"`
	Message     string              `json:"message"`
	Answer      *record.AuditAnswer `json:"answer"`
}

// Signal is a counter that grew or a line of the API server's log, before its restart.
type Signal struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Labels string `json:"labels"`
}

// Alerts is what package noticed heard about one run, with the alerts by name.
type Alerts struct {
	// Answered says that there was data all through the time before the restart of the API server.
	// Without it the run says nothing about which alerts fired then, also not that none did.
	Answered bool     `json:"answered"`
	Why      string   `json:"why"` // why there is no answer
	Fired    []string `json:"fired"`
	// Unanswered fired before the restart in a run without an answer. It is listed and never counted.
	Unanswered []string `json:"unanswered"`
	Later      []string `json:"later"` // after the restart: listed, never counted
	// Pending was waiting in the last reading before the restart. It did not fire: never read it so.
	Pending []string `json:"pending"`
	// HeardLater says that a reading after the restart had data. LaterGap says that one had none, or
	// that there is a hole between the restart and the end of the run, and LaterWhy says which. Only
	// with HeardLater and without LaterGap did an alert that Later lacks not fire.
	HeardLater bool   `json:"heard_later"`
	LaterGap   bool   `json:"later_gap"`
	LaterWhy   string `json:"later_why"`
}

// Row is the verdict on the nine folders of a row. "verdict agree -o FILE ROW DIR..." writes it into
// FILE as JSON. A row that is not Accepted is not done: nothing here can leave a run or a row out.
type Row struct {
	Row      int      `json:"row"`
	Accepted bool     `json:"accepted"`
	Refusals []string `json:"refusals"`
	// Runs are the nine, as they were given. Nothing is averaged: every number is that of one run.
	Runs []Run `json:"runs"`
	// Disagreements are the answers in which the breaks differ. They do not refuse the row.
	Disagreements []Disagreement `json:"breaks_disagree"`
	Commit        string         `json:"commit"`
	Kubernetes    string         `json:"kubernetes"`
	Etcd          string         `json:"etcd"`
	// AlertNames is how many names the alerts have that were read for who noticed. The folder is
	// that of the pinned chart, never lab/cluster.
	AlertNames int `json:"alert_names_read"`
	// Signals and Alerts say who noticed. They are empty for a row that is not Accepted.
	Signals []SignalCount       `json:"signals"`
	Alerts  noticed.AlertReport `json:"alerts"` // its methods say it in words
}

// Disagreement is a question of a step that the three breaks do not answer alike.
type Disagreement struct {
	Step     int `json:"step"`
	Question int `json:"question"` // 1, 5 or 6
}

// Counts is how many of the runs of each variant something holds for, of three.
type Counts struct {
	Breaks int `json:"breaks"`
	Twins  int `json:"twins"`
	Clean  int `json:"clean"`
}

// SignalCount is a signal that more of the breaks raised than of the twins and than of the clean runs.
type SignalCount struct {
	Signal
	Runs    Counts   `json:"runs"`
	Noticed bool     `json:"noticed"` // every break raised it and no other run
	Alerts  []string `json:"alerts_that_name_it"`
}
