package minus

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"

	"github.com/abd-ulbasit/etcd-minus-one/internal/breaks"
)

// says is a watch break that gives the same answer every time.
func says(f func(time.Time) []breaks.Out) *breaks.Break {
	return watches(func() breaks.Step {
		return func(now time.Time, _ []byte) ([]breaks.Out, error) { return f(now), nil }
	})
}

func onBoth(v breaks.Verdict) *breaks.Break {
	return onAnswer(func(time.Time, []byte, error) (breaks.Verdict, error) { return v, nil })
}

func onSent(v breaks.Verdict) *breaks.Break {
	return onRequest(func(time.Time, []byte) (breaks.Verdict, error) { return v, nil })
}

type stopCase struct {
	flag   *breaks.Break
	method string
	end    error // how etcd ends the call, after answers
	parts  int   // how many answers it gives
	says   string
}

func stopCases(t *testing.T) map[string]stopCase {
	ask := &breaks.Ask{Method: deleteMethod, Request: marshal(t, &pb.DeleteRangeRequest{Key: []byte("k")})}
	watch := func(f func(time.Time) []breaks.Out, says1 string) stopCase {
		return stopCase{flag: says(f), method: rawWatch, parts: 1, says: says1}
	}
	failing := errors.New("no")
	cases := map[string]stopCase{
		"bytes changed and not said": watch(func(now time.Time) []breaks.Out {
			return []breaks.Out{{Bytes: []byte{}, At: now}}
		}, "did not say so"),
		"held said and not done": watch(func(now time.Time) []breaks.Out {
			return []breaks.Out{{At: now, Did: "held"}}
		}, "does not hold it"),
		"an answer it does not keep": watch(func(now time.Time) []breaks.Out {
			return []breaks.Out{{At: now, Pos: 7}}
		}, "does not keep back"),
		"one answer twice": watch(func(now time.Time) []breaks.Out {
			return []breaks.Out{{At: now}, {At: now}}
		}, "twice"),
		"bytes for an answer":  {flag: onBoth(breaks.Verdict{Bytes: []byte("x")}), parts: 1, says: "may not change an answer"},
		"instead of an answer": {flag: onBoth(breaks.Verdict{Instead: ask}), parts: 1, says: "may not change an answer"},
		"instead of a request": {flag: onSent(breaks.Verdict{Instead: ask}), says: "only for a refusal"},
		"bytes for a refusal": {flag: onBoth(breaks.Verdict{Bytes: []byte("x")}), end: rpctypes.ErrGRPCCompacted,
			says: "may not change a refusal"},
		"instead after a part": {flag: onAnswer(func(_ time.Time, _ []byte, refused error) (breaks.Verdict, error) {
			if refused == nil {
				return breaks.Verdict{}, nil
			}
			return breaks.Verdict{Instead: ask}, nil
		}), end: rpctypes.ErrGRPCCompacted, parts: 1, says: "already has a part"},
		"a hold that is too long": {flag: onSent(breaks.Verdict{Until: time.Now().Add(time.Hour)}), says: "would hold"},
		"a refusal of what is asked first": {flag: onSent(breaks.Verdict{First: []breaks.Ask{*ask}}),
			says: "of etcd first"},
		"a check that fails": {flag: onSent(breaks.Verdict{First: []breaks.Ask{{Method: deleteMethod,
			Request: ask.Request, Check: func([][]byte, error) error { return failing }}}}), says: "DeleteRange of etcd: no"},
		"an error about a request": {flag: onRequest(func(time.Time, []byte) (breaks.Verdict, error) {
			return breaks.Verdict{}, failing
		}), says: "deciding about request"},
		"an error about an answer":      {flag: onBoth(breaks.Verdict{}), parts: 1, says: "deciding about answer"},
		"an error about a refusal":      {flag: onBoth(breaks.Verdict{}), end: failing, says: "deciding about the refusal"},
		"a request the log cannot read": {flag: &breaks.Break{}, says: "for the message log"},
	}
	for _, name := range []string{"an error about an answer", "an error about a refusal"} {
		c := cases[name]
		c.flag = onAnswer(func(time.Time, []byte, error) (breaks.Verdict, error) { return breaks.Verdict{}, failing })
		cases[name] = c
	}
	return cases
}

// runStopCase makes one call, which ends the program.
func runStopCase(t *testing.T, c stopCase, name string) {
	method := c.method
	if method == "" {
		method = rangeMethod
	}
	part := marshal(t, &pb.RangeResponse{Header: &pb.ResponseHeader{Revision: 2}})
	if method == rawWatch {
		part = response(t)
	}
	var parts [][]byte
	for range c.parts {
		parts = append(parts, part)
	}
	etcd := &script{replies: map[string]func([]byte) ([][]byte, error){
		method: always(c.end, parts...), deleteMethod: always(rpctypes.ErrGRPCEmptyKey)}}
	p, _ := start2(t, etcd.start(t), c.flag)
	sent := rangeRequest(t)
	if name == "a request the log cannot read" {
		sent = []byte{0xff}
	}
	receive(call(context.Background(), t, p.addr, method, sent))
}

// Each of these would leave a log that says something else than what happened, or a run with a
// hole, so each ends the program, and each runs in a program of its own.
func TestStopsOnAVerdictItCannotLog(t *testing.T) {
	for name, c := range stopCases(t) {
		t.Run(name, func(t *testing.T) {
			if os.Getenv("MINUS_STOP") != "" {
				runStopCase(t, c, name)
				return
			}
			wantStop(t, "MINUS_STOP", "^TestStopsOnAVerdictItCannotLog$/^"+strings.ReplaceAll(name, " ", "_")+"$", c.says)
		})
	}
}

func wantStop(t *testing.T, env, run, says string) {
	t.Helper()
	child := exec.Command(os.Args[0], "-test.run="+run)
	child.Env = append(os.Environ(), env+"=1")
	out, err := child.CombinedOutput()
	if err == nil || !strings.Contains(string(out), says) {
		t.Errorf("want the program to stop and say %q, got %v:\n%s", says, err, out)
	}
}

// The limit is real time, so this takes as long as it. Only the lower bound is checked.
func TestStopsWhenAnAnswerIsKeptTooLong(t *testing.T) {
	if os.Getenv("MINUS_KEPT") != "" {
		etcd := standIn(echo)
		p, _ := start2(t, serve(t, etcd), watches(keepAll))
		receive(call(context.Background(), t, p.addr, rawWatch, response(t)))
		return
	}
	began := time.Now()
	wantStop(t, "MINUS_KEPT", "^TestStopsWhenAnAnswerIsKeptTooLong$", "kept back for more than 3s")
	if took := time.Since(began); took < HoldLimit {
		t.Errorf("the program stopped after %v, before the limit", took)
	}
}

// An own call that etcd does not answer would keep the client's message back for ever.
func TestStopsWhenEtcdTakesTooLongToAnswerAnOwnCall(t *testing.T) {
	if os.Getenv("MINUS_SLOW") != "" {
		etcd := &script{replies: map[string]func([]byte) ([][]byte, error){
			deleteMethod: func([]byte) ([][]byte, error) { time.Sleep(time.Hour); return nil, io.EOF }}}
		p, _ := start2(t, etcd.start(t), onSent(breaks.Verdict{First: []breaks.Ask{{Method: deleteMethod,
			Request: marshal(t, &pb.DeleteRangeRequest{Key: []byte("k")})}}}))
		receive(call(context.Background(), t, p.addr, rangeMethod, rangeRequest(t)))
		return
	}
	wantStop(t, "MINUS_SLOW", "^TestStopsWhenEtcdTakesTooLongToAnswerAnOwnCall$", "took more than 3s")
}
