package runshape

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.etcd.io/etcd/tests/v3/robustness/model"
	"go.etcd.io/etcd/tests/v3/robustness/report"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// CheckCluster is Check for a row of a cluster. Rows 1 and 5 have another part there than in
// milestone 2: the object is written before and after GO, which -after of minus waits for.
func CheckCluster(
	row rows.ClusterRow, variant fired.Variant, reports []report.ClientReport, stored []model.EtcdRequest,
) error {
	rule, err := clusterShape(row)
	if err != nil {
		return err
	}
	return check(fmt.Sprintf("cluster row %d", row.Number), rule, variant, reports, stored)
}

func clusterShape(row rows.ClusterRow) (func(view) error, error) {
	_, key, _ := strings.Cut(row.Target, ":")
	switch row.Number {
	case 1:
		return func(h view) error { return h.wantAroundMarker(key, row.After, 2, 3) }, nil
	case 4:
		return func(h view) error { return h.wantChangesOf(key, "create") }, nil
	case 5:
		return func(h view) error { return h.raceAfterMarker(key, row.After) }, nil
	case 7:
		made, err := row.PodKey()
		if err != nil {
			return nil, err
		}
		return func(h view) error { return restored(h, made) }, nil
	}
	return nil, fmt.Errorf("row %d of a cluster has no rule for its traffic", row.Number)
}

// wantAroundMarker wants the key created, updated before times, then the marker created, then the
// key updated after times. Updates before the marker are those that -after must leave alone. More
// than one after it is what shows that the later ones pass.
func (h view) wantAroundMarker(key, marker string, before, after int) error {
	var got []string
	for _, event := range h.changes {
		switch event.Key {
		case key:
			got = append(got, kinds([]model.PersistedEvent{event})...)
		case marker:
			got = append(got, "GO "+kinds([]model.PersistedEvent{event})[0])
		}
	}
	want := slices.Concat([]string{"create"}, slices.Repeat([]string{"update"}, before),
		[]string{"GO create"}, slices.Repeat([]string{"update"}, after))
	if !slices.Equal(got, want) {
		return fmt.Errorf("the changes of %s and GO are %q, want %q", key, got, want)
	}
	return nil
}

// raceAfterMarker is row 5: one update, GO, and then the two updates from the revision of that
// update. From an older one the object would have changed without any race, and the name would fit
// all the same. Both must be sent after the client was told of GO, or -after may pass over the one
// that it should take.
func (h view) raceAfterMarker(key, marker string) error {
	if err := h.wantAroundMarker(key, marker, 1, 2); err != nil {
		return err
	}
	made := slices.IndexFunc(h.requests, func(r request) bool { return r.wrote(marker) })
	if made < 0 {
		return errors.New("no client was told that GO was created")
	}
	told, before := h.requests[made].ret, h.changesOf(key)[1].Revision
	for _, r := range h.requests {
		if _, put := r.putOf(key); put && r.from() == before && r.call <= told {
			return fmt.Errorf("an update of %s from revision %d was sent before the client was told of GO",
				key, before)
		}
	}
	from, err := h.checkRace(key, told)
	if err == nil && from != before {
		err = fmt.Errorf("the two updates start from revision %d, want %d, that of the update before GO",
			from, before)
	}
	return err
}
