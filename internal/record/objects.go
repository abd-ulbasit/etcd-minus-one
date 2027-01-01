package record

import "fmt"

// The phases of a Pod.
const (
	PhasePending   = "Pending"
	PhaseRunning   = "Running"
	PhaseSucceeded = "Succeeded"
	PhaseFailed    = "Failed"
	PhaseUnknown   = "Unknown"
)

// Pod is a Pod as a list or a get showed it.
type Pod struct {
	Name    string `json:"name"`
	UID     string `json:"uid"`
	Version string `json:"version"`
	// Marks are the marks of the requests the Pod shows, sorted. [] means none.
	Marks        []string `json:"marks"`
	TemplateMark string   `json:"template_mark"` // "" for a Pod that shows no mark of a template
	Phase        string   `json:"phase"`
	Ready        bool     `json:"ready"`
	Deleting     bool     `json:"deleting"` // marked for deletion
}

// ClusterObject is a StatefulSet, Deployment or ConfigMap as a list or a get showed it.
// No other content of it is saved.
type ClusterObject struct {
	Name    string   `json:"name"`
	UID     string   `json:"uid"`
	Version string   `json:"version"`
	Marks   []string `json:"marks"`
	// Rollout is there for a StatefulSet and a Deployment, and nil for a ConfigMap.
	*Rollout
}

// Rollout is what only a StatefulSet and a Deployment have. Whoever writes the file writes 0
// for a number that Kubernetes leaves out.
type Rollout struct {
	Wanted             int64  `json:"wanted"`        // the replicas the spec asks for
	TemplateMark       string `json:"template_mark"` // "" when the template shows none
	Generation         int64  `json:"generation"`
	ObservedGeneration int64  `json:"observed_generation"` // this one and those below are from the status
	Replicas           int64  `json:"replicas"`
	ReadyReplicas      int64  `json:"ready_replicas"`
	UpdatedReplicas    int64  `json:"updated_replicas"`
}

// Pods is written as [] when there are none.
type Pods []Pod

// ClusterObjects is written as [] when there are none.
type ClusterObjects []ClusterObject

func (p Pods) MarshalJSON() ([]byte, error) { return list(p) }

func (o ClusterObjects) MarshalJSON() ([]byte, error) { return list(o) }

func (p *Pod) UnmarshalJSON(data []byte) error {
	type plain Pod
	_, err := strict(data, (*plain)(p),
		[]string{"name", "uid", "version", "marks", "template_mark", "phase", "ready", "deleting"})
	return err
}

func (o *ClusterObject) UnmarshalJSON(data []byte) error {
	type plain ClusterObject
	rollout := []string{"wanted", "template_mark", "generation", "observed_generation",
		"replicas", "ready_replicas", "updated_replicas"}
	found, err := strict(data, (*plain)(o), []string{"name", "uid", "version", "marks"}, rollout...)
	if err != nil {
		return err
	}
	return allOrNone(found, rollout, "a StatefulSet or Deployment needs its numbers and template_mark, all of them")
}

// A list that holds one name twice would leave a judge to pick one of the two.
func (p Pods) check() error {
	names := map[string]bool{}
	for _, pod := range p {
		if err := pod.check(); err != nil {
			return err
		}
		if names[pod.Name] {
			return fmt.Errorf("the Pod %q is there twice in a list", pod.Name)
		}
		names[pod.Name] = true
	}
	return nil
}

func (p Pod) check() error {
	err := first(
		notEmpty("name", p.Name), notEmpty("uid", p.UID), notEmpty("version", p.Version),
		checkMarks("a Pod", p.Marks),
		utf8Text("template_mark", p.TemplateMark),
		oneOf("phase", p.Phase, PhasePending, PhaseRunning, PhaseSucceeded, PhaseFailed, PhaseUnknown))
	if err != nil {
		return fmt.Errorf("in a Pod: %w", err)
	}
	return nil
}

func (o ClusterObjects) check(resource string) error {
	names := map[string]bool{}
	for _, object := range o {
		if err := object.check(resource); err != nil {
			return err
		}
		if names[object.Name] {
			return fmt.Errorf("the object %q is there twice in a list", object.Name)
		}
		names[object.Name] = true
	}
	return nil
}

func (o ClusterObject) check(resource string) error {
	configMap := resource == ResourceConfigMaps
	switch {
	case configMap && o.Rollout != nil:
		return fmt.Errorf("a ConfigMap has no numbers and no template_mark: %q", o.Name)
	case !configMap && o.Rollout == nil:
		return fmt.Errorf("%q of %s needs its numbers and template_mark", o.Name, resource)
	}
	err := first(notEmpty("name", o.Name), notEmpty("uid", o.UID), notEmpty("version", o.Version),
		checkMarks("an object", o.Marks))
	if err == nil && o.Rollout != nil {
		err = o.Rollout.check()
	}
	if err != nil {
		return fmt.Errorf("in an object: %w", err)
	}
	return nil
}

// Kubernetes sets generation to 1 when it creates the object. Every other number may be 0.
func (r Rollout) check() error {
	return first(
		utf8Text("template_mark", r.TemplateMark),
		atLeast("wanted", r.Wanted, 0), atLeast1("generation", r.Generation),
		atLeast("observed_generation", r.ObservedGeneration, 0), atLeast("replicas", r.Replicas, 0),
		atLeast("ready_replicas", r.ReadyReplicas, 0), atLeast("updated_replicas", r.UpdatedReplicas, 0))
}
