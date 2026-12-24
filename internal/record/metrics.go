package record

import (
	"fmt"
	"strconv"
)

// Metrics is metrics.jsonl: a first line per series, then one each time it changed.
type Metrics struct {
	Run   Run
	Lines []Metric // in the order of the file
}

// Metric is the value of one series of the API server at one time.
type Metric struct {
	T      int64  `json:"t"`
	Name   string `json:"name"`
	Labels string `json:"labels"` // as the API server prints them, sorted
	// Value is the text the API server printed. It is not a number here because JSON has
	// no NaN and no +Inf. A reader only accepts what strconv.ParseFloat reads.
	Value string `json:"value"`
}

func (Metric) kind() string { return "metric" }

func (m *Metric) UnmarshalJSON(data []byte) error {
	type plain Metric
	_, err := strict(data, (*plain)(m), []string{"t", "name", "labels", "value"})
	return err
}

func (m Metric) check(bool) error {
	if _, err := strconv.ParseFloat(m.Value, 64); err != nil {
		return fmt.Errorf("value %q is not a number: %w", m.Value, err)
	}
	return first(timeSet("t", m.T), notEmpty("name", m.Name), utf8Text("labels", m.Labels))
}
