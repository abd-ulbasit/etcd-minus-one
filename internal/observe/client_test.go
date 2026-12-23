package observe

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func TestNewSaysWhichFileItCouldNotRead(t *testing.T) {
	good := writePKI(t, newFake(t, hangUp).server)
	// pkiWithout copies the good folder but for one file.
	pkiWithout := func(left string) string {
		dir := t.TempDir()
		for _, name := range []string{"ca.crt", "admin.crt", "admin.key"} {
			data, err := os.ReadFile(filepath.Join(good, name))
			if err == nil && name != left {
				err = os.WriteFile(filepath.Join(dir, name), data, 0o600)
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	noCertificate := pkiWithout("ca.crt")
	if err := os.WriteFile(filepath.Join(noCertificate, "ca.crt"), []byte("nonsense"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct{ server, pki, says string }{
		"no ca.crt":                {"https://x", t.TempDir(), "ca.crt"},
		"ca.crt without a cert":    {"https://x", noCertificate, "ca.crt holds no certificate"},
		"no admin.crt":             {"https://x", pkiWithout("admin.crt"), "admin.crt: no such file"},
		"no admin.key":             {"https://x", pkiWithout("admin.key"), "admin.key: no such file"},
		"a server without https":   {"x", good, `the server "x"`},
		"a server with plain http": {"http://x", good, `the server "http://x"`},
	}
	for name, c := range cases {
		if _, err := New(Config{Server: c.server, PKI: c.pki}); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: error %v, want %q in it", name, err, c.says)
		}
	}
}

// start is taken before the request is sent, end after the whole answer is read.
func TestTheTimesAreAroundTheWholeAnswer(t *testing.T) {
	var clock record.Clock
	var received, sentAll int64
	f := newFake(t, func(w http.ResponseWriter, _ *http.Request) {
		received = clock.Now()
		io.WriteString(w, keepObject[:10])
		w.(http.Flusher).Flush()
		time.Sleep(50 * time.Millisecond)
		sentAll = clock.Now()
		io.WriteString(w, keepObject[10:])
	})
	clock = f.config.Clock
	if err := f.Get(context.Background(), 1, "keep"); err != nil {
		t.Fatal(err)
	}
	a := f.lines(t)[0].(record.Answer)
	if a.Start > received || a.End < sentAll {
		t.Errorf("line %d to %d, but the server got it at %d and finished at %d", a.Start, a.End, received, sentAll)
	}
}

// A metric has the time at which its whole answer was there.
func TestTheTimeOfAMetricIsTheEndOfTheRead(t *testing.T) {
	var clock record.Clock
	var sentAll int64
	f := newFake(t, func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "a ")
		w.(http.Flusher).Flush()
		time.Sleep(50 * time.Millisecond)
		sentAll = clock.Now()
		io.WriteString(w, "1\n")
	})
	clock = f.config.Clock
	if err := f.scrape(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := f.met.End(); err != nil {
		t.Fatal(err)
	}
	m, err := record.ReadMetrics(f.metPath)
	if err != nil {
		t.Fatal(err)
	}
	if m.Lines[0].T < sentAll {
		t.Errorf("time %d, but the server finished at %d", m.Lines[0].T, sentAll)
	}
}

// A server that never answers must not stall the rounds.
func TestARequestGivesUp(t *testing.T) {
	f := newFake(t, stream("", stayOpen))
	if f.timeout != 10*time.Second {
		t.Errorf("timeout %v", f.timeout)
	}
	f.timeout = 100 * time.Millisecond
	done := make(chan error, 1)
	go func() { done <- f.Get(context.Background(), 1, "keep") }()
	if err := wait(t, done); err == nil {
		t.Fatal("no error")
	}
	if a := f.lines(t)[0].(record.Answer); a.OK || !strings.Contains(a.Error, "deadline") {
		t.Errorf("%+v", a)
	}
}

// net/http sends a GET again by itself when a kept-alive connection breaks. The file would not show it.
func TestABrokenConnectionIsNotRetried(t *testing.T) {
	var requests atomic.Int32
	f := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 2 {
			hangUp(w, r)
		}
		io.WriteString(w, keepObject)
	})
	if err := f.Get(context.Background(), 1, "keep"); err != nil {
		t.Fatal(err)
	}
	if err := f.Get(context.Background(), 2, "keep"); err == nil {
		t.Error("no error returned")
	}
	if n := requests.Load(); n != 2 {
		t.Errorf("the server got %d requests, want 2", n)
	}
	if a := f.lines(t)[1].(record.Answer); a.OK {
		t.Errorf("%+v, want ok false", a)
	}
}

// A refusal is an answer too. Asking again would hide it, and the line would say ok true.
func TestARefusedRequestIsNotSentAgain(t *testing.T) {
	ctx := context.Background()
	calls := map[string]func(*fake) error{
		"get":     func(f *fake) error { return f.Get(ctx, 1, "keep") },
		"list":    func(f *fake) error { _, err := f.List(ctx, 1); return err },
		"create":  func(f *fake) error { return f.Create(ctx, "keep") },
		"update":  func(f *fake) error { return f.Update(ctx, "keep") },
		"delete":  func(f *fake) error { return f.Delete(ctx, "keep") },
		"watch":   func(f *fake) error { _, err := f.Watch(ctx, 1, from); return err },
		"metrics": func(f *fake) error { return f.scrape(ctx) },
	}
	for name, call := range calls {
		for _, status := range []int{429, 500, 503} {
			t.Run(fmt.Sprint(name, " ", status), func(t *testing.T) {
				var requests atomic.Int32
				f := newFake(t, func(w http.ResponseWriter, r *http.Request) {
					if requests.Add(1) == 1 {
						answer(status, conflict)(w, r)
						return
					}
					// Whoever asks again gets a good answer, so no retry loop hangs the test.
					answer(200, keepObject)(w, r)
				})
				if err := call(f); err == nil {
					t.Error("no error returned")
				}
				if n := requests.Load(); n != 1 {
					t.Errorf("the server got %d requests, want 1", n)
				}
			})
		}
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// cutOff is a body that ends without an error once the request is given up.
type cutOff struct {
	ctx  context.Context
	sent io.Reader
}

func (c cutOff) Read(p []byte) (int, error) {
	if n, err := c.sent.Read(p); err == nil {
		return n, nil
	}
	<-c.ctx.Done()
	return 0, io.EOF
}

// The server may end its answer cleanly when we give up, so reading it gives no error. It is still
// not a whole answer. A real server does this only now and then, so here the transport is faked.
func TestAnAnswerCutOffByTheTimeLimitIsAFailure(t *testing.T) {
	f := newFake(t, hangUp)
	f.timeout = 10 * time.Millisecond
	sent := keepObject
	f.http.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(cutOff{r.Context(), strings.NewReader(sent)})}, nil
	})
	if err := f.Get(context.Background(), 1, "keep"); err == nil {
		t.Error("get: no error returned")
	}
	if a := f.lines(t)[0].(record.Answer); a.OK || !strings.Contains(a.Error, "deadline") {
		t.Errorf("%+v, want ok false and a deadline", a)
	}
	sent = "a 1\n"
	if err := f.scrape(context.Background()); err == nil {
		t.Error("metrics: no error returned")
	}
}

func TestAServerWithAnotherCertificateIsRefused(t *testing.T) {
	f := newFake(t, answer(200, keepObject))
	pki := writePKI(t, f.server)
	other, err := os.ReadFile(filepath.Join(pki, "admin.crt"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pki, "ca.crt"), other, 0o600); err != nil {
		t.Fatal(err)
	}
	config := f.config
	config.PKI = pki
	client, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Get(context.Background(), 1, "keep"); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Errorf("error %v", err)
	}
}

// A watch has to outlive the limit of the other requests: nothing may give it a deadline.
func TestAWatchHasNoTimeLimit(t *testing.T) {
	f := newFake(t, stream("", end))
	real := f.http.Transport
	var limited bool
	f.http.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		_, limited = r.Context().Deadline()
		return real.RoundTrip(r)
	})
	done, err := f.Watch(context.Background(), 1, from)
	if err != nil {
		t.Fatal(err)
	}
	if err := wait(t, done); err != nil {
		t.Fatal(err)
	}
	if limited || f.http.Timeout != 0 {
		t.Errorf("the watch has a time limit: deadline %v, client %v", limited, f.http.Timeout)
	}
}
