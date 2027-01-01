package clusterverdict

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func TestATwinAndACleanRunWantYesEverywhere(t *testing.T) {
	t.Parallel()
	for _, variant := range []fired.Variant{fired.Twin, fired.Clean} {
		for step := 1; step <= 3; step++ {
			for _, q := range []int{1, 5, 6} {
				run := judged(t, 1, variant, "id1", func(f *fixture) { f.editRound(step, wrong[q]) })
				name := fmt.Sprintf("%s, step %d, question %d", variant, step, q)
				refusedWith(t, name, run, fmt.Sprintf("rule: a %s run answers yes to every question in every step: "+
					"step %d, question %d: found no, want yes", variant, step, q))
				if len(run.Refusals) != 1 {
					t.Errorf("%s: want one refusal, got %q", name, run.Refusals)
				}
			}
		}
	}
}

// A no in a break is what the run is for.
func TestABreakMayAnswerNo(t *testing.T) {
	t.Parallel()
	for step := 1; step <= 3; step++ {
		for _, q := range []int{1, 5, 6} {
			run := judged(t, 4, fired.Break, "id1", func(f *fixture) { f.editRound(step, wrong[q]) })
			got := run.Steps[step-1].questions()
			i := slices.IndexFunc(got, func(g question) bool { return g.number == q })
			if !run.Accepted || got[i].answer.Verdict != No || got[i].answer.Reason == "" {
				t.Errorf("step %d, question %d: %q, %+v", step, q, run.Refusals, got[i])
			}
		}
	}
}

func TestABreakWithOneCannotJudgeIsRefused(t *testing.T) {
	t.Parallel()
	for step := 1; step <= 3; step++ {
		run := judged(t, 1, fired.Break, "id1", func(f *fixture) { f.editRound(step, noReading) })
		for _, q := range []int{1, 5, 6} {
			refusedWith(t, "a hole", run, fmt.Sprintf("rule: a break has every question judged: step %d, question %d: "+
				"found cannot judge, want yes or no", step, q))
		}
	}
	// A single question that cannot be judged: the last round of a step alone shows a Pod that
	// the lists do not show as running.
	run := judged(t, 1, fired.Break, "id1", func(f *fixture) {
		f.editLastRound(func(r *record.Round) { r.Node.Items = r.Node.Items[:1] })
	})
	refusedWith(t, "one question", run, "step 3, question 6: found cannot judge")
}

// editLastRound changes the last round of the run.
func (f *fixture) editLastRound(edit func(*record.Round)) {
	for i := len(f.cluster) - 1; i >= 0; i-- {
		if r, ok := f.cluster[i].(record.Round); ok {
			edit(&r)
			f.cluster[i] = r
			return
		}
	}
}

// The controller manager and the scheduler may only restart after a stop of ours.
func TestAnUnaskedRestartInTheFirstStep(t *testing.T) {
	t.Parallel()
	for name, program := range map[string]func(*record.Programs) *record.StaticPod{
		"controller manager": func(p *record.Programs) *record.StaticPod { return &p.ControllerManager },
		"scheduler":          func(p *record.Programs) *record.StaticPod { return &p.Scheduler },
	} {
		for _, variant := range []fired.Variant{fired.Break, fired.Twin} {
			run := judged(t, 4, variant, "id1", func(f *fixture) {
				for i, line := range f.cluster {
					if r, ok := line.(record.Round); ok && r.Start >= at(300) {
						programs := *r.Programs.Programs
						*program(&programs) = record.StaticPod{Attempt: 1, State: record.StateRunning, Start: at(290)}
						r.Programs.Programs = &programs
						f.cluster[i] = r
					}
				}
			})
			refusedWith(t, name, run, "step 1, question 1: found cannot judge",
				"the "+name+" has a new attempt or start time")
		}
	}
}

func TestTheKubeletRestartedBeforeTheAPIServer(t *testing.T) {
	t.Parallel()
	run := judged(t, 1, fired.Break, "id1", func(f *fixture) {
		n := len(f.cluster)
		api, kubelet := f.cluster[n-2].(record.Step), f.cluster[n-1].(record.Step)
		api.What, kubelet.What = kubelet.What, api.What
		f.cluster[n-2], f.cluster[n-1] = api, kubelet
	})
	refusedWith(t, "order", run, `the restarts are ["kubelet" "apiserver"], not of the API server and then`)
	if run.Steps[0].From != 0 || run.Steps[0].To != 0 {
		t.Errorf("a step without both restarts has no times: %+v", run.Steps[0])
	}
}

// etcd's name for run A is the row's in a break, and pass otherwise.
func TestTheNameFromEtcdsChecker(t *testing.T) {
	t.Parallel()
	names := map[int]string{1: "Reliable", 4: "Bookmarkable", 5: "linearization", 7: "linearization"}
	for number, want := range names {
		for variant, found := range map[fired.Variant][]string{
			fired.Break: {"pass", "Ordered"}, fired.Twin: {"Reliable"}, fired.Clean: {"Bookmarkable"}} {
			for _, name := range found {
				if name == "Ordered" {
					name = "linearization"
					if want == name {
						name = "Bookmarkable"
					}
				}
				wanted := "pass"
				if variant == fired.Break {
					wanted = want
				}
				run := judged(t, number, variant, "id1", func(f *fixture) { f.name = name })
				refusedWith(t, fmt.Sprintf("row %d, %s, %s", number, variant, name), run,
					"rule: etcd's checker says what the "+string(variant)+" shows: found name: "+name,
					fmt.Sprintf("want %q", wanted))
			}
		}
	}
}

// The flags of milestone 2, by row. Row 4 has the same flag in both, so nothing tells its run A apart.
var oldSettings = map[int]record.Setting{
	1: {Flag: record.FlagSkipChange, Target: "DELETE:/registry/configmaps/default/ghost"},
	5: {Flag: record.FlagDropCondition, Target: "UPDATE:/registry/configmaps/default/ghost"},
	7: {},
}

func TestTheFlagInBothRuns(t *testing.T) {
	t.Parallel()
	for number, old := range oldSettings {
		for _, variant := range []fired.Variant{fired.Break, fired.Twin} {
			run := judged(t, number, variant, "id1", func(f *fixture) {
				setting := old
				f.logA.Run.Setting = &setting
				if number == 7 {
					// Row 7 of milestone 2 makes the ConfigMap ghost, and no Pod.
					f.logA.Lines = oldRow7(f.logA.Lines)
				}
			})
			refusedWith(t, fmt.Sprintf("row %d, %s: run A of milestone 2", number, variant), run,
				"a/minus.jsonl: the flag: rule:")
		}
	}
	// The log of run B is held against the same rules.
	run := judged(t, 1, fired.Twin, "id1", func(f *fixture) {
		setting := oldSettings[1]
		f.logB.Run.Setting = &setting
	})
	refusedWith(t, "run B", run, "b/minus.jsonl: the flag: rule:")
}

// oldRow7 renames the Pod of the create to the ConfigMap of milestone 2.
func oldRow7(lines []record.LogLine) []record.LogLine {
	all := slices.Clone(lines)
	for i, line := range all {
		m, ok := line.(record.Message)
		if !ok || m.CallIn == nil || m.CallIn.CallRequest == nil || m.CallIn.Key != ghostPod.key() {
			continue
		}
		asks := *m.CallIn.CallRequest
		asks.Key = ghostMap.key()
		m.CallIn, m.CallOut = &record.Call{CallRequest: &asks}, &record.Call{CallRequest: &asks}
		all[i] = m
	}
	return all
}

func TestTheSituationOfTheRow(t *testing.T) {
	t.Parallel()
	// The node asked for ghost after minus had let it go.
	run := judged(t, 4, fired.Break, "id1", func(f *fixture) {
		for i, e := range f.audit {
			if e.Verb == "watch" && e.Name == "ghost" {
				f.audit[i].Start = at(11)
			}
		}
	})
	refusedWith(t, "asked late", run, "b: the situation of the row: rule: the node asked for configmaps ghost")
	if len(run.Steps) != 0 {
		t.Errorf("no answers without the list of writes: %+v", run.Steps)
	}
}

func TestWhoNoticedMustBeReadable(t *testing.T) {
	t.Parallel()
	run := judged(t, 4, fired.Twin, "id1", func(f *fixture) { f.log1 = "no klog\n" })
	refusedWith(t, "a log without times", run, "b: rule: who noticed can be read:")
	// A gap in the alerts refuses nothing.
	run = judged(t, 4, fired.Twin, "id1", func(f *fixture) { f.alerts.Lines[3].Data = false })
	if !run.Accepted || run.Alerts.Answered || !strings.Contains(run.Alerts.Why, "data is false") {
		t.Errorf("a gap: %q, %+v", run.Refusals, run.Alerts)
	}
}

// A folder that could not be read is not judged at all.
func TestAFolderWithAProblem(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		edit  func(*fixture)
		words []string
	}{
		"no cluster": {func(f *fixture) { f.want = `{"row":1,"variant":"twin","run":"id1","network":"10.0.0.0/16"}` },
			[]string{`a cluster run says "cluster": true`}},
		"another run ID": {func(f *fixture) { f.alerts.Run.ID = "other" }, []string{"run IDs differ"}},
		"an unknown row": {func(f *fixture) { f.want = strings.Replace(f.want, `"row":1`, `"row":2`, 1) },
			[]string{"unknown row 2"}},
		"an unknown variant": {func(f *fixture) { f.want = strings.Replace(f.want, "twin", "Twin", 1) },
			[]string{`unknown variant "Twin"`}},
	} {
		run := judged(t, 1, fired.Twin, "id1", c.edit)
		refusedWith(t, name, run, c.words...)
		// Without a row and a variant there is nothing to hold the logs against.
		if name == "an unknown row" && strings.Contains(strings.Join(run.Refusals, "\n"), "the flag:") {
			t.Errorf("%s: the flag was asked about: %q", name, run.Refusals)
		}
		if len(run.Steps) != 0 || run.Checker.Name != "" {
			t.Errorf("%s: judged all the same: %+v", name, run.Steps)
		}
	}
	run := Judge("nowhere")
	refusedWith(t, "no folder", run, "want.json")
}

// What decides nothing is in the result all the same.
func TestWhatTheResultHolds(t *testing.T) {
	t.Parallel()
	run := judged(t, 1, fired.Break, "id1", nil)
	lastStart := 11.11
	want := []Restart{{record.StepAPIServer, at(lastStart + 1225), at(lastStart + 1285)},
		{record.StepKubelet, at(lastStart + 1595), at(lastStart + 1615)}}
	if !run.Accepted || run.Row != 1 || run.Variant != fired.Break || run.ID != "id1" || run.Kubernetes != "v1.37.0" || run.Etcd != "3.6.0" ||
		run.FirstRequest != at(0.99) || run.LastStart != at(lastStart) || run.End != at(lastStart+1925) ||
		!slices.Equal(run.Restarts, want) || len(run.Cleanups) != 4 || len(run.Commits) != 6 ||
		run.Checker.Name != "Reliable" {
		t.Errorf("got %+v", run)
	}
	bounds := []int64{run.FirstRequest, want[0].Start, want[1].Start, run.End}
	for i, s := range run.Steps {
		if s.Number != i+1 || s.From != bounds[i] || s.To != bounds[i+1] || s.RightFrom == 0 || s.Numbers == nil ||
			s.Numbers.UpdatedReplicas != 2 || s.Confirmed != (Answer{Verdict: Yes}) {
			t.Errorf("step %d: %+v", i+1, s)
		}
	}
	var watches []string
	for _, w := range run.Watches {
		watches = append(watches, fmt.Sprintf("%s %s %s %s %d", w.After, w.Stage, w.User, w.Resource, w.Code))
		if w.Verb != "watch" || w.URI == "" || w.Start == 0 || w.End == 0 || w.Namespace != "default" {
			t.Errorf("a field is missing: %+v", w)
		}
	}
	wantWatches := []string{
		"apiserver ResponseStarted " + controller + " pods 200", "apiserver ResponseComplete " + controller + " pods 200",
		"kubelet ResponseStarted " + kubelet + " pods 200", "kubelet ResponseComplete " + kubelet + " pods 200"}
	if !slices.Equal(watches, wantWatches) {
		t.Errorf("watches %q", watches)
	}
	signals := []Signal{{"log", "W server.go:#] cache does not match", ""}, {"metric", "mismatch_total", ""},
		{"metric", "requests_total", ""}}
	if !slices.Equal(run.Signals, signals) || !run.Alerts.Answered || !slices.Equal(run.Alerts.Fired, []string{"KubeStuck"}) ||
		!slices.Equal(run.Alerts.Later, []string{"KubeStuck"}) {
		t.Errorf("signals %+v, alerts %+v", run.Signals, run.Alerts)
	}
}

// A restart that our own stop may have caused is named and not judged.
func TestAnExcusedRestartIsInItsStep(t *testing.T) {
	t.Parallel()
	run := judged(t, 7, fired.Twin, "id1", func(f *fixture) {
		for i, line := range f.cluster {
			if r, ok := line.(record.Round); ok && r.Start >= at(52) {
				programs := *r.Programs.Programs
				programs.Scheduler = record.StaticPod{Attempt: 1, State: record.StateRunning, Start: at(45)}
				r.Programs.Programs = &programs
				f.cluster[i] = r
			}
		}
	})
	want := []Unasked{{"scheduler", "a new attempt", at(45)}}
	if !run.Accepted || !slices.Equal(run.Steps[0].Unasked, want) {
		t.Errorf("%q, %+v", run.Refusals, run.Steps)
	}
}

// The create of end is no request of the row, and only it is left out.
func TestTheEndIsNotTheLastRequest(t *testing.T) {
	t.Parallel()
	if run := judged(t, 1, fired.Twin, "id1", nil); !run.Accepted || run.LastStart != at(11.11) {
		t.Errorf("%q, last start %d", run.Refusals, run.LastStart)
	}
	// Sent before the last round was over, it counts, and the run is refused.
	run := judged(t, 1, fired.Twin, "id1", func(f *fixture) {
		f.editLastRound(func(r *record.Round) { r.End = at(f.times.end + 0.7) })
	})
	refusedWith(t, "end in the last round", run, "the logs cover the run to its end: configmaps end is made after the last round")
	if run.LastStart < at(1900) {
		t.Errorf("end in the last round is not counted: %d", run.LastStart)
	}
}

// want.json names the version of Kubernetes, and the API server said it in its metrics.
func TestTheVersionOfKubernetes(t *testing.T) {
	t.Parallel()
	for name, labels := range map[string]string{"v1.36.0": `git_version="v1.36.0"`, "": `other="x"`} {
		run := judged(t, 1, fired.Twin, "id1", func(f *fixture) { f.metrics.Lines[0].Labels = labels })
		refusedWith(t, "metrics say "+name, run, `b/metrics.jsonl: rule: the API server is of the version `+
			`of Kubernetes that want.json names: found "`+name+`", want "v1.37.0"`)
	}
}

// A watch that begins in the microsecond of a restart is one of after it.
func TestWhichWatchesAreAfterARestart(t *testing.T) {
	t.Parallel()
	audit := []record.AuditEvent{{Verb: "watch", Start: 9}, {Verb: "watch", Start: 10}, {Verb: "get", Start: 11},
		{Verb: "watch", Start: 20}}
	restarts := []Restart{{What: record.StepAPIServer, Start: 10}, {What: record.StepKubelet, Start: 20}}
	var got []string
	for _, w := range watches(audit, restarts) {
		got = append(got, fmt.Sprintf("%s %d", w.After, w.Start))
	}
	if !slices.Equal(got, []string{"apiserver 10", "kubelet 20"}) {
		t.Errorf("%q", got)
	}
}

func TestBothRestartsOnly(t *testing.T) {
	t.Parallel()
	api, kubelet := Restart{What: record.StepAPIServer}, Restart{What: record.StepKubelet}
	for name, c := range map[string]struct {
		restarts []Restart
		both     bool
	}{"both": {[]Restart{api, kubelet}, true}, "none": {nil, false}, "one": {[]Restart{api}, false},
		"the other order": {[]Restart{kubelet, api}, false}, "the API server twice": {[]Restart{api, api}, false},
		"the kubelet twice": {[]Restart{kubelet, kubelet}, false}, "three": {[]Restart{api, kubelet, api}, false}} {
		run := Run{Restarts: c.restarts}
		if run.bothRestarts() != c.both {
			t.Errorf("%s: got %v", name, !c.both)
		}
	}
}

// The words of the situation refuse a run of every variant. Without them a clean run would still be
// refused, for answers that "cannot be judged", and the reason would be lost.
func TestTheSituationOfACleanRun(t *testing.T) {
	t.Parallel()
	for _, variant := range []fired.Variant{fired.Twin, fired.Clean} {
		// The audit log begins after keep was created.
		run := judged(t, 1, variant, "id1", func(f *fixture) { f.audit = f.audit[3:] })
		refusedWith(t, string(variant), run, "b: the situation of the row: ")
		if len(run.Steps) != 0 {
			t.Errorf("%s: answers without the list of writes: %+v", variant, run.Steps)
		}
	}
}

// The clean-ups that the length rule counts are those of run B. Run A is over in seconds.
func TestTheCleanUpsAreThoseOfRunB(t *testing.T) {
	t.Parallel()
	run := judged(t, 1, fired.Twin, "id1", func(f *fixture) {
		compact := map[int64]bool{}
		f.logA.Lines = slices.DeleteFunc(f.logA.Lines, func(line record.LogLine) bool {
			switch l := line.(type) {
			case record.Open:
				compact[int64(l.Stream)] = l.Method == methodCompact
				return compact[int64(l.Stream)]
			case record.Message:
				return compact[int64(l.Stream)]
			case record.Close:
				return compact[int64(l.Stream)]
			}
			return false
		})
	})
	if !run.Accepted || len(run.Cleanups) != 4 {
		t.Errorf("%q, %d clean-ups, want the 4 of run B", run.Refusals, len(run.Cleanups))
	}
}

// Any request of ours after end is a later start, also one that failed.
func TestARequestAfterEndIsTheLastStart(t *testing.T) {
	t.Parallel()
	var late int64
	run := judged(t, 1, fired.Twin, "id1", func(f *fixture) {
		late = at(f.times.end + 2)
		f.cluster = append(f.cluster, record.Request{Start: late - 1000, End: late, Who: "client", Op: record.OpCreate,
			Resource: record.ResourceConfigMaps, Name: "end", Mark: "w1", Error: "already there"})
	})
	if run.Accepted || run.LastStart != late {
		t.Errorf("accepted %v, last start %d, want %d", run.Accepted, run.LastStart, late)
	}
}
