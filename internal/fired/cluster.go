package fired

import (
	"fmt"
	"slices"
	"strings"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// CheckCluster is CheckRow for a row of a cluster. The row says the flag, the target, the delay
// and the key of -after: a clean run's log names none of them.
func CheckCluster(log record.Log, row rows.ClusterRow, variant Variant) (Report, error) {
	if !slices.Contains([]Variant{Break, Twin, Clean}, variant) {
		return Report{}, fmt.Errorf("reading what is wanted of row %d, %q: want break, twin or clean",
			row.Number, variant)
	}
	typ, key, _ := strings.Cut(row.Target, ":")
	waits := row.After != ""
	switch {
	case waits && (row.Flag == record.FlagSkipChange || row.Flag == record.FlagDropCondition):
	case !waits && row.Flag == record.FlagEarlyProgress:
	case !waits && row.Flag == "":
		var err error
		if key, err = podOfTheRow(row); err != nil {
			return Report{}, err
		}
	default:
		return Report{}, fmt.Errorf("rule: there is a rule for this row of a cluster: row %d has the flag %q "+
			"and the key of -after %q", row.Number, row.Flag, row.After)
	}
	want := Want{Variant: variant, Target: row.Target, hold: row.Late, after: row.After, cluster: true}
	if variant == Twin {
		want.Late = row.Late
	}
	return check(log, row.Flag, sightings{typ: typ, key: key}, want)
}

// podOfTheRow is the key of the Pod that the row without a flag makes between the two stops. keep
// is there before every row.
func podOfTheRow(row rows.ClusterRow) (string, error) {
	var names []string
	for _, pod := range row.Pods {
		if pod.Name != "keep" {
			names = append(names, pod.Name)
		}
	}
	if len(names) != 1 || names[0] == "" {
		return "", fmt.Errorf("rule: a row without a flag names one Pod beside keep: row %d names %q",
			row.Number, names)
	}
	return "/registry/pods/default/" + names[0], nil
}
