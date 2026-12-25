package noticed

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
)

// A klog line: level, month and day, time, thread number, then "file:line] message".
var klogLine = regexp.MustCompile(`^([IWEF])(\d{4} \d\d:\d\d:\d\d\.\d{6}) +\d+ (.*)`)

// What differs between two runs of the same line: UUIDs, addresses, digests, then any digits.
var (
	// No word boundary around a UUID: the API server writes one right after "_".
	uuids     = regexp.MustCompile(`(?i)[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	addresses = regexp.MustCompile(`\b0x[0-9a-f]+\b`)
	words     = regexp.MustCompile(`\b[0-9a-f]{8,}\b`)
	digits    = regexp.MustCompile(`[0-9]+`)
)

// plain takes out of a message what may differ between two runs that saw the same thing.
func plain(message string) string {
	message = uuids.ReplaceAllString(message, "#")
	message = addresses.ReplaceAllString(message, "#")
	// A digest is hex and as often letters as digits. A word like "deadbeef" without a digit stays.
	message = words.ReplaceAllStringFunc(message, func(word string) string {
		if digits.MatchString(word) {
			return "#"
		}
		return word
	})
	return digits.ReplaceAllString(message, "#")
}

// addLogLines adds the warning, error and fatal lines of the window.
func addLogLines(set Set, w Window, log io.Reader) error {
	oldest, newest, err := eachLine(log, w.From, func(t int64, level, message string) {
		if level != "I" && t >= w.From && t <= w.To {
			set[Signal{Kind: LogLine, Name: level + " " + plain(message)}] = true
		}
	})
	if err != nil {
		return err
	}
	return covers(w, oldest, newest)
}

// Span returns the times of the oldest and the newest klog line of a log, in microseconds since
// 1970. near picks the year, which klog does not write.
func Span(log io.Reader, near int64) (oldest, newest int64, err error) {
	oldest, newest, err = eachLine(log, near, func(int64, string, string) {})
	if err == nil && oldest == 0 {
		err = errNoHeader
	}
	return oldest, newest, err
}

var errNoHeader = errors.New("no log line with a klog header")

// eachLine gives every line with a klog header to found, and returns the oldest and newest time.
// Both are 0 when there is no such line.
func eachLine(log io.Reader, near int64, found func(t int64, level, message string)) (int64, int64, error) {
	// Not a bufio.Scanner: it gives up on a long line, and the API server writes long ones.
	input := bufio.NewReader(log)
	var oldest, newest int64
	for {
		text, err := input.ReadString('\n')
		if err != nil && err != io.EOF {
			return 0, 0, err
		}
		if parts := klogLine.FindStringSubmatch(strings.TrimRight(text, "\r\n")); parts != nil {
			t, timeErr := logTime(parts[2], near)
			if timeErr != nil {
				return 0, 0, timeErr
			}
			if oldest == 0 || t < oldest {
				oldest = t
			}
			newest = max(newest, t)
			found(t, parts[1], parts[3])
		}
		if err == io.EOF {
			return oldest, newest, nil
		}
	}
}

// covers refuses a log that is cut off, is of another run, or was written in another time zone.
// No zone is less than an hour from UTC, so a wrong one moves a whole run past one of these.
func covers(w Window, oldest, newest int64) error {
	switch {
	case oldest == 0:
		return errNoHeader
	case oldest > w.From:
		return fmt.Errorf("the log starts after the %s (was the API server run with TZ=UTC?)", w.Change)
	case newest < w.To:
		return fmt.Errorf("the log ends before the restart (was the API server run with TZ=UTC?)")
	}
	return nil
}

// logTime reads "1223 13:14:15.123456" as UTC. klog writes no year, so it is the one that puts
// the line closest to near.
func logTime(stamp string, near int64) (int64, error) {
	year := time.UnixMicro(near).UTC().Year()
	var best time.Time
	for _, y := range []int{year - 1, year, year + 1} {
		t, err := time.Parse("2006 0102 15:04:05.000000", fmt.Sprintf("%d %s", y, stamp))
		if err != nil {
			continue // 0229 is a date in some years only
		}
		if best.IsZero() || abs(t.UnixMicro()-near) < abs(best.UnixMicro()-near) {
			best = t
		}
	}
	if best.IsZero() {
		return 0, fmt.Errorf("log time %q is not a date", stamp)
	}
	return best.UnixMicro(), nil
}

func abs(n int64) int64 { return max(n, -n) }
