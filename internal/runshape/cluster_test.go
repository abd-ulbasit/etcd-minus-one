package runshape

import (
	"strings"
	"testing"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"
	"go.etcd.io/etcd/tests/v3/robustness/model"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// The keys, written out by hand: a mistake in how they are read from internal/rows shows here.
const (
	webPod    = "/registry/pods/default/web-0"
	webDeploy = "/registry/deployments/default/web"
	ghostPod  = "/registry/pods/default/ghost"
	goMarker  = "/registry/configmaps/default/go"
)

// tellCluster is tell for a row of a cluster: the same frame, with the part of that row.
func tellCluster(t *testing.T, number int, variant fired.Variant, mistake string) error {
	t.Helper()
	row, err := rows.ClusterByNumber(number)
	if err != nil {
		t.Fatal(err)
	}
	story := newTale(variant, mistake)
	story.get(Keep)
	story.put(Keep, "v1")
	older := story.mod[Keep]
	story.put(Keep, "v2")
	call, ret := story.next()
	story.txn(story.writer, Keep, older, clientv3.OpPut(Keep, "stale"), false, call, ret)
	clusterTales[number](story)
	story.unless("no last write", func() { story.put(Keep, LastValue) })
	return CheckCluster(row, variant, story.reports(), story.stored)
}

var clusterTales = map[int]func(*tale){
	1: (*tale).rollPod,
	4: func(t *tale) { tales[4](t) },
	5: (*tale).raceAfterMarker,
	7: func(t *tale) { t.restore(ghostPod) },
}

// updates writes the key n times.
func (t *tale) updates(key string, n int) {
	for range n {
		t.put(key, "v"+strings.Repeat("x", int(t.revision)))
	}
}

func (t *tale) rollPod() {
	before, after := 2, 3
	switch {
	case t.is("one update after GO"):
		after = 1
	case t.is("four updates after GO"):
		after = 4
	case t.is("no update before GO"):
		before, after = 0, 5
	case t.is("one update before GO"):
		before, after = 1, 4
	case t.is("GO after the updates"):
		before, after = 5, 0
	}
	t.unless("no create", func() { t.put(webPod, "v1") })
	t.updates(webPod, before)
	t.unless("no GO", func() { t.put(goMarker, "go") })
	if t.is("GO twice") {
		t.put(goMarker, "again")
	}
	t.updates(webPod, after)
}

func (t *tale) raceAfterMarker() {
	t.put(webDeploy, "v1")
	created := t.mod[webDeploy]
	t.unless("no update before GO", func() { t.put(webDeploy, "v2") })
	switch {
	case t.is("GO after the race"):
		t.race(webDeploy)
		t.put(goMarker, "go")
	case t.is("from the create's revision"):
		t.put(goMarker, "go")
		t.raceFrom(webDeploy, created)
	case t.is("another client before GO was told"):
		t.put(goMarker, "go") // sent at t.clock, and answered a millisecond later
		half := t.clock + time.Millisecond/2
		t.txn(t.second, webDeploy, t.mod[webDeploy], clientv3.OpPut(webDeploy, "early"), false, half, half+time.Microsecond)
		t.race(webDeploy)
	default:
		t.unless("no GO", func() { t.put(goMarker, "go") })
		t.race(webDeploy)
	}
}

func TestClusterTrafficAsItShouldComeOutIsAccepted(t *testing.T) {
	for _, number := range []int{1, 4, 5, 7} {
		for _, variant := range []fired.Variant{fired.Break, fired.Twin, fired.Clean} {
			if err := tellCluster(t, number, variant, ""); err != nil {
				t.Errorf("row %d, %s: %v", number, variant, err)
			}
		}
	}
}

func TestClusterTrafficWithAMistakeIsRefused(t *testing.T) {
	order := "the changes of " + webPod + " and GO are"
	for _, c := range []struct {
		number        int
		variant       fired.Variant
		mistake, want string
	}{
		{1, fired.Break, "one update after GO", order},
		{1, fired.Twin, "one update after GO", order},
		{1, fired.Break, "four updates after GO", order},
		{1, fired.Break, "no update before GO", order},
		{1, fired.Clean, "one update before GO", order},
		{1, fired.Break, "GO after the updates", order},
		{1, fired.Break, "no GO", order},
		{1, fired.Break, "GO twice", order},
		{1, fired.Break, "no create", "create"},
		{1, fired.Break, "no last write", "after the row's part"},
		{5, fired.Break, "second after the first came back", "never both in flight"},
		{5, fired.Twin, "second after the first came back", "never both in flight"},
		{5, fired.Break, "second as the first came back", "never both in flight"},
		{5, fired.Break, "second too soon", "less than"},
		{5, fired.Break, "one client", "only one client"},
		{5, fired.Clean, "another revision", "not from one"},
		{5, fired.Break, "one update", "the changes of " + webDeploy},
		{5, fired.Break, "no update before GO", "the changes of " + webDeploy},
		{5, fired.Break, "no GO", "the changes of " + webDeploy},
		{5, fired.Break, "GO after the race", "the changes of " + webDeploy},
		{5, fired.Break, "from the create's revision", "want 5, that of the update before GO"},
		{5, fired.Break, "another client before GO was told", "sent before the client was told of GO"},
		{4, fired.Break, "updated too", "want"},
		{7, fired.Break, "four updates", "4 of the 5 updates"},
		{7, fired.Break, "copy after the create", "did not keep"},
		{7, fired.Twin, "lost in a twin", "did not keep"},
		{7, fired.Break, "no read", ghostPod},
		{7, fired.Break, "no write after the put-back", "0 writes"},
	} {
		err := tellCluster(t, c.number, c.variant, c.mistake)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("row %d, %s, %q: want an error with %q, got %v", c.number, c.variant, c.mistake, c.want, err)
		}
	}
}

// The traffic of a row of milestone 2 must not pass as that of the cluster row with its number.
func TestTrafficOfMilestone2IsNotThatOfTheCluster(t *testing.T) {
	for _, number := range []int{1, 5, 7} {
		row, err := rows.ClusterByNumber(number)
		if err != nil {
			t.Fatal(err)
		}
		reports, stored := tell(number, fired.Break, "")
		if CheckCluster(row, fired.Break, reports, stored) == nil {
			t.Errorf("row %d: accepted", number)
		}
	}
}

func TestCheckClusterRefusesARowItHasNoRuleFor(t *testing.T) {
	for _, row := range []rows.ClusterRow{{Number: 2}, {Number: 7}} {
		if err := CheckCluster(row, fired.Break, nil, nil); err == nil {
			t.Errorf("row %d: accepted %+v", row.Number, row)
		}
	}
}

// GO that is stored says nothing about when the writes could know of it: a client must be told.
func TestRow5WantsGOToldToAClient(t *testing.T) {
	story := newTale(fired.Break, "")
	clusterTales[5](story)
	h := viewOf(story, nil)
	if err := h.raceAfterMarker(webDeploy, goMarker); err == nil || !strings.Contains(err.Error(), "told that GO") {
		t.Errorf("got %v", err)
	}
}

// raceFrom is the break of row 5 where both clients name a revision that the object has left: minus
// drops the condition of the first, and the second is refused and tries again.
func (t *tale) raceFrom(key string, outdated int64) {
	sent, ms := t.clock+time.Second, time.Millisecond
	t.alteredTxn(key, outdated, clientv3.OpPut(key, "first"), sent, sent+2*time.Second)
	second := clientv3.OpPut(key, "second")
	t.txn(t.second, key, outdated, second, false, sent+Apart, sent+Apart+ms)
	t.txn(t.second, key, t.mod[key], second, true, sent+Apart+2*ms, sent+Apart+3*ms)
	t.clock = sent + 3*time.Second
}

// The answer to GO comes only after both writes of the race were sent: -after may have let either
// of them pass.
func TestRow5WantsBothWritesSentAfterGOWasAnswered(t *testing.T) {
	row, err := rows.ClusterByNumber(5)
	if err != nil {
		t.Fatal(err)
	}
	for _, variant := range []fired.Variant{fired.Break, fired.Twin, fired.Clean} {
		story := newTale(variant, "")
		story.put(Keep, "v1")
		clusterTales[5](story)
		story.put(Keep, LastValue)
		reports := story.reports()
		made := 0
		for i, op := range reports[0].KeyValue {
			if _, put := (request{in: op.Input.(model.EtcdRequest)}).putOf(goMarker); put {
				reports[0].KeyValue[i].Return, made = op.Call+time.Minute.Nanoseconds(), made+1
			}
		}
		err := CheckCluster(row, variant, reports, story.stored)
		if want := "sent before the client was told of GO"; made != 1 || err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s, %d writes of GO: want an error with %q, got %v", variant, made, want, err)
		}
	}
}

// An update sent at the very microsecond in which the client was told of GO may have come first. So
// it is refused when it names the revision of the race. An older try that etcd refused is no part of
// the race, and does no harm.
func TestRow5AtTheMomentGOIsTold(t *testing.T) {
	row, err := rows.ClusterByNumber(5)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"newest": "sent before the client was told of GO", "older": ""} {
		story := newTale(fired.Break, "")
		story.put(Keep, "v1")
		story.put(webDeploy, "v1")
		from := story.mod[webDeploy]
		story.put(webDeploy, "v2")
		if name == "newest" {
			from = story.mod[webDeploy]
		}
		story.put(goMarker, "go")
		told := story.clock + time.Millisecond
		story.txn(story.second, webDeploy, from, clientv3.OpPut(webDeploy, "early"), false, told, told+1)
		story.race(webDeploy)
		story.put(Keep, LastValue)
		err := CheckCluster(row, fired.Break, story.reports(), story.stored)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("an update from the %s revision: want %q, got %v", name, want, err)
		}
	}
}

// GO may be the request that was sent before all others. It only took long.
func TestRow5WithGOAsTheFirstRequest(t *testing.T) {
	row, err := rows.ClusterByNumber(5)
	if err != nil {
		t.Fatal(err)
	}
	story := newTale(fired.Break, "")
	story.put(Keep, "v1")
	clusterTales[5](story)
	story.put(Keep, LastValue)
	reports := story.reports()
	for i, op := range reports[0].KeyValue {
		if _, put := (request{in: op.Input.(model.EtcdRequest)}).putOf(goMarker); put {
			reports[0].KeyValue[i].Call = 0
		}
	}
	if _, first := requestsOf(reports)[0].putOf(goMarker); !first {
		t.Fatal("GO is not the first request")
	}
	if err := CheckCluster(row, fired.Break, reports, story.stored); err != nil {
		t.Error(err)
	}
}

// The key of row 4 is the one that the table names, as in the other rows of a cluster.
func TestRow4OfAClusterTakesItsKeyFromTheTable(t *testing.T) {
	const other = "/registry/configmaps/default/other"
	row, err := rows.ClusterByNumber(4)
	if err != nil {
		t.Fatal(err)
	}
	row.Target = "CREATE:" + other
	for made, accepted := range map[string]bool{other: true, Ghost: false} {
		story := newTale(fired.Twin, "")
		story.put(Keep, "v1")
		story.put(made, "v1")
		story.put(Keep, LastValue)
		err := CheckCluster(row, fired.Twin, story.reports(), story.stored)
		if (err == nil) != accepted || err != nil && !strings.Contains(err.Error(), "the changes of "+other) {
			t.Errorf("%s created: %v", made, err)
		}
	}
}

// A message says which of the two tables the row is of. Those of milestone 2 keep their words.
func TestARefusalSaysWhichTableTheRowIsOf(t *testing.T) {
	err := tellCluster(t, 1, fired.Break, "no GO")
	if err == nil || !strings.HasPrefix(err.Error(), "cluster row 1: the changes of ") {
		t.Errorf("got %v", err)
	}
	reports, stored := tell(1, fired.Break, "another key deleted")
	err = Check(1, fired.Break, reports, stored)
	if want := "row 1: " + Ghost + " was deleted 0 times, want once"; err == nil || err.Error() != want {
		t.Errorf("got %v, want %q", err, want)
	}
}
