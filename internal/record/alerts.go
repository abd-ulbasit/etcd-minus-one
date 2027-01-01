package record

import "fmt"

// The states of an alert, as Prometheus names them.
const (
	AlertPending = "pending"
	AlertFiring  = "firing"
)

// Alerts is alerts.jsonl: what Prometheus said about alerts.
type Alerts struct {
	Run   Run
	Lines []Reading // in the order of the file
}

// Reading is what was true at one time.
type Reading struct {
	T int64 `json:"t"`
	// Data says whether there was a value for the Pod keep. Without one, no alert is no answer.
	Data   bool      `json:"data"`
	Alerts AlertList `json:"alerts"`
}

// Alert is one alert. Object is what it is about.
type Alert struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Object string `json:"object"`
}

// AlertList is the alerts of a reading, pending ones too. It is written as [] when there are none.
type AlertList []Alert

func (a AlertList) MarshalJSON() ([]byte, error) { return list(a) }

func (Reading) kind() string { return "reading" }

func (r *Reading) UnmarshalJSON(data []byte) error {
	type plain Reading
	_, err := strict(data, (*plain)(r), []string{"t", "data", "alerts"})
	return err
}

func (a *Alert) UnmarshalJSON(data []byte) error {
	type plain Alert
	_, err := strict(data, (*plain)(a), []string{"name", "state", "object"})
	return err
}

func (r Reading) check() error {
	for _, a := range r.Alerts {
		err := first(notEmpty("name", a.Name), oneOf("state", a.State, AlertPending, AlertFiring),
			notEmpty("object", a.Object))
		if err != nil {
			return fmt.Errorf("in an alert: %w", err)
		}
	}
	return timeSet("t", r.T)
}
