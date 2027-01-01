package observe

import (
	"bytes"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// Every request of a step that fails ends the run, also when the requests after it go well. Each is
// picked by what only it has: the mark it writes, or a request that the server saw before it.
func TestAFailedStepEndsTheRun(t *testing.T) {
	cases := map[string]struct {
		row   int
		on    string // the request that fails
		after string // only once the server has seen this one, "" for any
		mark  string // only the patch that writes this mark, "" for any
		says  string
	}{
		"row 1 delete":       {row: 1, on: "DELETE ghost", says: "delete ghost"},
		"row 2 update":       {row: 2, on: "PATCH ghost", says: "update ghost"},
		"row 2 delete":       {row: 2, on: "DELETE ghost", says: "delete ghost"},
		"row 3 create":       {row: 3, on: "POST ghost", says: "create ghost"},
		"row 4 create":       {row: 4, on: "POST ghost", says: "create ghost"},
		"row 5 first patch":  {row: 5, on: "PATCH ghost", mark: "w2", says: "update ghost"},
		"row 5 second patch": {row: 5, on: "PATCH ghost", mark: "w3", says: "update ghost"},
		"row 6 create":       {row: 6, on: "POST ghost", says: "create ghost"},
		"row 7 first update": {row: 7, on: "PATCH keep", mark: "w2", says: "update keep"},
		"row 7 fifth update": {row: 7, on: "PATCH keep", mark: "w6", says: "update keep"},
		"row 7 create":       {row: 7, on: "POST ghost", says: "create ghost"},
		"row 8 update":       {row: 8, on: "PATCH ghost", says: "update ghost"},
		"row 9 update":       {row: 9, on: "PATCH ghost", says: "update ghost"},
		"row 9 get":          {row: 9, on: "GET ghost", after: "PATCH ghost", says: "get ghost"},
	}
	for name, cs := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, _, err := playRow(t, cs.row, "break", func(c *cluster) {
				c.fault = func(what string, _ int, w http.ResponseWriter, r *http.Request) bool {
					if what != cs.on || (cs.after != "" && !slices.Contains(c.seen(), cs.after)) || !writes(r, cs.mark) {
						return false
					}
					w.WriteHeader(http.StatusInternalServerError)
					return true
				}
			})
			// The step's own error, not one of what came after it.
			if err == nil || !strings.HasPrefix(err.Error(), cs.says+": 500") {
				t.Errorf("error %v, want %q in front", err, cs.says)
			}
		})
	}
}

// writes says whether the request writes this mark, and leaves its body to be read again.
func writes(r *http.Request, mark string) bool {
	if mark == "" {
		return true
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		panic(err)
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	return bytes.Contains(body, []byte(`"`+mark+`"`))
}
