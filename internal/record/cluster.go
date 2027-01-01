package record

import "fmt"

// The values of the fields of cluster.jsonl. The ops of a request are those of a write.
const (
	ResourcePods         = "pods"
	ResourceConfigMaps   = "configmaps"
	ResourceStatefulSets = "statefulsets"
	ResourceDeployments  = "deployments"

	// The values of Step.What.
	StepAPIServer = "apiserver"
	StepKubelet   = "kubelet"
)

// Cluster is cluster.jsonl: what our client in the node asked and saw.
type Cluster struct {
	Run   Run
	Lines []ClusterLine // in the order of the file
}

// ClusterLine is a Request, a Round, a Pair, a Step or an Outage.
type ClusterLine interface {
	Line
	inCluster()
}

// Request is one change our client asked for. Resource is what Kubernetes calls the kind of
// an object: "kind" is taken, it names the type of the line.
type Request struct {
	Start    int64  `json:"start"`
	End      int64  `json:"end"`
	Who      string `json:"who"` // which of our clients asked
	Op       string `json:"op"`
	Resource string `json:"resource"`
	Name     string `json:"name"`
	// Mark is what this request adds to the object. A delete adds none.
	Mark    string `json:"mark,omitempty"`
	OK      bool   `json:"ok"`
	Version string `json:"version"` // "" when the API returned none
	Error   string `json:"error"`
}

// Pair is the get and the list that both succeeded after an outage.
type Pair struct {
	Outage string  `json:"outage"` // the what of the outage line
	Get    Get     `json:"get"`
	List   PodList `json:"list"`
}

// Step says when a program was restarted to look for healing, and when it was ready again.
type Step struct {
	What  string `json:"what"`
	Start int64  `json:"start"`
	Ready int64  `json:"ready"`
}

func (Request) kind() string { return "request" }
func (Pair) kind() string    { return "pair" }
func (Step) kind() string    { return "step" }

func (Request) inCluster() {}
func (Round) inCluster()   {}
func (Pair) inCluster()    {}
func (Step) inCluster()    {}
func (Outage) inCluster()  {}

func (r *Request) UnmarshalJSON(data []byte) error {
	type plain Request
	required := []string{"start", "end", "who", "op", "resource", "name", "ok", "version", "error"}
	found, err := strict(data, (*plain)(r), required, "mark")
	if err != nil {
		return err
	}
	return refuseEmpty(found, "mark")
}

func (p *Pair) UnmarshalJSON(data []byte) error {
	type plain Pair
	_, err := strict(data, (*plain)(p), []string{"outage", "get", "list"})
	return err
}

func (s *Step) UnmarshalJSON(data []byte) error {
	type plain Step
	_, err := strict(data, (*plain)(s), []string{"what", "start", "ready"})
	return err
}

func (r Request) check() error {
	switch {
	case r.Op == OpDelete && r.Mark != "":
		return fmt.Errorf("a delete has no mark: %q", r.Mark)
	case r.Op != OpDelete && r.Mark == "":
		return fmt.Errorf("a request of op %q needs a mark", r.Op)
	case !r.OK && r.Version != "":
		return fmt.Errorf("a failed request has no version: %q", r.Version)
	}
	// A delete may be answered with a status, which has no version.
	if r.OK && r.Op != OpDelete {
		if err := notEmpty("version", r.Version); err != nil {
			return err
		}
	}
	return first(
		timeSet("start", r.Start), timeSet("end", r.End),
		notEmpty("who", r.Who),
		oneOf("op", r.Op, OpCreate, OpUpdate, OpDelete),
		oneOf("resource", r.Resource, ResourcePods, ResourceConfigMaps, ResourceStatefulSets, ResourceDeployments),
		notEmpty("name", r.Name),
		utf8Text("mark", r.Mark),
		utf8Text("version", r.Version),
		errorFitsOK(r.OK, r.Error))
}

// errorFitsOK keeps a failure from looking like a success to a judge that reads one of the two.
func errorFitsOK(ok bool, message string) error {
	if ok != (message == "") {
		return fmt.Errorf("ok %v and error %q: a failed one has an error, and only it", ok, message)
	}
	return nil
}

// check wants both to have succeeded: a try that failed is not written down as a pair.
func (p Pair) check() error {
	switch {
	case !p.Get.OK || !p.List.OK:
		return fmt.Errorf("the get and the list of a pair both succeeded: ok %v and %v", p.Get.OK, p.List.OK)
	case p.Get.Resource != ResourcePods:
		return fmt.Errorf("a pair has a get of a Pod, not of resource %q", p.Get.Resource)
	}
	return first(
		oneOf("outage", p.Outage, WhatCopy, WhatPutBackOld, WhatPutBackNow),
		p.Get.check(), p.List.check())
}

func (s Step) check() error {
	return first(oneOf("what", s.What, StepAPIServer, StepKubelet), timeSet("start", s.Start), timeSet("ready", s.Ready))
}
