package fits

// The two texts that a job writes: what lab/cluster/run.sh printed, and the samples of the machine.

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
)

// The line that run.sh prints when a cluster is made.
var upLine = regexp.MustCompile(`(?m)^row([1457])-(break|twin|clean): the cluster done in ([0-9]{1,9})s$`)

// Ups reads how long making each cluster took. Of two lines about one run the longer counts.
func Ups(log string) map[Wanted]time.Duration {
	ups := map[Wanted]time.Duration{}
	for _, found := range upLine.FindAllStringSubmatch(log, -1) {
		// The pattern lets only digits through, and so few that they are a number.
		row, _ := strconv.Atoi(found[1])
		took, _ := strconv.Atoi(found[3])
		w := Wanted{row, fired.Variant(found[2])}
		ups[w] = max(ups[w], time.Duration(took)*time.Second)
	}
	return ups
}

// Machine is the least free memory and disk of all samples, in bytes.
type Machine struct {
	Samples      int
	Memory, Disk uint64
}

// ParseMachine reads lines of two numbers, the free memory and the free disk in KiB. A line that is
// not that, and a text without a line, is an error: a sampler that broke must not look like room.
func ParseMachine(text string) (Machine, error) {
	m := Machine{Memory: math.MaxUint64, Disk: math.MaxUint64}
	for line := range strings.Lines(text) {
		fields := strings.Fields(line)
		var kib [2]uint64
		var err error
		if len(fields) != len(kib) {
			return Machine{}, fmt.Errorf("sample %d: want free memory and free disk in KiB, found %q", m.Samples+1, line)
		}
		for i := range kib {
			if kib[i], err = strconv.ParseUint(fields[i], 10, 50); err != nil { // 50 bits: bytes still fit
				return Machine{}, fmt.Errorf("sample %d: %w", m.Samples+1, err)
			}
		}
		m.Samples++
		m.Memory, m.Disk = min(m.Memory, kib[0]*1024), min(m.Disk, kib[1]*1024)
	}
	if m.Samples == 0 {
		return Machine{}, fmt.Errorf("there is no sample of the machine")
	}
	return m, nil
}

func (m Machine) line() string {
	return fmt.Sprintf("machine, %d samples: at least %.2f GB of memory and %.2f GB of disk free",
		m.Samples, float64(m.Memory)/1e9, float64(m.Disk)/1e9)
}

func (m Machine) over() []string {
	var over []string
	if m.Memory < minMemory {
		over = append(over, "2 GB of memory free")
	}
	if m.Disk < minDisk {
		over = append(over, "5 GB of disk free")
	}
	return over
}
