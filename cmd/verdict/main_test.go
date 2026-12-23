package main

import (
	"os"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/agree"
)

func TestOtherPrintingGoesToStandardError(t *testing.T) {
	stdout := os.Stdout
	defer func() { os.Stdout = stdout }()
	if out := keepOutputForVerdicts(); out != stdout || os.Stdout != os.Stderr {
		t.Error("verdicts go to standard output, everything else to standard error")
	}
}

func TestCommandLine(t *testing.T) {
	cases := []struct {
		args []string
		code int
		want string
	}{
		{nil, agree.ExitUsage, "usage"},
		{[]string{"run"}, agree.ExitUsage, "usage"},
		{[]string{"run", "a", "b"}, agree.ExitUsage, "usage"},
		{[]string{"run", "-rules"}, agree.ExitUsage, "usage"},
		{[]string{"judge", "a"}, agree.ExitUsage, "usage"},
		{[]string{"agree", "-nothing"}, agree.ExitUsage, "usage"},
		{[]string{"agree", "a", "-rules", "b"}, agree.ExitUsage, "flags go before the folders"},
		{[]string{"run", "no-such-folder"}, agree.ExitRefused, "refused: want.json"},
		{[]string{"agree"}, agree.ExitRefused, "want exactly 9 folders, got 0"},
		{[]string{"agree", "-rules", "no-such-rules", "x"}, agree.ExitRefused, "no-such-rules"},
	}
	for _, c := range cases {
		var out, errors strings.Builder
		code := verdict(c.args, &out, &errors)
		if text := out.String() + errors.String(); code != c.code || !strings.Contains(text, c.want) {
			t.Errorf("%q: exit %d, want %d and %q in:\n%s", c.args, code, c.code, c.want, text)
		}
	}
}
