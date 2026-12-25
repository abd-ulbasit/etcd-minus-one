package fired

import (
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// failed makes a call end Unavailable. Its answer left minus, but a client of gRPC is told the
// error of such a call, and not the answer.
func failed(stream int) edit {
	return closing(stream, func(c *record.Close) { c.Status, c.StatusIn = "Unavailable", "Unavailable" })
}

// cut is a list that got one part and then failed, so its last message is not the whole answer.
func cut(stream int, t float64, revision int64) edit {
	return both(add(listed(stream, t, revision)...), failed(stream))
}

// A call that ended with an error was not answered, confirmed or succeeded.
func TestACallThatFailedWasNotAnswered(t *testing.T) {
	late, other := "the late one and the client was told", "another update of the key was confirmed"
	create, after := "the call of a create", "began after the update was confirmed"
	noRead := "a get of the key began after"
	refusesRows(t, []planted{
		{"the late update failed", 5, Break, failed(4), late},
		{"the refused update failed", 5, Twin, failed(4), late},
		{"the other update failed", 5, Break, failed(5), other},
		{"the other update failed", 5, Twin, failed(5), other},
		{"one of the two updates failed", 5, Clean, failed(5), "two updates of the key"},
		{"the create failed", 6, Break, failed(3), create},
		{"the delete of minus failed", 6, Break, failed(4), "before the client was told"},
		{"the create failed", 6, Twin, failed(3), create},
		{"the create failed", 6, Clean, failed(3), create},
		{"the create failed", 7, Clean, failed(4), create},
		{"the lower get failed", 7, Break, both(at7(7, 8, 4), failed(6)), lower},
		{"the only list after the second stop was cut", 7, Twin, both(without1(6), cut(9, 7, 4)), twice},
		{"the own request was cut", 8, Break, failed(6), "what etcd answered to the own request"},
		{"the update failed", 9, Break, failed(4), after},
		{"the update failed", 9, Twin, failed(4), after},
		{"the update failed", 9, Clean, failed(4), noRead},
		{"the read at the old revision failed", 9, Break, failed(5), "the version before the update"},
		{"the held read failed", 9, Twin, failed(5), "the held read shows the update"},
		{"the read failed", 9, Clean, failed(5), noRead},
		{"the read never ended", 9, Clean, without(isClose(5)), noRead},
	})
}
