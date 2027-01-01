package agree

import (
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// The break of row 4 holds the change too. The create begins at 39 and ends at 40, so it is held until
// 41 at least. Whether watch 1 was ever told of it is no reason to refuse a break.
func TestBreakOfRow4ListsWhileTheChangeIsHeld(t *testing.T) {
	t.Parallel()
	const none = "no list began while minus held the create"
	listAt := func(from float64) func(*folder) {
		return func(f *folder) {
			f.editAnswers(startsAt(40.01), func(a *record.Answer) { a.Start, a.End = at(from), at(from)+100_000 })
		}
	}
	edit := func(change func(*record.Answer)) func(*folder) {
		return func(f *folder) { f.editAnswers(startsAt(40.01), change) }
	}
	for name, c := range map[string]struct {
		edit func(*folder)
		want string
	}{
		"as the create ends":        {listAt(40), ""},
		"just before the hold ends": {listAt(40.999), ""},
		"just as the hold ends":     {listAt(41), none},
		"before the create ended":   {listAt(39.9), none},
		"a list that failed":        {edit(func(a *record.Answer) { a.OK, a.Objects = false, record.Objects{} }), none},
		"a get and no list": {edit(func(a *record.Answer) {
			a.How, a.Name, a.Objects = record.HowGet, "keep", named(a.Objects, "keep")
		}), none},
		"a watch that never got it": {func(f *folder) {
			f.without(func(l record.ObservationLine) bool {
				w, ok := l.(record.Watch)
				return ok && w.Watch == 1 && w.Type == record.TypeAdded && w.Name == ghost
			})
		}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := goodRow(4, fired.Break, "id1")
			c.edit(f)
			if c.want == "" {
				accepted(t, f)
			} else if run := refused(t, f.write(t), c.want); run.judged || len(run.Refusals) != 1 {
				t.Errorf("want one reason and no judging: %q", run.Refusals)
			}
		})
	}
}
