package main

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func TestTheCommandLine(t *testing.T) {
	good := []string{"-server", "https://x:1", "-pki", "p", "-out", "o", "-run", "r", "-restart-command", "c"}
	s, err := parse(good, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if s.Server != "https://x:1" || s.PKI != "p" || s.Out != "o" || s.RestartCommand != "c" ||
		s.Run.ID != "r" || s.Run.Part != record.PartB || s.Run.Commit == "" || s.Schedule.Wait != 20*time.Minute {
		t.Errorf("%+v", s)
	}
	s, err = parse(append([]string{"-minutes", "1"}, good...), io.Discard)
	if err != nil || s.Schedule.Wait != time.Minute {
		t.Errorf("-minutes 1: %v, %v", s.Schedule.Wait, err)
	}
	with := func(more ...string) []string { return append(slices.Clone(good), more...) }
	s, err = parse(with("-row", "7", "-variant", "twin", "-etcd-command", "e"), io.Discard)
	if err != nil || s.Row != 7 || s.Variant != "twin" || s.EtcdCommand != "e" {
		t.Errorf("row 7: %+v, %v", s.Work, err)
	}
	for _, args := range [][]string{with("-row", "7", "-variant", "clean"), with("-row", "9", "-variant", "break")} {
		if _, err := parse(args, io.Discard); err != nil {
			t.Errorf("%q: %v", args, err)
		}
	}
	bad := map[string][]string{
		"go together":                 with("-row", "2"),
		"-row and -variant":           with("-variant", "break"),
		"the rows are 1 to 9":         with("-row", "0", "-variant", "break"),
		"there is no row 10":          with("-row", "10", "-variant", "break"),
		`variant "both"`:              with("-row", "2", "-variant", "both"),
		"it is empty":                 with("-row", "2", "-variant", ""),
		"needs the command":           with("-row", "7", "-variant", "break"),
		"of row 7 needs the command":  with("-row", "7", "-variant", "twin"),
		"row 3 does not stop etcd":    with("-row", "3", "-variant", "break", "-etcd-command", "e"),
		"row 1 does not stop etcd":    with("-etcd-command", "e"),
		"row 7 does not stop etcd":    with("-row", "7", "-variant", "clean", "-etcd-command", "e"),
		"-server is missing":          good[2:],
		"-pki is missing":             append(good[:2:2], good[4:]...),
		"-out is missing":             append(good[:4:4], good[6:]...),
		"-run is missing":             append(good[:6:6], good[8:]...),
		"-restart-command is missing": good[:8],
		"-minutes 0":                  append([]string{"-minutes", "0"}, good...),
		"would be ignored: extra":     append(good[:10:10], "extra"),
		"flag provided but not":       {"-nonsense"},
	}
	// The last of two values would win without a word.
	for _, again := range [][]string{{"-server", "https://y:1"}, {"-pki", "q"}, {"-out", "q"}, {"-run", "r2"},
		{"-restart-command", "d"}, {"-minutes", "20", "-minutes", "1"}, {"-row", "2", "-row", "3"},
		{"-variant", "twin", "-variant", "break"}, {"-etcd-command", "d", "-etcd-command", "e"}} {
		args := append(slices.Clone(good), again...)
		if _, err := parse(args, io.Discard); err == nil || !strings.Contains(err.Error(), "given twice") {
			t.Errorf("%q: error %v, want it refused", args, err)
		}
	}
	for says, args := range bad {
		if _, err := parse(args, io.Discard); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%q: error %v, want %q in it", args, err, says)
		}
	}
}

func TestTheCommit(t *testing.T) {
	revision := debug.BuildSetting{Key: "vcs.revision", Value: "abc"}
	modified := debug.BuildSetting{Key: "vcs.modified", Value: "true"}
	for want, settings := range map[string][]debug.BuildSetting{
		"unknown": nil, "abc": {revision}, "abc-modified": {revision, modified},
	} {
		if got := commitFrom(settings); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// A run that is stopped from outside must leave files that no judge takes.
func TestSIGTERMLeavesTheFilesWithoutAnEndLine(t *testing.T) {
	asked := make(chan struct{}, 100)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		asked <- struct{}{}
		<-r.Context().Done()
	}))
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	defer func() {
		server.CloseClientConnections()
		server.Close()
	}()
	pki, out := t.TempDir(), t.TempDir()
	// The server asks for no client certificate, so its own will do as ours.
	own := server.TLS.Certificates[0]
	key, err := x509.MarshalPKCS8PrivateKey(own.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	for name, block := range map[string]*pem.Block{
		"ca.crt":    {Type: "CERTIFICATE", Bytes: own.Certificate[0]},
		"admin.crt": {Type: "CERTIFICATE", Bytes: own.Certificate[0]},
		"admin.key": {Type: "PRIVATE " + "KEY", Bytes: key},
	} {
		if err := os.WriteFile(filepath.Join(pki, name), pem.EncodeToMemory(block), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan error, 1)
	go func() {
		done <- run([]string{"-server", server.URL, "-pki", pki, "-out", out, "-run", "r1", "-restart-command", "true"}, io.Discard)
	}()
	select {
	case <-asked: // the run is under way, so it is now waiting for this signal
	case err := <-done:
		t.Fatalf("the run ended by itself: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("the server was never asked")
	}
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the run did not stop")
	}
	if err == nil || !strings.Contains(err.Error(), context.Canceled.Error()) && !strings.Contains(err.Error(), "terminated") {
		t.Fatalf("error %v, want the run stopped by the signal", err)
	}
	for _, name := range []string{"observation.jsonl", "metrics.jsonl"} {
		data, err := os.ReadFile(filepath.Join(out, name))
		if err != nil || !strings.Contains(string(data), `"kind":"run"`) || strings.Contains(string(data), `"kind":"end"`) {
			t.Errorf("%s: %q, %v", name, data, err)
		}
	}
}
