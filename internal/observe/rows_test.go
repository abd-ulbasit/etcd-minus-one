package observe

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// What the fake server must see of each row. "ROUND" stands for any number of rounds in a row, and
// "PAGED" for rounds that also ask page two.
var (
	bothFirst = []string{"POST keep", "POST ghost", "LIST", "WATCH", "ROUND"}
	keepFirst = []string{"POST keep", "LIST", "WATCH", "ROUND"}
	second    = []string{"GET keep", "GET ghost", "LIST", "WATCH"}
	atEnd     = []string{"LIST", "WATCH", "ROUND"}
	tries     = []string{"GET ghost", "GET ghost", "LIST", "GET ghost", "LIST"} // two tries fail
)

func usual(before []string, steps ...string) []string {
	return slices.Concat(before, steps, second, []string{"PATCH keep", "ROUND"}, atEnd)
}

func rowSeven(variant string) []string {
	stop := tries
	if variant == "clean" {
		stop = nil
	}
	return slices.Concat(keepFirst, stop, slices.Repeat([]string{"PATCH keep"}, 5), []string{"ROUND", "POST ghost"},
		stop, second, slices.Repeat([]string{"PATCH keep"}, 20), []string{"ROUND"}, atEnd)
}

var wanted = map[int][]string{
	1: usual(bothFirst, "DELETE ghost", "LIST"),
	2: usual(bothFirst, "PATCH ghost", "DELETE ghost", "LIST"),
	3: usual(keepFirst, "POST ghost", "LIST"),
	4: usual(keepFirst, "POST ghost", "LIST"),
	5: usual(bothFirst, "PATCH ghost", "PATCH ghost"),
	6: usual(keepFirst, "POST ghost"),
	8: slices.Concat(bothFirst, []string{"PAGE", "PATCH ghost"}, second,
		[]string{"PATCH keep", "PAGED", "LIST", "WATCH", "PAGED"}),
	9: usual(bothFirst, "PATCH ghost", "GET ghost"),
}

// shape writes rounds as one word each, and many in a row once. A read of keep, ghost and the list
// that a watch follows is the second client, not a round.
func shape(requests []string) []string {
	requests = slices.DeleteFunc(requests, func(what string) bool { return what == "METRICS" })
	var got []string
	for i := 0; i < len(requests); i++ {
		word := requests[i]
		if i+3 <= len(requests) && slices.Equal(requests[i:i+3], []string{"GET keep", "GET ghost", "LIST"}) &&
			(i+3 == len(requests) || requests[i+3] != "WATCH") {
			word, i = "ROUND", i+2
			if i+1 < len(requests) && requests[i+1] == "PAGE2" {
				word, i = "PAGED", i+1
			}
		}
		if (word != "ROUND" && word != "PAGED") || len(got) == 0 || got[len(got)-1] != word {
			got = append(got, word)
		}
	}
	return got
}

// playRow plays one row against the fake server and reads the observation back.
func playRow(t *testing.T, number int, variant string, spoil func(*cluster)) (*cluster, record.Observation, error) {
	t.Helper()
	c := newCluster(t)
	c.tells, c.trouble = true, []bool{true, false, true}
	work := Work{Row: number, Variant: variant, RestartCommand: c.restartCommand()}
	if number == 7 && variant != "clean" {
		work.EtcdCommand = c.etcdCommand(t)
	}
	if spoil != nil {
		spoil(c)
	}
	if err := c.Run(context.Background(), c.plays, work); err != nil {
		return c, record.Observation{}, err
	}
	o := record.Observation{Lines: c.lines(t)}
	return c, o, nil
}

// checkAgainstTheJudge holds the client's list of steps against the judge's. The client does not
// import internal/rows: the judge's reading of the file must find the same writes and stops.
func checkAgainstTheJudge(t *testing.T, o record.Observation, number int, variant string) {
	t.Helper()
	row, err := rows.ByNumber(number)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := questions.Change(o, row); err != nil {
		t.Errorf("the judge does not find the steps of row %d: %v", number, err)
	}
	var got []string
	for _, outage := range o.Outages() {
		got = append(got, outage.What)
	}
	want := map[string][]string{"break": row.BreakOutages, "twin": row.TwinOutages}[variant]
	if !slices.Equal(got, want) {
		t.Errorf("row %d %s stops etcd like this: %q, the judge wants %q", number, variant, got, want)
	}
}

func TestTheClientHasTheRowsOfTheJudge(t *testing.T) {
	var numbers []int
	for _, row := range rows.All() {
		numbers = append(numbers, row.Number)
	}
	for _, number := range numbers {
		if _, ok := plans[number]; !ok {
			t.Errorf("the client has no row %d", number)
		}
	}
	if len(plans) != len(numbers) {
		t.Errorf("the client has %d rows, the judge %d", len(plans), len(numbers))
	}
}

func TestTheOrderOfTheStepsOfEveryRow(t *testing.T) {
	for number, want := range wanted {
		// Only the row that stops etcd does something else in each variant, and it has its own test.
		for _, variant := range []string{"break", "twin", "clean"} {
			t.Run(rowName(number)+" "+variant, func(t *testing.T) {
				t.Parallel()
				c, o, err := playRow(t, number, variant, nil)
				if err != nil {
					t.Fatal(err)
				}
				if got := shape(c.seen()); !slices.Equal(got, want) {
					t.Errorf("the server saw\n%q, want\n%q", got, want)
				}
				checkAgainstTheJudge(t, o, number, variant)
			})
		}
	}
}

func rowName(number int) string { return "row " + string(rune('0'+number)) }

func TestARunThatCannotBeWhatItSays(t *testing.T) {
	cases := map[string]struct {
		work Work
		says string
	}{
		"no such row":           {Work{Row: 10}, "there is no row 10"},
		"a variant we lack":     {Work{Row: 2, Variant: "twins"}, `variant "twins"`},
		"row 7 without variant": {Work{Row: 7}, "needs a variant"},
		"row 7 break":           {Work{Row: 7, Variant: "break"}, "needs the command for lab/etcd.sh"},
		"row 7 twin":            {Work{Row: 7, Variant: "twin"}, "needs the command for lab/etcd.sh"},
		"row 1 with a command":  {Work{EtcdCommand: "x"}, "does not stop etcd"},
		"row 9 with a command":  {Work{Row: 9, Variant: "break", EtcdCommand: "x"}, "does not stop etcd"},
		"row 7 clean with one":  {Work{Row: 7, Variant: "clean", EtcdCommand: "x"}, "does not stop etcd"},
	}
	for name, cs := range cases {
		c := newCluster(t)
		cs.work.RestartCommand = c.restartCommand()
		s := setup(t, c)
		s.Work = cs.work
		for _, err := range []error{s.Check(), Record(context.Background(), s), c.Run(context.Background(), short, cs.work)} {
			if err == nil || !strings.Contains(err.Error(), cs.says) {
				t.Errorf("%s: error %v, want %q in it", name, err, cs.says)
			}
		}
		if len(c.seen()) != 0 || exists(s.Out) {
			t.Errorf("%s: something was asked or written", name)
		}
	}
}
