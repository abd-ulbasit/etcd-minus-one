package record

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
)

// Writer writes one file. It may be used from several goroutines.
type Writer struct {
	mu    sync.Mutex
	out   io.Writer
	file  File
	lines int
	check *lineChecker
	err   error // once set, nothing more is written, above all not the end line
}

// NewWriter writes the run line. Each line reaches out in one call to Write as soon as it is
// added, so out must not buffer: what a killed program wrote is then there, without an end line.
func NewWriter(out io.Writer, f File, run Run) (*Writer, error) {
	if err := checkRun(f, run); err != nil {
		return nil, fmt.Errorf("writing the run line of run %q: %w", run.ID, err)
	}
	w := &Writer{out: out, file: f, check: newLineChecker(run)}
	w.put(run)
	return w, w.err
}

// Add writes one line of the body. A line that the reader would refuse is an error, and it
// stops the writer: the file would have a hole where that line belongs.
// An error message that is not UTF-8 is not refused: the odd bytes are replaced.
func (w *Writer) Add(line Line) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.err != nil {
		return w.err
	}
	if !w.file.takes(line) {
		w.err = fmt.Errorf("adding a line: a %T does not belong in this file", line)
		return w.err
	}
	if err := w.check.check(line); err != nil {
		w.err = fmt.Errorf("adding a %s line %+v: %w", line.kind(), line, err)
		return w.err
	}
	w.put(line)
	return w.err
}

// End writes the last line. Call it only when nothing is missing from the file.
// It does not close what NewWriter was given.
func (w *Writer) End() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.err != nil {
		return w.err
	}
	w.put(End{Lines: w.lines})
	if w.err != nil {
		return w.err
	}
	w.err = errors.New("the end line is already written")
	return nil
}

func (w *Writer) put(line interface{ kind() string }) {
	data, err := json.Marshal(line)
	if err == nil {
		// Every line is a struct with fields, so there is always a "{" to put the kind after.
		data = append([]byte(`{"kind":"`+line.kind()+`",`), data[1:]...)
		_, err = w.out.Write(append(data, '\n'))
	}
	if err != nil {
		w.err = fmt.Errorf("writing a %s line: %w", line.kind(), err)
		return
	}
	w.lines++
}
