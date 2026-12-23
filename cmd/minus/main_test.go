package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Go's flag package stops at the first argument that is not a flag, so every flag after it would be
// left at its default without a word. main ends the program, so it runs in a program of its own.
func TestRefusesArgumentsItWouldIgnore(t *testing.T) {
	if requests := os.Getenv("MINUS_REQUESTS"); requests != "" {
		os.Args = []string{"minus", "-listen", "127.0.0.1:0", "-requests", requests, "stray", "-etcd", "127.0.0.1:1"}
		main()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+t.Name()+"$")
	child.Env = append(os.Environ(), "MINUS_REQUESTS="+filepath.Join(t.TempDir(), "requests.log"))
	out, err := child.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatal("minus started and kept running")
	}
	if err == nil || !strings.Contains(string(out), "stray -etcd 127.0.0.1:1") {
		t.Errorf("want minus to stop and name what it did not read, got %v:\n%s", err, out)
	}
}
