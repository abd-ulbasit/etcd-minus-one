package storejudge

// A saved run is a folder:
//
//	clients/         what each client asked and saw, in the format of etcd's report package
//	requests.jsonl   the requests read from etcd's log, one JSON object per line
//	result.json      which run this is and the name the checker gave

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"go.etcd.io/etcd/tests/v3/robustness/model"
	"go.etcd.io/etcd/tests/v3/robustness/report"
	"go.uber.org/zap"
)

const (
	clientsDir   = "clients"
	requestsFile = "requests.jsonl"
	resultFile   = "result.json"
)

// Run says which run a result belongs to.
type Run struct {
	ID     string `json:"run"`
	Part   string `json:"part"` // always "A" here
	Commit string `json:"commit"`
}

type summary struct {
	Run
	Name string `json:"name"`
}

func (s summary) check() error {
	if s.ID == "" || s.Commit == "" || s.Name == "" {
		return fmt.Errorf("run, commit and name must not be empty: %+v", s)
	}
	if s.Part != "A" {
		return fmt.Errorf(`part must be "A", got %q`, s.Part)
	}
	return nil
}

// Saved is a run read back from its folder.
type Saved struct {
	Run
	Name     string
	Reports  []report.ClientReport
	Requests []model.EtcdRequest
}

// Save writes what was judged into dir, which must be new or empty. It then reads the folder back, judges
// it again and compares what it holds, because etcd's writer does not report a failed write.
func Save(dir string, run Run, reports []report.ClientReport, stored []model.EtcdRequest, result Result) error {
	sum := summary{run, result.Name}
	if err := sum.check(); err != nil {
		return fmt.Errorf("saving to %s: %w", dir, err)
	}
	// etcd's writer deletes the folder it is given, so make sure there is nothing to lose.
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("saving to %s: %w", dir, err)
	}
	if len(entries) > 0 {
		return fmt.Errorf("saving to %s: the folder is not empty", dir)
	}
	if err := write(dir, sum, reports, stored); err != nil {
		return fmt.Errorf("saving to %s: %w", dir, err)
	}
	if err := readBack(dir, reports, stored, result); err != nil {
		// Without result.json the folder cannot be loaded, so nobody judges what is known to be wrong.
		return errors.Join(err, os.Remove(filepath.Join(dir, resultFile)))
	}
	return nil
}

// readBack wants the folder to hold everything it was given and to be judged the same.
func readBack(dir string, reports []report.ClientReport, stored []model.EtcdRequest, result Result) error {
	saved, err := Load(dir)
	if err != nil {
		return fmt.Errorf("reading back %s: %w", dir, err)
	}
	again, err := Judge(saved.Reports, saved.Requests)
	if err != nil {
		return fmt.Errorf("reading back %s: %w", dir, err)
	}
	if again != result {
		return fmt.Errorf("%s is judged differently from what was to be saved:\n%s", dir, again)
	}
	given, err := contents(reports, stored)
	if err != nil {
		return fmt.Errorf("reading back %s: %w", dir, err)
	}
	found, err := contents(saved.Reports, saved.Requests)
	if err != nil {
		return fmt.Errorf("reading back %s: %w", dir, err)
	}
	if !bytes.Equal(given, found) {
		return fmt.Errorf("%s: what is read back differs from what was to be saved", dir)
	}
	return nil
}

// contents writes out a run in one fixed form, so that two can be compared.
func contents(reports []report.ClientReport, stored []model.EtcdRequest) ([]byte, error) {
	sorted := slices.Clone(reports)
	slices.SortStableFunc(sorted, func(a, b report.ClientReport) int { return cmp.Compare(a.ClientID, b.ClientID) })
	var values []any
	for _, r := range sorted {
		values = append(values, r.ClientID)
		for _, operation := range r.KeyValue {
			operation.Metadata = nil // loading fills it with a copy of the output
			values = append(values, operation)
		}
		for _, watch := range r.Watch {
			values = append(values, watch)
		}
	}
	for _, request := range stored {
		values = append(values, request)
	}
	return json.Marshal(values)
}

// write puts result.json last, so that a folder left half written cannot be loaded. Save removes it again
// if the folder does not read back as it should.
func write(dir string, sum summary, reports []report.ClientReport, stored []model.EtcdRequest) error {
	clients, err := report.NewTestReport(zap.NewNop(), filepath.Join(dir, clientsDir), nil, nil)
	if err != nil {
		return err
	}
	clients.SetClientReports(slices.Clone(reports)) // it sorts the slice it is given
	if err := clients.SaveEtcdData(); err != nil {
		return err
	}
	var lines bytes.Buffer
	encoder := json.NewEncoder(&lines)
	for _, request := range stored {
		if err := encoder.Encode(request); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(dir, requestsFile), lines.Bytes(), 0o600); err != nil {
		return err
	}
	last, err := json.Marshal(sum)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, resultFile), append(last, '\n'), 0o600)
}

// Load reads a folder written by Save.
func Load(dir string) (Saved, error) {
	sum, err := loadSummary(filepath.Join(dir, resultFile))
	if err != nil {
		return Saved{}, fmt.Errorf("loading %s: %w", dir, err)
	}
	requests, err := decodeAll[model.EtcdRequest](filepath.Join(dir, requestsFile))
	if err != nil {
		return Saved{}, fmt.Errorf("loading %s: %w", dir, err)
	}
	reports, err := report.LoadClientReports(filepath.Join(dir, clientsDir))
	if err != nil {
		return Saved{}, fmt.Errorf("loading %s: %w", dir, err)
	}
	if len(reports) == 0 {
		return Saved{}, fmt.Errorf("loading %s: no client reports", dir)
	}
	if err := checkRequests(reports, requests); err != nil {
		return Saved{}, fmt.Errorf("loading %s: %w", dir, err)
	}
	return Saved{Run: sum.Run, Name: sum.Name, Reports: reports, Requests: requests}, nil
}

func loadSummary(path string) (summary, error) {
	var sum summary
	values, err := decodeAll[summary](path)
	if err != nil {
		return sum, err
	}
	if len(values) != 1 {
		return sum, fmt.Errorf("%s: want one result, got %d", path, len(values))
	}
	if err := values[0].check(); err != nil {
		return sum, fmt.Errorf("%s: %w", path, err)
	}
	return values[0], nil
}

// decodeAll reads every JSON value in a file and refuses fields it does not know.
func decodeAll[T any](path string) ([]T, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	var values []T
	for {
		var value T
		if err := decoder.Decode(&value); errors.Is(err, io.EOF) {
			return values, nil
		} else if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		values = append(values, value)
	}
}

// JudgeSaved judges a saved run again and refuses it if the name is no longer the one that was saved.
func JudgeSaved(dir string) (Result, error) {
	saved, err := Load(dir)
	if err != nil {
		return Result{}, err
	}
	result, err := Judge(saved.Reports, saved.Requests)
	if err != nil {
		return Result{}, fmt.Errorf("judging %s: %w", dir, err)
	}
	if result.Name != saved.Name {
		return Result{}, fmt.Errorf("judging %s: it was saved as %q, but is now:\n%s", dir, saved.Name, result)
	}
	return result, nil
}
