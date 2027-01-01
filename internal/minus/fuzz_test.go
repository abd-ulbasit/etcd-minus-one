package minus

import (
	"os"
	"path/filepath"
	"testing"

	"go.etcd.io/etcd/api/v3/mvccpb"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// Whatever etcd sends, reading it for the log does not panic, and what comes out is either refused
// or makes a line that the reader of the log accepts.
func FuzzWatchFields(f *testing.F) {
	t := &testing.T{}
	f.Add(response(t))
	f.Add(response(t, gone, later))
	f.Add(response(t, change(mvccpb.Event_EventType(7), keep, 4)))
	f.Add(response(t, change(mvccpb.Event_PUT, "", 0)))
	f.Add([]byte{0xff})
	removed := change(mvccpb.Event_DELETE, keep, 8)
	removed.Kv.CreateRevision = 3 // as kine sends it
	f.Add(response(t, removed))
	f.Fuzz(func(t *testing.T, data []byte) {
		fields, err := readWatch(data)
		if err != nil {
			return
		}
		path := filepath.Join(t.TempDir(), "minus.jsonl")
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		run := record.Run{ID: "r1", Part: record.PartA, Commit: "unknown", Format: record.Format2, Setting: &record.Setting{}}
		writer, err := record.NewWriter(file, record.MinusFile, run)
		if err != nil {
			t.Fatal(err)
		}
		line := record.Message{Stream: 1, Dir: record.DirResponse, Pos: 1, TIn: 1, HashIn: hash(data), WatchResponse: fields}
		if writer.Add(line) != nil {
			return // refused, and minus stops
		}
		if err := writer.End(); err != nil {
			t.Fatal(err)
		}
		if _, err := record.ReadLog(path); err != nil {
			t.Errorf("written and then refused: %v", err)
		}
	})
}
