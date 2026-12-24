// Package storejudge asks etcd's validators whether a history of etcd kept etcd's promises, names the one
// that was broken, and saves what it judged so that it can be judged again.
//
// It exists for run A: the verdict on the store has to be etcd's own, read without adding opinions of ours.
// If it were wrong, a skipped or unfinished check could count as a pass, a break could be filed under
// another promise, or a saved run could say something else than the run it came from.
package storejudge

import (
	"fmt"
	"strings"
	"time"

	"go.etcd.io/etcd/tests/v3/robustness/model"
	"go.etcd.io/etcd/tests/v3/robustness/report"
	"go.etcd.io/etcd/tests/v3/robustness/validate"
	"go.uber.org/zap"
)

// Status says how one of etcd's four checks ended. Only Passed is good.
type Status string

const (
	Passed   Status = "passed"
	Failed   Status = "failed"
	TimedOut Status = "timed out"
	NotRun   Status = "not run"
)

// Result is the verdict. Name is "pass" only if all four parts passed. Otherwise it is the name etcd
// gave the broken watch promise, or the first failed part, or why there is no verdict.
type Result struct {
	Assumptions, Linearization, Watch, Serializable Status
	Name                                            string
}

const (
	passName          = "pass"
	linearizationName = "linearization" // also the name of the part of etcd's verdict
)

var passed = Result{Passed, Passed, Passed, Passed, passName}

// Judge runs etcd's validators on what the clients saw and what etcd's log says it stored.
func Judge(reports []report.ClientReport, stored []model.EtcdRequest) (result Result, err error) {
	if err := checkRequests(reports, stored); err != nil {
		return Result{}, err
	}
	// etcd's validators panic on some histories they cannot replay, and a saved folder can hold one.
	defer func() {
		if p := recover(); p != nil {
			result, err = Result{}, fmt.Errorf("etcd's validators panicked: %v", p)
		}
	}()
	checked := validate.ValidateAndReturnVisualize(zap.NewNop(), validate.Config{}, reports, stored, time.Minute)
	// etcd passes a watch that received nothing or only an error. Nothing was checked, so that is not a pass.
	if checked.Watch.Status == validate.Success && !answered(reports) {
		checked.Watch.Status = validate.Unknown
	}
	// The same for the serializable check: without a read at an older revision it loops over nothing.
	if checked.Serializable.Status == validate.Success && !readOlder(reports) {
		checked.Serializable.Status = validate.Unknown
	}
	// etcd stops after a failed linearization. With a log that was never read, the verdict would then look
	// just like a break. Any other verdict shows the empty log as checks that did not run.
	if len(stored) == 0 && checked.Linearization.Status == validate.Failure {
		return Result{}, fmt.Errorf("judging linearization: etcd's log has no requests")
	}
	return read(checked)
}

// answered says whether there is a watch, every watch received an event or a progress message, and no
// watch received an error.
func answered(reports []report.ClientReport) bool {
	watches := 0
	for _, r := range reports {
		for _, watch := range r.Watch {
			heard := false
			for _, response := range watch.Responses {
				if response.Error != "" {
					return false
				}
				heard = heard || len(response.Events) > 0 || response.IsProgressNotify
			}
			if !heard {
				return false
			}
			watches++
		}
	}
	return watches > 0
}

// readOlder says whether a read that names a revision was answered. etcd checks no other read there.
func readOlder(reports []report.ClientReport) bool {
	for _, r := range reports {
		for _, operation := range r.KeyValue {
			request, asked := operation.Input.(model.EtcdRequest)
			response, got := operation.Output.(model.MaybeEtcdResponse)
			if asked && got && request.Type == model.Range && request.Range.Revision != 0 &&
				response.Error == "" && !response.Persisted {
				return true
			}
		}
	}
	return false
}

// read turns etcd's answer into ours.
func read(checked validate.RobustnessResult) (Result, error) {
	var result Result
	for _, part := range []struct {
		name string
		from validate.ResultStatus
		to   *Status
	}{
		{"assumptions", checked.Assumptions.Status, &result.Assumptions},
		{"linearization", checked.Linearization.Status, &result.Linearization},
		{"watch", checked.Watch.Status, &result.Watch},
		{"serializable", checked.Serializable.Status, &result.Serializable},
	} {
		status, err := statusOf(part.from)
		if err != nil {
			return Result{}, fmt.Errorf("reading etcd's %s check: %w", part.name, err)
		}
		*part.to = status
		if status != Failed || result.Name != "" {
			continue
		}
		result.Name = part.name
		if part.name == "watch" {
			if result.Name, err = watchName(checked.Watch.Message); err != nil {
				return Result{}, err
			}
		}
	}
	if result.Name == "" {
		result.Name = unfailedName(result)
	}
	return result, nil
}

func unfailedName(r Result) string {
	for _, status := range []Status{r.Assumptions, r.Linearization, r.Watch, r.Serializable} {
		if status != Passed {
			return string(status)
		}
	}
	return passName
}

func statusOf(status validate.ResultStatus) (Status, error) {
	switch status {
	case validate.Success:
		return Passed, nil
	case validate.Failure:
		return Failed, nil
	case validate.Timeout, validate.DeadlineExceeded:
		return TimedOut, nil
	case validate.Unknown:
		return NotRun, nil
	}
	return "", fmt.Errorf("unknown status %q", status)
}

// watchChecks is the order in which etcd v3.7.5 runs its watch checks. It stops at the first that fails,
// so the ones further down this list did not run.
var watchChecks = []string{
	"Filter", "Ordered", "Unique", "Atomic", "Bookmarkable", "Resumable", "IsCreate", "Reliable", "PrevKV",
}

// Three of etcd's checks do not say "broke NAME - ". We know them by their whole message.
var otherMessages = map[string]string{
	"event not matching watch filter": "Filter",
	"incorrect event IsCreate":        "IsCreate",
	"incorrect event prevValue":       "PrevKV",
}

// watchName reads the name out of etcd's message. Wording we do not know is an error, never a guess.
func watchName(message string) (string, error) {
	if name, ok := otherMessages[message]; ok {
		return name, nil
	}
	for _, name := range []string{"Ordered", "Unique", "Atomic", "Bookmarkable", "Resumable", "Reliable"} {
		if strings.HasPrefix(message, "broke "+name+" - ") {
			return name, nil
		}
	}
	return "", fmt.Errorf("reading etcd's watch verdict: unknown message %q", message)
}

// wantedResult is the whole verdict that a row of the table asks for, by its name. The list is written
// out here and not read from internal/rows: a test checks that both know the same names.
func wantedResult(want string) (Result, error) {
	switch want {
	case passName:
		return passed, nil
	case "Ordered", "Unique", "Bookmarkable", "Reliable":
		return Result{Passed, Passed, Failed, Passed, want}, nil
	case linearizationName:
		// etcd runs no further check after this one failed, so "not run" is wanted here and nowhere else.
		return Result{Passed, Failed, NotRun, NotRun, want}, nil
	}
	return Result{}, fmt.Errorf(`cannot expect %q: want "pass", "Ordered", "Unique", "Bookmarkable", `+
		`"Reliable" or %q`, want, linearizationName)
}

// CheckExpectation refuses any verdict that no row of this project can ask for.
func CheckExpectation(want string) error {
	_, err := wantedResult(want)
	return err
}

// Expect returns nil only if the verdict is exactly the wanted one, in all four checks and in the name.
// The exit code of cmd/judge comes from here.
func Expect(got Result, want string) error {
	exact, err := wantedResult(want)
	if err != nil {
		return err
	}
	if got != exact {
		return fmt.Errorf("expected %q, but etcd's checker gave:\n%s", want, got)
	}
	return nil
}

// String lists the verdict for a person to read.
func (r Result) String() string {
	text := fmt.Sprintf("name: %s\n  assumptions: %s\n  linearization: %s\n  watch: %s\n  serializable: %s",
		r.Name, r.Assumptions, r.Linearization, r.Watch, r.Serializable)
	if r.Linearization == Failed {
		return text + "\n  checks not run after linearization: watch, serializable"
	}
	if r.Watch != Failed {
		return text
	}
	for i, name := range watchChecks[:len(watchChecks)-1] {
		if name == r.Name {
			text += fmt.Sprintf("\n  watch checks not run after %s: %s", name, strings.Join(watchChecks[i+1:], ", "))
		}
	}
	return text
}
