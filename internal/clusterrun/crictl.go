package clusterrun

// What the node runs, from crictl. It lists containers and sandboxes apart, so the two are joined
// by the ID of the sandbox. Names would join a new Pod to the containers of an old one.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// execute runs a program of the node. It is the only place that starts one.
func execute(ctx context.Context, out, said io.Writer, name string, args ...string) error {
	c := exec.CommandContext(ctx, name, args...)
	c.Stdout, c.Stderr = out, said
	return c.Run()
}

// crictlArgs puts our own limit first: by itself crictl gives up a listing after 2 seconds.
func crictlArgs(args ...string) []string { return append([]string{"--timeout", "10s"}, args...) }

func (c *Client) crictl(ctx context.Context, args ...string) ([]byte, error) {
	return c.command(ctx, "crictl", crictlArgs(args...)...)
}

// command runs a program of the node and returns what it printed.
func (c *Client) command(ctx context.Context, name string, args ...string) ([]byte, error) {
	return c.commandFor(ctx, requestTimeout, name, args...)
}

// commandFor is command with its own limit, for a stop that takes long.
func (c *Client) commandFor(ctx context.Context, limit time.Duration, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var out, said bytes.Buffer
	if err := c.config.Execute(ctx, &out, &said, name, args...); err != nil {
		text := strings.TrimSpace(said.String())
		return nil, fmt.Errorf("running %s %s: %w: %s", name, strings.Join(args, " "), err, text[max(0, len(text)-200):])
	}
	return out.Bytes(), nil
}

// container is one line of crictl ps -a.
type container struct {
	ID, Sandbox, Namespace, Name, State string
	Attempt, Created                    int64 // Created is in microseconds
}

func readContainers(data []byte) ([]container, error) {
	var out struct {
		Containers *[]struct {
			ID           string `json:"id"`
			PodSandboxID string `json:"podSandboxId"`
			Metadata     struct {
				Name    string `json:"name"`
				Attempt int64  `json:"attempt"`
			} `json:"metadata"`
			State     string            `json:"state"`
			CreatedAt string            `json:"createdAt"` // nanoseconds
			Labels    map[string]string `json:"labels"`
		} `json:"containers"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("reading what crictl ps printed: %w", err)
	}
	// No key at all must not read as "nothing runs".
	if out.Containers == nil {
		return nil, errors.New("crictl ps printed no list of containers")
	}
	var all []container
	for _, c := range *out.Containers {
		ns := c.Labels["io.kubernetes.pod.namespace"]
		created, err := strconv.ParseInt(c.CreatedAt, 10, 64)
		states := []string{record.StateCreated, record.StateRunning, record.StateExited, record.StateUnknown}
		if err != nil || created < 1000 || c.ID == "" || c.PodSandboxID == "" || c.Metadata.Name == "" ||
			c.Metadata.Attempt < 0 || ns == "" || !slices.Contains(states, c.State) {
			return nil, fmt.Errorf("crictl ps printed a container that cannot be read: %q", c.ID)
		}
		all = append(all, container{c.ID, c.PodSandboxID, ns, c.Metadata.Name, c.State, c.Metadata.Attempt, created / 1000})
	}
	return all, nil
}

// readSandboxes gives the Pods of the namespace default, without their containers.
func readSandboxes(data []byte) (record.NodePods, error) {
	var out struct {
		Items *[]struct {
			ID          string                                `json:"id"`
			Metadata    struct{ Name, UID, Namespace string } `json:"metadata"`
			Annotations map[string]string                     `json:"annotations"`
		} `json:"items"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("reading what crictl pods printed: %w", err)
	}
	if out.Items == nil {
		return nil, errors.New("crictl pods printed no list of sandboxes")
	}
	pods, seen := record.NodePods{}, map[string]bool{}
	for _, s := range *out.Items {
		m := s.Metadata
		if s.ID == "" || m.Name == "" || m.UID == "" || m.Namespace == "" || seen[s.ID] {
			return nil, fmt.Errorf("crictl pods printed a sandbox that cannot be read, or twice: %q", s.ID)
		}
		seen[s.ID] = true
		if m.Namespace != "default" {
			continue
		}
		pods = append(pods, record.NodePod{Sandbox: s.ID, Name: m.Name, UID: m.UID, Mark: nodeMark(s.Annotations)})
	}
	return pods, nil
}

// nodeMark is the mark a Pod was made with: that of its template, or else of our create.
func nodeMark(annotations map[string]string) string {
	if mark := annotations[templateMark]; mark != "" {
		return mark
	}
	if marks := marksOf(annotations); slices.Contains(marks, "w1") {
		return "w1"
	}
	return ""
}

// join puts each container of default into its sandbox. It fails when a sandbox is gone.
func join(pods record.NodePods, all []container) error {
	for _, c := range all {
		if c.Namespace != "default" {
			continue
		}
		i := slices.IndexFunc(pods, func(p record.NodePod) bool { return p.Sandbox == c.Sandbox })
		if i < 0 {
			return fmt.Errorf("the container %s is of the sandbox %s, which crictl pods does not list", c.ID, c.Sandbox)
		}
		pods[i].Containers = append(pods[i].Containers, record.Container{Name: c.Name, Attempt: c.Attempt, State: c.State})
	}
	return nil
}

// readNode reads the containers and then the sandboxes, and once more after any failure: one
// failed reading makes a whole step "cannot judge". A container can also lose its sandbox between
// the two commands. The containers are returned when they were read, also if the sandboxes were
// not: the programs are read from them.
func (c *Client) readNode(ctx context.Context) (record.NodePods, []container, error) {
	var all []container
	var pods record.NodePods
	var err error
	for range 2 {
		var data []byte
		var read []container
		if data, err = c.crictl(ctx, "ps", "-a", "-o", "json"); err == nil {
			read, err = readContainers(data)
		}
		if err != nil {
			continue
		}
		all = read
		if data, err = c.crictl(ctx, "pods", "-o", "json"); err == nil {
			pods, err = readSandboxes(data)
		}
		if err == nil {
			err = join(pods, all)
		}
		if err == nil {
			return pods, all, nil
		}
	}
	return nil, all, err
}

// newest is the container of a static Pod of kube-system that was created last.
func newest(all []container, program string) (container, error) {
	var last container
	for _, c := range all {
		if c.Namespace == "kube-system" && c.Name == program && c.Created > last.Created {
			last = c
		}
	}
	if last.ID == "" {
		return last, fmt.Errorf("crictl lists no container of %s", program)
	}
	return last, nil
}
