package agree

// The folders here are written with the real writers of packages record and storejudge. Their
// contents are small and every time is made up. Each broken folder of the other tests is one
// edit away from a good one.

import (
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	clientv3 "go.etcd.io/etcd/client/v3"
	"go.etcd.io/etcd/tests/v3/robustness/identity"
	"go.etcd.io/etcd/tests/v3/robustness/model"
	"go.etcd.io/etcd/tests/v3/robustness/report"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
	"github.com/abd-ulbasit/etcd-minus-one/internal/storejudge"
)

const (
	ghostKey = "/registry/configmaps/default/ghost"
	keepKey  = "/registry/configmaps/default/keep"
	commit   = "0123456789abcdef"
)

var base = time.Date(2026, 12, 23, 13, 0, 0, 0, time.UTC)

// at is the time s seconds after the run began. The delete is confirmed at second 40.
func at(s float64) int64 { return base.UnixMicro() + int64(s*1e6) }

type folder struct {
	want           string
	logA, logB     record.Log
	observation    record.Observation
	metrics        record.Metrics
	first1, first2 string // the first line of each log of the API server, apart from the klog lines
	log1, log2     string
	savedRun       storejudge.Run
	events         func([]model.WatchEvent) []model.WatchEvent // what the watch of run A got
	damage         func([]report.ClientReport)                 // done to the history of run A, or nil
	restartSecond  float64
}

// good is a run of the variant in which everything is as it must be.
func good(variant fired.Variant, id string) *folder {
	f := &folder{want: `{"row":1,"variant":"` + string(variant) + `","run":"` + id + `"}`,
		savedRun: storejudge.Run{ID: id, Part: "A", Commit: commit}, restartSecond: 1241,
		events: func(e []model.WatchEvent) []model.WatchEvent { return e }}
	if variant == fired.Break {
		f.events = func(e []model.WatchEvent) []model.WatchEvent { return slices.Delete(e, 2, 3) }
	}
	f.first1, f.first2 = "run "+id+"\n", "run "+id+"\n"
	f.logA, f.logB = minusLog(variant, id, record.PartA), minusLog(variant, id, record.PartB)
	f.observation = observation(variant, id, f.restartSecond)
	f.metrics, f.log1 = signals(variant, id, f.restartSecond)
	f.log2 = startedAt(f.restartSecond)
	return f
}

// minusLog is what minus would write: two watches, the delete of ghost, a later change of keep
// and a history clean-up every 5 minutes.
func minusLog(variant fired.Variant, id, part string) record.Log {
	deleted := changed4(record.EventDelete, ghostKey, 5, 0)
	later := changed4(record.EventPut, keepKey, 6, 2)
	message := func(pos int, t float64, events ...record.Event) record.Message {
		return record.Message{Stream: 1, Dir: record.DirResponse, Pos: pos, TIn: at(t), TOut: at(t) + 10,
			HashIn: "aa", HashOut: "aa", WatchResponse: &record.WatchResponse{Revision: events[0].Revision,
				EventsIn: events, EventsOut: slices.Clone(events)}}
	}
	gone, next := message(1, 40, deleted), message(2, 40.6, later)
	setting := &record.Setting{Flag: record.FlagSkipChange, Target: "DELETE:" + ghostKey}
	switch variant {
	case fired.Break:
		gone.Did, gone.EventsOut, gone.TOut, gone.HashOut = record.DidHid, nil, 0, ""
	case fired.Twin:
		gone.Did, gone.TOut, next.TOut = record.DidHeld, at(42.1), at(42.1)+10
		setting.LateUS = 2_000_000
	case fired.Clean:
		setting = &record.Setting{}
	}
	lines := []record.LogLine{record.Open{Stream: 1, Method: "/etcdserverpb.Watch/Watch", T: at(0)}, gone, next}
	for i, t := range []float64{310, 610, 910} {
		lines = append(lines, compaction(i+2, t)...)
	}
	run := record.Run{ID: id, Part: part, Commit: commit, Format: record.Format2, Setting: setting}
	return record.Log{Run: run, Lines: lines}
}

// compaction is compacted, only quicker: answered at once and over a tenth of a second later.
func compaction(stream int, t float64) []record.LogLine {
	lines := compacted(stream, t)
	response := lines[2].(record.Message)
	response.TIn, response.TOut = at(t), at(t)+10
	lines[2], lines[3] = response, closeLine(stream, t+0.1, "OK")
	return lines
}

// marks is what an object shows at each version of the good run: a mark for each write up to it.
var marks = map[string][]string{"10": {"w10"}, "11": {"w11"}, "13": {"w10", "w13"}}

// marksAt is never nil: an object without marks would not be in the format.
func marksAt(version string) []string { return append([]string{}, marks[version]...) }

func objects(keepVersion, ghostVersion string) record.Objects {
	found := record.Objects{}
	if keepVersion != "" {
		found = append(found, record.Object{Name: "keep", Version: keepVersion, Marks: marksAt(keepVersion)})
	}
	if ghostVersion != "" {
		found = append(found, record.Object{Name: "ghost", Version: ghostVersion, Marks: marksAt(ghostVersion)})
	}
	return found
}

func listAt(round int, t float64, found record.Objects) record.Answer {
	return record.Answer{Start: at(t), End: at(t) + 1000, Round: round, How: record.HowList, OK: true, Objects: found}
}

// roundAt is both gets and the list. In a break the list still shows ghost after the get does not.
func roundAt(number int, t float64, keepVersion, gotGhost, listedGhost string) []record.ObservationLine {
	get := func(name string, t float64, found record.Objects) record.Answer {
		return record.Answer{Start: at(t), End: at(t) + 1000, Round: number, How: record.HowGet,
			Name: name, OK: true, Objects: found}
	}
	return []record.ObservationLine{
		get("keep", t, objects(keepVersion, "")),
		get("ghost", t+0.01, objects("", gotGhost)),
		listAt(number, t+0.02, objects(keepVersion, listedGhost)),
	}
}

func write(op, name, version string, from, to float64) record.Write {
	w := record.Write{Start: at(from), End: at(to), Op: op, Name: name, OK: true, Version: version}
	if op != record.OpDelete {
		w.Mark = "w" + version
	}
	return w
}

func event(watch int, typ, name, version string, t float64) record.Watch {
	return record.Watch{T: at(t), Watch: watch, Type: typ, Name: name, Version: version}
}

func observation(variant fired.Variant, id string, restart float64) record.Observation {
	lines := []record.ObservationLine{
		write(record.OpCreate, "keep", "10", 1, 2), write(record.OpCreate, "ghost", "11", 3, 4),
		listAt(0, 5, objects("10", "11")),
		record.Watch{T: at(7), Watch: 1, Type: record.TypeOpen, Version: "11", Objects: objects("10", "11")},
	}
	number := 0
	round := func(t float64, keepVersion, got, listed string) {
		number++
		lines = append(lines, roundAt(number, t, keepVersion, got, listed)...)
	}
	for _, t := range []float64{8, 30, 36} {
		round(t, "10", "11", "11")
	}
	lines = append(lines, write(record.OpDelete, "ghost", "", 39, 40))
	stale, arrival := "", 40.1
	switch variant {
	case fired.Break:
		stale = "11"
	case fired.Twin:
		arrival = 42.2
		lines = append(lines, listAt(0, 40.01, objects("10", "")))
	}
	if variant != fired.Break {
		lines = append(lines, event(1, record.TypeDeleted, "ghost", "12", arrival))
	}
	lines = append(lines, write(record.OpUpdate, "keep", "13", 40.5, 41),
		event(1, record.TypeModified, "keep", "13", arrival+0.9))
	if variant == fired.Twin {
		// This list overlaps the update and already shows it, which is allowed.
		lines = append(lines, listAt(0, 40.6, objects("13", "")))
	}
	// The second client opens after the delete, when keep is all there is, and gets the update.
	lines = append(lines, record.Watch{T: at(40.2), Watch: 3, Type: record.TypeOpen, Version: "12", Objects: objects("10", "")},
		event(3, record.TypeModified, "keep", "13", 41))
	for t := 45.0; t < restart-5; t += 25 {
		round(t, "13", "", stale)
	}
	lines = append(lines, record.Restart{Start: at(restart), Ready: at(restart + 10)},
		event(1, record.TypeClosed, "", "", restart+1), event(3, record.TypeClosed, "", "", restart+1),
		record.Watch{T: at(restart + 13), Watch: 2, Type: record.TypeOpen, Version: "13", Objects: objects("13", "")})
	round(restart+35, "13", "", "")
	round(restart+50, "13", "", "")
	lines = append(lines, event(2, record.TypeClosed, "", "", restart+60))
	run := record.Run{ID: id, Part: record.PartB, Commit: commit, Format: record.Format2}
	return record.Observation{Run: run, Lines: lines}
}

// signals has a counter that grows in every run, and in a break one more and a line in the log.
func signals(variant fired.Variant, id string, restart float64) (record.Metrics, string) {
	m := record.Metrics{Run: record.Run{ID: id, Part: record.PartB, Commit: commit, Format: record.Format2}}
	for i, t := 1, 0.0; t <= restart; i, t = i+1, t+60 {
		m.Lines = append(m.Lines, record.Metric{T: at(t), Name: "requests_total", Value: strings.Repeat("1", 1+i/10)})
		if variant == fired.Break && t > 500 {
			m.Lines = append(m.Lines, record.Metric{T: at(t), Name: "mismatch_total", Value: "1"})
		}
	}
	log := "I1223 12:59:00.000000   1 server.go:1] started\n"
	if variant == fired.Break {
		log += "E1223 13:07:00.000000   1 checker.go:1] \"Cache consistency check failed\"\n"
	}
	return m, log + klogAt(restart+5, "stopping")
}

// klogAt is a line of the log of an API server, s seconds after the run began.
func klogAt(s float64, message string) string {
	return time.UnixMicro(at(s)).UTC().Format("I0102 15:04:05.000000") + "   1 server.go:2] " + message + "\n"
}

// startedAt is the log of the server that the restart at this second started.
func startedAt(restart float64) string { return klogAt(restart+8, "started") }

// listsShowGhost makes every list of a round in the time show ghost.
func (f *folder) listsShowGhost(from, to int64) {
	for i, line := range f.observation.Lines {
		a, ok := line.(record.Answer)
		if ok && a.Round > 0 && a.How == record.HowList && a.Start >= from && a.Start < to {
			a.Objects = objects("13", "11")
			f.observation.Lines[i] = a
		}
	}
}

// editWrite changes the one write of the observation with this op and, for a delete, of ghost.
func (f *folder) editWrite(op string, edit func(*record.Write)) {
	for i, line := range f.observation.Lines {
		if w, ok := line.(record.Write); ok && w.Op == op {
			edit(&w)
			f.observation.Lines[i] = w
		}
	}
}

// write makes the folder in a new temporary place.
func (f *folder) write(t testing.TB) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "run")
	f.writeTo(t, dir)
	return dir
}

// writeTo makes the folder at dir.
func (f *folder) writeTo(t testing.TB, dir string) {
	t.Helper()
	for _, sub := range []string{"a", "b"} {
		check(t, os.MkdirAll(filepath.Join(dir, sub), 0o700))
	}
	text := func(name, content string) { check(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600)) }
	text("want.json", f.want)
	text("b/apiserver-1.log", f.first1+f.log1)
	text("b/apiserver-2.log", f.first2+f.log2)
	writeRecord(t, dir, "a/minus.jsonl", record.MinusFile, f.logA.Run, f.logA.Lines)
	writeRecord(t, dir, "b/minus.jsonl", record.MinusFile, f.logB.Run, f.logB.Lines)
	writeRecord(t, dir, "b/observation.jsonl", record.ObservationFile, f.observation.Run, f.observation.Lines)
	writeRecord(t, dir, "b/metrics.jsonl", record.MetricsFile, f.metrics.Run, f.metrics.Lines)
	reports, stored := history(f.events)
	if f.damage != nil {
		f.damage(reports)
	}
	result, err := storejudge.Judge(reports, stored)
	check(t, err)
	check(t, storejudge.Save(filepath.Join(dir, "a", "saved"), f.savedRun, reports, stored, result))
}

func writeRecord[T record.Line](t testing.TB, dir, name string, kind record.File, run record.Run, lines []T) {
	t.Helper()
	file, err := os.Create(filepath.Join(dir, name))
	check(t, err)
	defer file.Close()
	w, err := record.NewWriter(file, kind, run)
	check(t, err)
	for _, line := range lines {
		check(t, w.Add(line))
	}
	check(t, w.End())
}

// history is etcd's side of run A: keep and ghost are created, ghost is deleted, keep is updated
// and ghost is read at an older revision. events changes what the watch got.
func history(events func([]model.WatchEvent) []model.WatchEvent) ([]report.ClientReport, []model.EtcdRequest) {
	header := func(revision int64) *pb.ResponseHeader { return &pb.ResponseHeader{Revision: revision} }
	h := model.NewAppendableHistory(identity.NewIDProvider())
	h.AppendRange(keepKey, "", 0, 0, false, 1, 2, &clientv3.GetResponse{Header: header(1)}, nil)
	h.AppendPut(keepKey, "v1", 3, 4, &clientv3.PutResponse{Header: header(2)}, nil)
	h.AppendPut(ghostKey, "v1", 5, 6, &clientv3.PutResponse{Header: header(3)}, nil)
	h.AppendDelete(ghostKey, 7, 8, &clientv3.DeleteResponse{Header: header(4), Deleted: 1}, nil)
	h.AppendPut(keepKey, "v2", 9, 10, &clientv3.PutResponse{Header: header(5)}, nil)
	h.AppendRange(ghostKey, "", 2, 0, false, 11, 12, &clientv3.GetResponse{Header: header(5)}, nil)
	writer := report.ClientReport{ClientID: 1, KeyValue: h.History.Operations()}
	var stored []model.EtcdRequest
	for _, op := range writer.KeyValue[1:5] {
		stored = append(stored, op.Input.(model.EtcdRequest))
	}
	watch := model.WatchRequest{Key: "/registry/", WithPrefix: true, Revision: 2}
	var got []model.WatchEvent
	for _, e := range model.NewReplay(stored).EventsForWatch(watch) {
		got = append(got, model.WatchEvent{PersistedEvent: e})
	}
	response := model.WatchResponse{Revision: 5, Time: time.Second, Events: events(got)}
	watcher := report.ClientReport{ClientID: 2,
		Watch: []model.WatchOperation{{Request: watch, Responses: []model.WatchResponse{response}}}}
	return []report.ClientReport{writer, watcher}, stored
}

// zip replaces a file by its .gz.
func zip(t *testing.T, path string) {
	t.Helper()
	in, err := os.Open(path)
	check(t, err)
	defer in.Close()
	out, err := os.Create(path + ".gz")
	check(t, err)
	defer out.Close()
	w := gzip.NewWriter(out)
	_, err = io.Copy(w, in)
	check(t, err)
	check(t, w.Close())
	check(t, os.Remove(path))
}

// ghostDelete is the change of row 1 in an observation made here.
func ghostDelete(o record.Observation) (record.Write, bool) {
	change, err := questions.Change(o, rows.All()[0])
	return change, err == nil
}

func check(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
