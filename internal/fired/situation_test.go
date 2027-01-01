package fired

import (
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// The twin of row 1 meets the situation of its break: something later waited behind the delete.
func TestSkipTwinNeedsALaterMessage(t *testing.T) {
	waited := "waited behind the held one"
	later := func(m record.Message) edit { return replace(1, 4, sentAt(m, 7.001)) }
	refusesRows(t, []planted{
		{"the later message came after the release", 1, Twin, arrives(1, 4, 7.5, 7.5), waited},
		{"no later message", 1, Twin, drop(1, 4), waited},
		{"only an older change", 1, Twin, later(answer(1, 4, 5.1, 6, ghostPut)), waited},
		{"a newer change for another watch", 1, Twin,
			later(watchID(answer(1, 4, 5.1, 6, keepPut), 1)), waited},
		{"only an empty answer that may be to a cancel", 1, Twin, later(answer(1, 4, 5.1, 6)), waited},
		{"progress below the revision", 1, Twin, later(answer(1, 4, 5.1, 4)), waited},
		{"progress of another watch", 1, Twin, both(later(watchID(answer(1, 4, 5.1, 6), 1)),
			add(sentAt(watchID(answer(1, 5, 8, 7, keepPut), 1), 8))), waited},
		{"progress ahead of the delete", 1, Twin, both(drop(1, 4), replace(1, 2, answer(1, 2, 2, 5))), waited},
		{"a change of the same revision", 1, Twin,
			later(answer(1, 4, 5.1, 4, change2(record.EventPut, keep, 5, 2))), waited},
		{"behind a delete that is not marked held", 1, Twin, both(drop(1, 4), did(2, 2, ""),
			add(sentAt(answer(2, 3, 6.5, 6, keepPut), 7.001))), waited},
		{"never sent", 1, Twin, both(change(1, 4, unsent), add(closedAt(1, 7.5))), waited},
		{"a mark of row 3", 1, Break, both(did(1, 4, record.DidDoubled)), "another row's flag"},
		{"a mark of row 9", 1, Twin, both(did(1, 4, record.DidAltered)), "another row's flag"},
		{"a mark of row 2", 1, Clean, both(did(1, 3, record.DidSwapped)), "another row's flag"},
		{"held for 1.9 seconds", 1, Twin, both(sent(1, 3, 6.9), sent(1, 4, 6.9)), "the first watch"},
		{"held for 3.1 seconds", 1, Twin, both(sent(1, 3, 8.1), sent(1, 4, 8.1)), "sent less than 3s"},
	})
	accepts(t, []planted{
		{"progress at the revision", 1, Twin, both(later(answer(1, 4, 5.1, 5)),
			add(sentAt(answer(1, 5, 8, 6, keepPut), 8))), ""},
		{"progress for all watches", 1, Twin, later(watchID(answer(1, 4, 5.1, 5), -1)), ""},
	})
}

func TestCleanRunsOfTheRows(t *testing.T) {
	for number := range goodRows {
		refusesRows(t, []planted{
			{"the flag did something", number, Clean, did(1, 2, record.DidHeld), "did is empty"},
		})
	}
	refusesRows(t, []planted{
		{"the update never sent", 2, Clean,
			both(add(closedAt(1, 6)), change(1, 3, unsent), change(1, 4, unsent)), "got the change"},
		{"no update, only the create", 2, Clean, both(drop(1, 4), drop(1, 3)), "the target was seen"},
		{"no create, only an update", 3, Clean, replace(1, 2, answer(1, 2, 2, 5, updated)),
			"the target was seen"},
	})
}

func TestCheckRowRefuses(t *testing.T) {
	for name, c := range map[string]struct {
		row     int
		variant Variant
		format  int
		rule    string
	}{
		"an unknown variant":            {2, "row", record.Format2, "break, twin or clean"},
		"no format":                     {2, Clean, 0, "format 0, not 2"},
		"no format, row 1":              {1, Clean, 0, "format 0, not 2"},
		"format 3":                      {2, Clean, 3, "format 3, not 2"},
		"another row's flag and target": {3, Break, record.Format2, "flag, target and delay"},
	} {
		l := swapBreak()
		l.Run.Format = c.format
		_, err := CheckRow(l, row(c.row), c.variant)
		if err == nil || !strings.Contains(err.Error(), c.rule) {
			t.Errorf("%s: want %q, got %v", name, c.rule, err)
		}
	}
}

// Every row of the table is checked. A flag that no row has is not.
func TestCheckRowRefusesAnUnknownFlag(t *testing.T) {
	unknown := row(2)
	unknown.Flag = "drop-everything"
	_, err := CheckRow(swapBreak(), unknown, Break)
	if err == nil || !strings.Contains(err.Error(), "not checked yet") {
		t.Errorf("want refusal, got %v", err)
	}
}

// Rows 1 and 3 mark nothing that may leave early.
func TestHidAndDoubledKeepTheOrder(t *testing.T) {
	// A hid message behind the change leaves before the message that brought the change.
	refusesRows(t, []planted{
		{"a hid message overtook", 1, Break, both(arrives(2, 2, 5.2, 6), add(watchID(sentAt(hidden(
			answer(2, 3, 5.3, 6, ghostDelete, keepPut)), 5.4), 1))), "order on a stream"},
	})
}

// The delay of a twin is the one of its row, whatever its log says.
func TestTwinHasTheDelayOfItsRow(t *testing.T) {
	for _, number := range []int{2, 3, 4, 5, 6, 8, 9} {
		for _, late := range []int64{0, 1_000_000} {
			l := goodRows[number][Twin]()
			l.Run.Setting.LateUS = late
			_, err := CheckRow(l, row(number), Twin)
			if err == nil || !strings.Contains(err.Error(), "flag, target and delay") {
				t.Errorf("row %d, late_us %d: want refusal, got %v", number, late, err)
			}
		}
	}
}
