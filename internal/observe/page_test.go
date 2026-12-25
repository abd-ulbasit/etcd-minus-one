package observe

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func pagesOf(o record.Observation, number int) []record.Answer {
	return slices.DeleteFunc(o.Answers(), func(a record.Answer) bool { return a.How != record.HowPage || a.Page != number })
}

// Page one is asked once, and every page two has its token, also after the restart. From the second
// page two on the token has expired: that is an answer, and the run goes on. Two page twos are sure
// to be there, one before the restart and one after it, however slow the machine is.
func TestThePagesOfRowEight(t *testing.T) {
	c, o, err := playRow(t, 8, "break", func(c *cluster) { c.expire = 2 })
	if err != nil {
		t.Fatal(err)
	}
	restart := restartOf(t, o)
	twos := pagesOf(o, 2)
	if c.ones != 1 || len(pagesOf(o, 1)) != 1 || len(twos) < 2 {
		t.Fatalf("%d of page one, %d of page two", c.ones, len(twos))
	}
	for _, token := range c.tokens {
		if token != "token-1" {
			t.Fatalf("a page two with %q, not the token of page one", token)
		}
	}
	one := pagesOf(o, 1)[0]
	if !one.OK || one.Round != 0 || one.Version == "" || *one.Expired || len(one.Objects) != 1 || one.Objects[0].Name != Ghost {
		t.Errorf("page one is %+v", one)
	}
	for i, two := range twos {
		if expired := i >= 1; *two.Expired != expired || two.OK == expired || (len(two.Objects) == 0) != expired {
			t.Errorf("page two number %d is %+v", i+1, two)
		}
	}
	if twos[len(twos)-1].Start < restart.Ready {
		t.Error("no page two after the restart")
	}
}

func TestWhatStopsRowEight(t *testing.T) {
	answerPage := func(on string, status int, body string) func(*cluster) {
		return func(c *cluster) {
			c.fault = func(what string, _ int, w http.ResponseWriter, _ *http.Request) bool {
				if what != on {
					return false
				}
				w.WriteHeader(status)
				io.WriteString(w, body)
				return true
			}
		}
	}
	page := func(more, name string) string {
		return `{"kind":"ConfigMapList","metadata":{"resourceVersion":"9","continue":"` + more + `"},"items":[` +
			`{"metadata":{"name":"` + name + `","resourceVersion":"2"}}]}`
	}
	cases := map[string]struct {
		spoil func(*cluster)
		says  string
	}{
		"page one fails":                   {answerPage("PAGE", 500, ""), "page one"},
		"page one has expired":             {answerPage("PAGE", 410, `{"kind":"Status","reason":"Expired"}`), "page one"},
		"page one is the whole list":       {answerPage("PAGE", 200, page("", "ghost")), "page two"},
		"page one does not show ghost":     {answerPage("PAGE", 200, page("t", "keep")), "show ghost"},
		"page two fails":                   {answerPage("PAGE2", 500, ""), "page two"},
		"page two is gone for another":     {answerPage("PAGE2", 410, `{"kind":"Status","reason":"Gone"}`), "page two"},
		"page two expired with other code": {answerPage("PAGE2", 500, `{"kind":"Status","reason":"Expired"}`), "page two"},
		"page two is not a list":           {answerPage("PAGE2", 200, `{}`), "page two"},
		"page two has no version":          {answerPage("PAGE2", 200, `{"kind":"ConfigMapList"}`), "page two"},
		"page two leaves a third page":     {answerPage("PAGE2", 200, page("t", "keep")), "a third page"},
		"page two has a nameless object":   {answerPage("PAGE2", 200, strings.Replace(page("", ""), "9", "8", 1)), "page two"},
	}
	for name, cs := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, _, err := playRow(t, 8, "break", cs.spoil)
			if err == nil || !strings.Contains(err.Error(), cs.says) {
				t.Errorf("error %v, want %q in it", err, cs.says)
			}
		})
	}
}
