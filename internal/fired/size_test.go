package fired

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// A log of a cluster has many calls, so nothing may compare each with every other one, or look
// through all of them again for each stream that ends. The two rules that did are kept here and
// compared with what replaced them.

func oldNeverBack(x index) (refusedStream int) {
	calls := x.clientCalls()
	for _, later := range calls {
		revision := later.lowest()
		for _, earlier := range calls {
			if revision > 0 && revision < earlier.told().Revision && earlier.answer.TIn < later.request.TIn {
				return later.stream
			}
		}
	}
	return 0
}

func oldOutages(x index) []int64 {
	var ends []int64
	for stream, c := range x.closes {
		if c.Ending != nil && c.Ending.StatusIn == codes.Unavailable.String() &&
			len(x.flows[flow{stream, record.DirResponse}]) > 0 {
			ends = append(ends, c.Ending.TIn)
		}
	}
	slices.Sort(ends)
	var stops []int64
	var back int64
	for _, end := range ends {
		if end <= back {
			continue
		}
		var answers []int64
		for _, c := range x.clientCalls() {
			if c.request.TIn > end && c.answered() {
				answers = append(answers, c.answer.TIn)
			}
		}
		if len(answers) > 0 {
			stops, back = append(stops, end), slices.Min(answers)
		}
	}
	return stops
}

// anyCalls is a few calls at any times: unanswered, answered in parts, ended by a stop. The times
// and revisions are small, so that many are equal.
func anyCalls(r *rand.Rand) record.Log {
	var lines []record.LogLine
	for stream := 1; stream <= 1+r.IntN(6); stream++ {
		began := int64(1 + r.IntN(20))
		request := record.Message{Stream: stream, Dir: record.DirRequest, Pos: 1, TIn: began, TOut: began,
			CallIn: &record.Call{CallRequest: &record.CallRequest{Op: record.CallRange, Key: keep}}}
		lines = append(lines, record.Open{Stream: stream, Method: get, T: began}, request)
		done := began
		for pos := 1; pos <= r.IntN(3); pos++ {
			done += int64(r.IntN(4))
			told := record.CallAnswer{Revision: int64(r.IntN(5))}
			lines = append(lines, record.Message{Stream: stream, Dir: record.DirResponse, Pos: pos,
				TIn: done, TOut: done, CallIn: &record.Call{CallAnswer: &told}})
		}
		closed := done + int64(r.IntN(4))
		end := record.Close{Stream: stream, Status: "OK", T: closed}
		if r.IntN(2) == 0 {
			end.Status = "Unavailable"
			end.Ending = &record.Ending{TIn: closed, StatusIn: "Unavailable"}
		}
		if r.IntN(8) > 0 {
			lines = append(lines, end)
		}
	}
	return record.Log{Lines: lines}
}

func TestTheFastRulesAnswerAsTheSlowOnes(t *testing.T) {
	seed := rand.Uint64()
	t.Logf("seed %d", seed)
	r := rand.New(rand.NewPCG(seed, 1))
	var refusals, stopped int
	for run := range 20000 {
		x, err := indexLog(anyCalls(r))
		if err != nil {
			t.Fatal(err)
		}
		old := oldNeverBack(x)
		got := x.checkNeverBack()
		if (old == 0) != (got == nil) {
			t.Fatalf("seed %d, run %d: never back: the old rule names stream %d, the new one says %v", seed, run, old, got)
		}
		if got != nil {
			refusals++
		}
		stops := x.outages()
		if want := oldOutages(x); !slices.Equal(stops, want) {
			t.Fatalf("seed %d, run %d: outages: %v, the old rule %v", seed, run, stops, want)
		}
		if len(stops) > 0 {
			stopped++
		}
	}
	// Without these the comparison would say nothing.
	if refusals < 100 || stopped < 100 {
		t.Errorf("seed %d: %d refusals, %d runs with a stop", seed, refusals, stopped)
	}
}

// The slow rule that no answer goes back needs more than this for the log, and the fast one far
// less than a second.
const tooSlow = 20 * time.Second

// manyCalls puts n calls of other keys, one each millisecond from second 10, into a good log.
func manyCalls(l *record.Log, n int) {
	for i := range n {
		began := 10 + float64(i)/1000
		l.Lines = append(l.Lines, short(1000+i, began, began+0.005, put(keep, 2), said(int64(20+i)))...)
	}
}

func TestALogOfACluster(t *testing.T) {
	for name, c := range map[string]struct {
		row int
		log func() record.Log
	}{
		"row 5": {5, dropTwin},
		"row 7": {7, func() record.Log { return clusterRestore(Twin) }},
	} {
		l := c.log()
		manyCalls(&l, 50_000)
		began := time.Now()
		_, err := CheckCluster(l, clusterRow(c.row), Twin)
		took := time.Since(began)
		t.Logf("%s, 50000 calls: %v", name, took)
		if took > tooSlow {
			t.Errorf("%s: 50000 calls took %v, want less than %v", name, took, tooSlow)
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The call that began first after a time need not be the one answered first.
func TestTheFirstAnswerAfterATimeIsFound(t *testing.T) {
	var lines []record.LogLine
	for stream, times := range map[int][2]int64{1: {10, 90}, 2: {20, 30}} {
		request := record.Message{Stream: stream, Dir: record.DirRequest, Pos: 1, TIn: times[0], TOut: times[0],
			CallIn: &record.Call{CallRequest: &record.CallRequest{Op: record.CallRange, Key: keep}}}
		response := record.Message{Stream: stream, Dir: record.DirResponse, Pos: 1, TIn: times[1], TOut: times[1],
			CallIn: &record.Call{CallAnswer: &record.CallAnswer{}}}
		lines = append(lines, record.Open{Stream: stream, Method: get, T: times[0]}, request, response,
			record.Close{Stream: stream, Status: "OK", T: times[1]})
	}
	x, err := indexLog(record.Log{Lines: lines})
	if err != nil {
		t.Fatal(err)
	}
	first := x.successes()
	for after, want := range map[int64]int64{1: 30, 10: 30, 20: 0} {
		if answered, found := first(after); answered != want || found != (want != 0) {
			t.Errorf("after %d: %d, %v, want %d", after, answered, found, want)
		}
	}
}
