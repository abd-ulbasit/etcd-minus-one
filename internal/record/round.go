package record

import (
	"encoding/json"
	"fmt"
)

// Round is one round of our client: both lists, the gets, what the node runs, both lists again.
// Each part has its own times and its own ok, so that a judge can see what failed and when.
type Round struct {
	Start  int64 `json:"start"`
	End    int64 `json:"end"`
	Before Lists `json:"before"`
	After  Lists `json:"after"`
	Gets   Gets  `json:"gets"`
	// Node and Programs are there also when reading them failed: they then say so.
	Node     NodeReading    `json:"node"`
	Programs ProgramReading `json:"programs"`
}

// Lists are the two lists made at one time: the Pods, and the kind of the object of the row.
type Lists struct {
	Pods    PodList    `json:"pods"`
	Objects ObjectList `json:"objects"`
}

// Asked is when one get or list was asked and answered. Each has its own.
type Asked struct {
	Start int64  `json:"start"`
	End   int64  `json:"end"`
	OK    bool   `json:"ok"`
	Error string `json:"error"`
}

// PodList is one list of the Pods.
type PodList struct {
	Asked
	Items Pods `json:"items"`
}

// ObjectList is one list of StatefulSets, Deployments or ConfigMaps. It holds only the object of
// the row: the client saves no other, and the reader refuses one.
type ObjectList struct {
	Resource string `json:"resource"`
	Asked
	Items ClusterObjects `json:"items"`
}

// Get is one get. "Not found" is an answer: ok true and found false. A failed get has no found.
type Get struct {
	Resource string `json:"resource"`
	Name     string `json:"name"`
	Asked
	Found *bool `json:"found,omitempty"`
	// Pod or Object is there when found is true, by the resource.
	Pod    *Pod           `json:"pod,omitempty"`
	Object *ClusterObject `json:"object,omitempty"`
}

// Gets is written as [] when there are none.
type Gets []Get

func (g Gets) MarshalJSON() ([]byte, error) { return list(g) }

// list writes a list that has nothing as [], because null would read as "not recorded".
func list[T any](items []T) ([]byte, error) {
	if items == nil {
		return []byte("[]"), nil
	}
	return json.Marshal(items)
}

func (Round) kind() string { return "round" }

var asked = []string{"start", "end", "ok", "error"}

func (r *Round) UnmarshalJSON(data []byte) error {
	type plain Round
	_, err := strict(data, (*plain)(r), []string{"start", "end", "before", "after", "gets", "node", "programs"})
	return err
}

func (l *Lists) UnmarshalJSON(data []byte) error {
	type plain Lists
	_, err := strict(data, (*plain)(l), []string{"pods", "objects"})
	return err
}

func (l *PodList) UnmarshalJSON(data []byte) error {
	type plain PodList
	_, err := strict(data, (*plain)(l), append([]string{"items"}, asked...))
	return err
}

func (l *ObjectList) UnmarshalJSON(data []byte) error {
	type plain ObjectList
	_, err := strict(data, (*plain)(l), append([]string{"resource", "items"}, asked...))
	return err
}

func (g *Get) UnmarshalJSON(data []byte) error {
	type plain Get
	_, err := strict(data, (*plain)(g), append([]string{"resource", "name"}, asked...), "found", "pod", "object")
	return err
}

func (r Round) check() error {
	if err := first(r.Before.check(), r.After.check()); err != nil {
		return err
	}
	if r.Before.Objects.Resource != r.After.Objects.Resource {
		return fmt.Errorf("both object lists are of the same resource: %q and %q",
			r.Before.Objects.Resource, r.After.Objects.Resource)
	}
	return first(
		timeSet("start", r.Start), timeSet("end", r.End),
		r.checkGets(),
		r.Node.check(), r.Programs.check())
}

// checkGets wants what the client asks in every round: one get of the object of the row, and one of
// each Pod that the first list names. A Pod that only a later source names needs none. A Pod that a
// request of ours named and that no get asks for is not seen here, because the request is on
// another line: internal/cluster has to check it (issue 121).
func (r Round) checkGets() error {
	resource := r.Before.Objects.Resource
	got := map[[2]string]bool{}
	var objects []string // the names of the gets that are not of a Pod
	for _, get := range r.Gets {
		if err := get.check(); err != nil {
			return fmt.Errorf("in a get: %w", err)
		}
		if err := oneOf("resource", get.Resource, ResourcePods, resource); err != nil {
			return fmt.Errorf("in a get: %w", err)
		}
		if got[[2]string{get.Resource, get.Name}] {
			return fmt.Errorf("a get of %s %q is there twice", get.Resource, get.Name)
		}
		got[[2]string{get.Resource, get.Name}] = true
		if get.Resource != ResourcePods {
			objects = append(objects, get.Name)
		}
	}
	if len(objects) != 1 {
		return fmt.Errorf("a round has one get of the object of the row, not %d", len(objects))
	}
	return r.checkListed(got, objects[0])
}

func (r Round) checkListed(got map[[2]string]bool, object string) error {
	for _, pod := range r.Before.Pods.Items {
		if !got[[2]string{ResourcePods, pod.Name}] {
			return fmt.Errorf("no get of the Pod %q that the list before names", pod.Name)
		}
	}
	// Nothing else of this resource is saved, and of a ConfigMap we did not create, nothing at all.
	for _, items := range []ClusterObjects{r.Before.Objects.Items, r.After.Objects.Items} {
		for _, o := range items {
			if o.Name != object {
				return fmt.Errorf("the listed %q is not the object of the row, %q", o.Name, object)
			}
		}
	}
	return nil
}

func (l Lists) check() error {
	return first(l.Pods.check(), l.Objects.check())
}

func (a Asked) check() error {
	return first(timeSet("start", a.Start), timeSet("end", a.End), errorFitsOK(a.OK, a.Error))
}

// checkList also keeps a failed reading from looking like one that had something.
func (a Asked) checkList(items int) error {
	if !a.OK && items != 0 {
		return fmt.Errorf("a failed reading has no items: %d", items)
	}
	return a.check()
}

func (l PodList) check() error {
	if err := l.checkList(len(l.Items)); err != nil {
		return err
	}
	return l.Items.check()
}

func (l ObjectList) check() error {
	if err := first(
		oneOf("resource", l.Resource, ResourceConfigMaps, ResourceStatefulSets, ResourceDeployments),
		l.checkList(len(l.Items))); err != nil {
		return err
	}
	return l.Items.check(l.Resource)
}

// check does not check the resource against a list of values: its callers do.
func (g Get) check() error {
	if err := first(notEmpty("name", g.Name), g.Asked.check()); err != nil {
		return err
	}
	if g.OK != (g.Found != nil) {
		return fmt.Errorf("a get that was answered has found, a failed one has not: ok %v", g.OK)
	}
	found := g.Found != nil && *g.Found
	isPod := g.Resource == ResourcePods
	if (g.Pod != nil) != (found && isPod) || (g.Object != nil) != (found && !isPod) {
		return fmt.Errorf("a get has the Pod or the object that was found, by its resource, and nothing else")
	}
	switch {
	case g.Pod != nil:
		return first(g.Pod.check(), sameName(g.Name, g.Pod.Name))
	case g.Object != nil:
		return first(g.Object.check(g.Resource), sameName(g.Name, g.Object.Name))
	}
	return nil
}

func sameName(asked, shown string) error {
	if asked != shown {
		return fmt.Errorf("a get of %q shows %q", asked, shown)
	}
	return nil
}
