package runfolder

// The logs of the API server: whose run each one is.

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"
)

// MaxFirstLine is the most that is held of a log of the API server. Its lines can be very long.
const MaxFirstLine = 256

// readServerLog returns the run ID on the first line of a log of the API server. It reads the
// rest too, to find a cut off .gz, and the log of another run behind this one. That other log is
// found only when it starts on a line of its own: after a last line without its end it is not.
func readServerLog(path string) (string, error) {
	log, err := Open(path)
	if err != nil {
		return "", err
	}
	defer log.Close()
	input := bufio.NewReaderSize(log, MaxFirstLine)
	// ReadSlice stops with ErrBufferFull instead of growing to hold a long line.
	line, err := input.ReadSlice('\n')
	switch {
	case err == io.EOF && len(line) == 0:
		return "", errors.New("the file is empty")
	case err != nil && err != io.EOF && !errors.Is(err, bufio.ErrBufferFull):
		return "", err
	}
	// Without its end the line may be too long, or the writing stopped in the middle of the ID.
	text, whole := strings.CutSuffix(string(line), "\n")
	id, found := strings.CutPrefix(text, "run ")
	if !whole || !found || id == "" {
		return "", fmt.Errorf("the first line is not \"run ID\" of at most %d bytes", MaxFirstLine)
	}
	return id, refuseLaterRunLine(input)
}

// refuseLaterRunLine reads a log from its second line to its end. A line "run WORD" there is
// the start of another log, so the file would count the signals of two runs for one.
func refuseLaterRunLine(input *bufio.Reader) error {
	number, atStart := 2, true
	for {
		piece, err := input.ReadSlice('\n')
		full := errors.Is(err, bufio.ErrBufferFull)
		if err != nil && err != io.EOF && !full {
			return err
		}
		// A line that does not fit is too long to be an ID line, and so is each piece of it.
		if atStart && !full {
			text := strings.TrimSuffix(string(piece), "\n")
			if word, found := strings.CutPrefix(text, "run "); found && len(strings.Fields(word)) == 1 {
				return fmt.Errorf("line %d is %q, and only the first line may be a \"run ID\" line", number, text)
			}
		}
		if err == io.EOF {
			return nil
		}
		atStart = !full
		if atStart {
			number++
		}
	}
}
