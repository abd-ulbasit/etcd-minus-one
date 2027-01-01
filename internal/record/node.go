package record

import "fmt"

// The states of a container, as crictl prints them.
const (
	StateCreated = "CONTAINER_CREATED"
	StateRunning = "CONTAINER_RUNNING"
	StateExited  = "CONTAINER_EXITED"
	StateUnknown = "CONTAINER_UNKNOWN"
)

// NodeReading is one reading of what the node runs, from crictl. A failed one has no items, which
// is not the same as a node that runs nothing.
type NodeReading struct {
	Asked
	Items NodePods `json:"items"`
}

// ProgramReading is one reading of the programs, from crictl and systemd. Programs is there when
// it was ok, all six of them, and nil when it failed.
type ProgramReading struct {
	Asked
	*Programs
}

// NodePod is a Pod as the node has it: its sandbox from crictl pods, and the containers that
// crictl ps gives for that sandbox. One Pod may have more than one sandbox.
type NodePod struct {
	Sandbox string `json:"sandbox"` // the ID, by which the two are joined
	Name    string `json:"name"`
	UID     string `json:"uid"`
	// Mark is the mark the Pod was made with: that of its template, or of the create of a Pod
	// that has no template. "" for none.
	Mark       string     `json:"mark"`
	Containers Containers `json:"containers"`
}

// Container is one container of a sandbox.
type Container struct {
	Name    string `json:"name"`
	Attempt int64  `json:"attempt"`
	State   string `json:"state"`
}

// Programs are the programs of the node that must not restart unasked.
type Programs struct {
	APIServer         StaticPod `json:"apiserver"`
	Etcd              StaticPod `json:"etcd"`
	ControllerManager StaticPod `json:"controller_manager"`
	Scheduler         StaticPod `json:"scheduler"`
	Kubelet           Service   `json:"kubelet"`
	Minus             Service   `json:"minus"`
}

// StaticPod is a program that crictl knows. crictl ps -a lists ended containers too, so the state
// is what tells a stopped program from a running one. Of several containers of one program this is
// the one that was created last: after a restart the old one is still listed.
type StaticPod struct {
	Attempt int64  `json:"attempt"`
	State   string `json:"state"` // a state of a container
	Start   int64  `json:"start"` // when it was created: crictl ps has no other time
}

// Service is a program that systemd knows. Start stays as it was when the program ends, so the
// state is needed here too.
type Service struct {
	State string `json:"state"`
	Start int64  `json:"start"`
}

// ServiceActive is the state of a service that runs. The others are in serviceState.
const ServiceActive = "active"

// NodePods and Containers are written as [] when there are none.
type (
	NodePods   []NodePod
	Containers []Container
)

func (p NodePods) MarshalJSON() ([]byte, error) { return list(p) }

func (c Containers) MarshalJSON() ([]byte, error) { return list(c) }

func (p *NodePod) UnmarshalJSON(data []byte) error {
	type plain NodePod
	_, err := strict(data, (*plain)(p), []string{"sandbox", "name", "uid", "mark", "containers"})
	return err
}

func (c *Container) UnmarshalJSON(data []byte) error {
	type plain Container
	_, err := strict(data, (*plain)(c), []string{"name", "attempt", "state"})
	return err
}

func (n *NodeReading) UnmarshalJSON(data []byte) error {
	type plain NodeReading
	_, err := strict(data, (*plain)(n), append([]string{"items"}, asked...))
	return err
}

func (p *ProgramReading) UnmarshalJSON(data []byte) error {
	type plain ProgramReading
	six := []string{"apiserver", "etcd", "controller_manager", "scheduler", "kubelet", "minus"}
	found, err := strict(data, (*plain)(p), asked, six...)
	if err != nil {
		return err
	}
	return allOrNone(found, six, "a reading needs all of the six programs, or none")
}

func (s *StaticPod) UnmarshalJSON(data []byte) error {
	type plain StaticPod
	_, err := strict(data, (*plain)(s), []string{"attempt", "state", "start"})
	return err
}

func (s *Service) UnmarshalJSON(data []byte) error {
	type plain Service
	_, err := strict(data, (*plain)(s), []string{"state", "start"})
	return err
}

func (n NodeReading) check() error {
	if err := n.checkList(len(n.Items)); err != nil {
		return err
	}
	return n.Items.check()
}

func (p ProgramReading) check() error {
	if p.OK != (p.Programs != nil) {
		return fmt.Errorf("a reading that was ok has the six programs, a failed one none: ok %v", p.OK)
	}
	if p.Programs != nil {
		if err := p.Programs.check(); err != nil {
			return err
		}
	}
	return p.Asked.check()
}

func (p NodePods) check() error {
	sandboxes := map[string]bool{}
	for _, pod := range p {
		if err := pod.check(); err != nil {
			return fmt.Errorf("in a Pod of the node: %w", err)
		}
		if sandboxes[pod.Sandbox] {
			return fmt.Errorf("sandbox %q twice", pod.Sandbox)
		}
		sandboxes[pod.Sandbox] = true
	}
	return nil
}

func (p NodePod) check() error {
	for _, c := range p.Containers {
		err := first(notEmpty("name", c.Name), atLeast("attempt", c.Attempt, 0), containerState(c.State))
		if err != nil {
			return fmt.Errorf("in a container: %w", err)
		}
	}
	return first(notEmpty("sandbox", p.Sandbox), notEmpty("name", p.Name), notEmpty("uid", p.UID),
		utf8Text("mark", p.Mark))
}

func containerState(state string) error {
	return oneOf("state", state, StateCreated, StateRunning, StateExited, StateUnknown)
}

// serviceState knows the states that systemd calls active states.
func serviceState(state string) error {
	return oneOf("state", state, ServiceActive, "reloading", "inactive", "failed", "activating", "deactivating",
		"maintenance", "refreshing")
}

func (p Programs) check() error {
	for _, s := range []StaticPod{p.APIServer, p.Etcd, p.ControllerManager, p.Scheduler} {
		if err := first(atLeast("attempt", s.Attempt, 0), containerState(s.State), timeSet("start", s.Start)); err != nil {
			return fmt.Errorf("in programs: %w", err)
		}
	}
	for _, s := range []Service{p.Kubelet, p.Minus} {
		if err := first(serviceState(s.State), timeSet("start", s.Start)); err != nil {
			return fmt.Errorf("in programs: %w", err)
		}
	}
	return nil
}
