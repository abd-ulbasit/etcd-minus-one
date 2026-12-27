package agree

// One good folder for each row and variant, and what agree asks of the answers.

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/anishathalye/porcupine"
	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	clientv3 "go.etcd.io/etcd/client/v3"
	"go.etcd.io/etcd/tests/v3/robustness/identity"
	"go.etcd.io/etcd/tests/v3/robustness/model"
	"go.etcd.io/etcd/tests/v3/robustness/report"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// brokenStore makes the history of run A into one that etcd's checker gives the row's name.
var brokenStore = map[string]func([]report.ClientReport){
	"Reliable": func(r []report.ClientReport) { dropEvent(r, 2) },
	"Ordered": func(r []report.ClientReport) {
		e := r[1].Watch[0].Responses[0].Events
		e[1], e[2] = e[2], e[1]
	},
	"Unique": func(r []report.ClientReport) {
		e := &r[1].Watch[0].Responses[0].Events
		*e = slices.Insert(*e, 1, (*e)[1])
	},
	"Bookmarkable": func(r []report.ClientReport) {
		responses := &r[1].Watch[0].Responses
		*responses = slices.Insert(*responses, 0, model.WatchResponse{Revision: 5, IsProgressNotify: true})
	},
	"linearization": func(r []report.ClientReport) {
		r[0].KeyValue = append(r[0].KeyValue, lateRead())
	},
}

func dropEvent(r []report.ClientReport, i int) {
	e := &r[1].Watch[0].Responses[0].Events
	*e = slices.Delete(*e, i, i+1)
}

// lateRead is a get that misses a confirmed write.
func lateRead() porcupine.Operation {
	h := model.NewAppendableHistory(identity.NewIDProvider())
	h.AppendRange(keepKey, "", 0, 0, false, 20, 21, &clientv3.GetResponse{Header: &pb.ResponseHeader{Revision: 1}}, nil)
	return h.History.Operations()[0]
}

// goodRow is a run of the row and variant in which everything is as it must be.
func goodRow(number int, variant fired.Variant, id string) *folder {
	if number == 1 {
		return good(variant, id)
	}
	f := good(fired.Clean, id)
	f.want = `{"row":` + strconv.Itoa(number) + `,"variant":"` + string(variant) + `","run":"` + id + `"}`
	f.restartSecond = rowRestart
	f.logA, f.logB = rowLog(number, variant, id, record.PartA), rowLog(number, variant, id, record.PartB)
	f.observation = rowObservation(number, variant, id)
	f.metrics, f.log1 = signals(variant, id, rowRestart)
	f.log2 = startedAt(rowRestart)
	if variant == fired.Break {
		f.damage = brokenStore[rows.All()[number-1].Name]
	}
	return f
}

func eachRow(t *testing.T, try func(t *testing.T, number int)) {
	for number := 2; number <= 9; number++ {
		t.Run("row "+strconv.Itoa(number), func(t *testing.T) {
			t.Parallel()
			try(t, number)
		})
	}
}

func accepted(t *testing.T, f *folder) Run {
	t.Helper()
	run := Judge(f.write(t))
	if len(run.Refusals) > 0 || !run.judged {
		t.Errorf("refused: %q", run.Refusals)
	}
	return run
}

func TestEveryRowsGoodFolders(t *testing.T) {
	t.Parallel()
	eachRow(t, func(t *testing.T, number int) {
		for _, variant := range variants {
			accepted(t, goodRow(number, variant, "id1"))
		}
	})
}

// wrongList makes one list after the change show nothing, which is a no to question 1.
func wrongList(f *folder) {
	for i, line := range f.observation.Lines {
		if a, ok := line.(record.Answer); ok && a.How == record.HowList && a.Round > 0 && a.Start > at(100) {
			a.Objects = record.Objects{}
			f.observation.Lines[i] = a
			return
		}
	}
}

// unjudgeable leaves no round before the change, so no question can be judged.
func unjudgeable(f *folder) {
	f.without(func(l record.ObservationLine) bool {
		a, ok := l.(record.Answer)
		return ok && a.Round > 0 && a.Start < at(39)
	})
}

// A break of rows 2 to 9 is accepted whatever the answers are. All yes is tried above.
func TestABreakWithANoIsAccepted(t *testing.T) {
	t.Parallel()
	eachRow(t, func(t *testing.T, number int) {
		f := goodRow(number, fired.Break, "id1")
		wrongList(f)
		if run := accepted(t, f); !strings.Contains(run.String(), "question 1: no: ") {
			t.Errorf("the list was not wrong:\n%s", run)
		}
	})
}

// The rules about answers do not differ between rows 2 to 9, so two rows stand for them: one judged by
// its watches and one by its calls. Every folder costs time, and mutation tests run them all often.
func TestTheAnswersOfARow(t *testing.T) {
	t.Parallel()
	for _, number := range []int{2, 5} {
		row := rows.All()[number-1]
		f := goodRow(number, fired.Break, "id1")
		unjudgeable(f)
		refused(t, f.write(t), "a break wants every question judged: question 1 is cannot judge")
		f = goodRow(number, fired.Break, "id1")
		f.damage = nil
		refused(t, f.write(t), `a break wants "`+row.Name+`"`)
		for _, variant := range []fired.Variant{fired.Twin, fired.Clean} {
			f = goodRow(number, variant, "id1")
			wrongList(f)
			refused(t, f.write(t), "yes: question 1 is no")
			f = goodRow(number, variant, "id1")
			unjudgeable(f)
			refused(t, f.write(t), "yes: question 1 is cannot judge")
			f = goodRow(number, variant, "id1")
			f.damage = brokenStore[row.Name]
			refused(t, f.write(t), `a `+string(variant)+` wants "pass"`)
		}
	}
}

// A run that package fired refuses is not accepted and has no answers at all.
func TestARunTheFlagDidNotWorkInIsNotJudged(t *testing.T) {
	t.Parallel()
	eachRow(t, func(t *testing.T, number int) {
		f := goodRow(number, fired.Break, "id1")
		f.logB = rowLog(number, fired.Clean, "id1", record.PartB)
		if run := refused(t, f.write(t), "b/minus.jsonl: the flag"); run.judged {
			t.Error("it must not be judged")
		}
	})
}

// withoutFormat takes the format out of the run line of one file of a folder that was written.
func withoutFormat(t *testing.T, dir, name string) {
	t.Helper()
	path := filepath.Join(dir, name)
	data, err := os.ReadFile(path)
	check(t, err)
	edited := strings.Replace(string(data), `,"format":2`, "", 1)
	if edited == string(data) {
		t.Fatalf("%s names no format to take out", name)
	}
	check(t, os.WriteFile(path, []byte(edited), 0o600))
}

// Every file of every row has to name the format.
func TestAFileWithoutFormatIsRefused(t *testing.T) {
	t.Parallel()
	for _, number := range []int{1, 2} {
		for _, name := range []string{"a/minus.jsonl", "b/minus.jsonl", "b/observation.jsonl", "b/metrics.jsonl"} {
			dir := goodRow(number, fired.Clean, "id1").write(t)
			withoutFormat(t, dir, name)
			if run := refused(t, dir, name+`:1: no "format": want 2`); run.judged {
				t.Errorf("row %d, %s: it must not be judged", number, name)
			}
		}
	}
}
