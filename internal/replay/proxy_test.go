package replay

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/breaks"
	"github.com/abd-ulbasit/etcd-minus-one/internal/minus"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// guard only fires when something hangs. No comparison depends on it.
const guard = 60 * time.Second

// proxy is the real minus, whose message log the test reads while it runs.
type proxy struct {
	addr  string
	stop  func()
	lines chan []byte // one per line of the log: the writer makes one Write for each
	read  []logLine
}

// logLine is what the test reads of a line. record's own types refuse a line that is not exactly theirs,
// so they cannot be embedded next to the kind.
type logLine struct {
	Kind, Method, Did string
	Stream            int
	TIn               int64         `json:"t_in"`
	TOut              int64         `json:"t_out"`
	Watch             *int64        `json:"watch"` // nil when the line is not about a watch response
	EventsIn          record.Events `json:"events_in"`
	EventsOut         record.Events `json:"events_out"`
}

func (p *proxy) Write(line []byte) (int, error) {
	p.lines <- bytes.Clone(line)
	return len(line), nil
}

// format is that of the message log. Only format 2, which cmd/minus writes, has "overtook".
func startProxy(t *testing.T, etcd string, flag *breaks.Flag, format int) (*proxy, error) {
	t.Helper()
	// Far more room than a story of a few dozen messages needs, so that minus never waits for us.
	p := &proxy{lines: make(chan []byte, 10000)}
	run := record.Run{ID: "replay", Part: record.PartA, Commit: "unknown", Format: format, Setting: &record.Setting{}}
	out, err := record.NewWriter(p, record.MinusFile, run)
	if err != nil {
		return nil, err
	}
	options := minus.Options{Etcd: etcd, Requests: io.Discard, Log: out, Format2: format == record.Format2}
	if flag != nil {
		options.Break = breaks.New(*flag)
	}
	server, err := minus.New(options)
	if err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	p.addr, p.stop = listener.Addr().String(), server.Stop
	t.Cleanup(func() {
		server.Stop()
		<-served
	})
	return p, nil
}

func (p *proxy) keep(line []byte) error {
	var l logLine
	if err := json.Unmarshal(line, &l); err != nil {
		return fmt.Errorf("reading the log line %s: %w", line, err)
	}
	// Format 2 also says when each key was created. A story does not, and events are compared whole.
	for _, events := range []record.Events{l.EventsIn, l.EventsOut} {
		for i := range events {
			events[i].Created = record.Number{}
		}
	}
	p.read = append(p.read, l)
	return nil
}

// await reads the log until it has count lines about an answer that carried this change. Then
// minus has decided about it, so what the test does next cannot overtake that decision.
func (p *proxy) await(event record.Event, count int) error {
	_, err := p.awaitLines(count, func(l logLine) bool { return slices.Contains(l.EventsIn, event) })
	if err != nil {
		return fmt.Errorf("waiting for line %d of minus's log about %+v: %w", count, event, err)
	}
	return nil
}

// awaitLines reads the log until it has count lines that match, and returns them.
func (p *proxy) awaitLines(count int, matches func(logLine) bool) ([]logLine, error) {
	deadline := time.After(guard)
	for {
		var found []logLine
		for _, l := range p.read {
			if matches(l) {
				found = append(found, l)
			}
		}
		if len(found) >= count {
			return found, nil
		}
		select {
		case line := <-p.lines:
			if err := p.keep(line); err != nil {
				return nil, err
			}
		case <-deadline:
			return nil, fmt.Errorf("%d lines came and no more", len(found))
		}
	}
}

// with is the lines read so far about an answer from etcd that carried this change.
func (p *proxy) with(event record.Event) []logLine {
	var found []logLine
	for _, l := range p.read {
		if slices.Contains(l.EventsIn, event) {
			found = append(found, l)
		}
	}
	return found
}

// finish stops minus, which writes every line it still owes, and reads the rest of the log.
func (p *proxy) finish() error {
	p.stop()
	for len(p.lines) > 0 {
		if err := p.keep(<-p.lines); err != nil {
			return err
		}
	}
	return nil
}
