package record

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"
)

// ReadLog reads minus.jsonl. Like the other readers it unzips a path that ends in ".gz".
func ReadLog(path string) (Log, error) {
	run, lines, err := readFile(path, MinusFile)
	log := Log{Run: run}
	for _, line := range lines {
		log.Lines = append(log.Lines, line.(LogLine))
	}
	return log, err
}

// ReadObservation reads observation.jsonl.
func ReadObservation(path string) (Observation, error) {
	run, lines, err := readFile(path, ObservationFile)
	observation := Observation{Run: run}
	for _, line := range lines {
		observation.Lines = append(observation.Lines, line.(ObservationLine))
	}
	return observation, err
}

// ReadMetrics reads metrics.jsonl.
func ReadMetrics(path string) (Metrics, error) {
	run, lines, err := readFile(path, MetricsFile)
	metrics := Metrics{Run: run}
	for _, line := range lines {
		metrics.Lines = append(metrics.Lines, line.(Metric))
	}
	return metrics, err
}

// ReadCluster reads cluster.jsonl.
func ReadCluster(path string) (Cluster, error) {
	run, lines, err := readFile(path, ClusterFile)
	cluster := Cluster{Run: run}
	for _, line := range lines {
		cluster.Lines = append(cluster.Lines, line.(ClusterLine))
	}
	return cluster, err
}

// ReadAlerts reads alerts.jsonl.
func ReadAlerts(path string) (Alerts, error) {
	run, lines, err := readFile(path, AlertsFile)
	alerts := Alerts{Run: run}
	for _, line := range lines {
		alerts.Lines = append(alerts.Lines, line.(Reading))
	}
	return alerts, err
}

// readFile returns no lines at all with an error, so that half a file cannot be used by mistake.
func readFile(path string, f File) (Run, []Line, error) {
	input, err := open(path)
	if err != nil {
		return Run{}, nil, err
	}
	defer input.Close()
	return read(input, path, f)
}

// open gives the bytes of a file, unzipped if its path ends in ".gz".
func open(path string) (io.ReadCloser, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("reading a record: %w", err)
	}
	if !strings.HasSuffix(path, ".gz") {
		return file, nil
	}
	unzipped, err := gzip.NewReader(file)
	if err != nil {
		file.Close()
		return nil, fmt.Errorf("unzipping %s: %w", path, err)
	}
	return struct {
		io.Reader
		io.Closer
	}{unzipped, file}, nil
}

// read reads one file of kind f. The name is only for errors.
func read(r io.Reader, name string, f File) (Run, []Line, error) {
	var run Run
	var lines []Line
	var checker *lineChecker
	input := bufio.NewReader(r)
	for number := 1; ; number++ {
		fail := func(err error) (Run, []Line, error) {
			return Run{}, nil, fmt.Errorf("%s:%d: %w", name, number, err)
		}
		data, err := input.ReadBytes('\n')
		switch {
		case err == io.EOF && len(data) == 0:
			return fail(errors.New("no end line"))
		case err == io.EOF:
			return fail(errors.New("the line is cut off: no newline"))
		case err != nil:
			return fail(err)
		}
		line, err := parseLine(data)
		if err != nil {
			return fail(err)
		}
		if number == 1 {
			var ok bool
			if run, ok = line.(Run); !ok {
				return fail(errors.New(`the first line must be "run"`))
			}
			if err := checkRun(f, run); err != nil {
				return fail(err)
			}
			checker = newLineChecker()
			continue
		}
		if end, ok := line.(End); ok {
			if end.Lines != number-1 {
				return fail(fmt.Errorf("the end line says %d lines came before it, not %d", end.Lines, number-1))
			}
			if err := atEOF(input); err != nil {
				return Run{}, nil, fmt.Errorf("%s:%d: %w", name, number+1, err)
			}
			return run, lines, nil
		}
		body, ok := line.(Line)
		if !ok || !f.takes(body) {
			return fail(errors.New("this kind of line does not belong here"))
		}
		if err := checker.check(body); err != nil {
			return fail(err)
		}
		lines = append(lines, body)
	}
}

// atEOF also makes gzip check its checksum, which it only does when read to the end.
func atEOF(input *bufio.Reader) error {
	_, err := input.ReadByte()
	switch err {
	case io.EOF:
		return nil
	case nil:
		return errors.New("something after the end line")
	}
	return err
}

// parseLine returns a Run, an End or one of the body lines, by the "kind" field.
func parseLine(data []byte) (any, error) {
	if !utf8.Valid(data) {
		return nil, errors.New("not UTF-8")
	}
	if loneSurrogate(data) {
		return nil, errors.New(`a \u escape for half a surrogate pair`)
	}
	found, err := fields(bytes.TrimSpace(data))
	if err != nil {
		return nil, err
	}
	var kind string
	if err := json.Unmarshal(found["kind"], &kind); err != nil {
		return nil, fmt.Errorf(`missing field "kind": %w`, err)
	}
	delete(found, "kind")
	rest, err := json.Marshal(found)
	if err != nil {
		return nil, err
	}
	switch kind {
	case "run":
		return decode[Run](rest)
	case "end":
		return decode[End](rest)
	case "open":
		return decode[Open](rest)
	case "message":
		return decode[Message](rest)
	case "close":
		return decode[Close](rest)
	case "write":
		return decode[Write](rest)
	case "answer":
		return decode[Answer](rest)
	case "watch":
		return decode[Watch](rest)
	case "restart":
		return decode[Restart](rest)
	case "outage":
		return decode[Outage](rest)
	case "metric":
		return decode[Metric](rest)
	case "request":
		return decode[Request](rest)
	case "round":
		return decode[Round](rest)
	case "pair":
		return decode[Pair](rest)
	case "step":
		return decode[Step](rest)
	case "reading":
		return decode[Reading](rest)
	}
	return nil, fmt.Errorf("unknown kind %q", kind)
}

// decode returns the value, not a pointer, so a type switch on the lines names the plain types.
func decode[T any](data []byte) (any, error) {
	var value T
	err := json.Unmarshal(data, &value)
	return value, err
}
