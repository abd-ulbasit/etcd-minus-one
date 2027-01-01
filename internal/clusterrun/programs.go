package clusterrun

// The six programs that must not restart unasked: four from crictl, two from systemd.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

var showArgs = []string{"show", "kubelet.service", "minus.service",
	"--property=Id,ActiveState,ExecMainStartTimestamp", "--timestamp=us+utc"}

// The form of a time with --timestamp=us+utc.
const systemdTime = "Mon 2006-01-02 15:04:05.000000 MST"

// readServices reads what systemctl show printed: a block of Name=value lines per unit.
func readServices(data []byte) (map[string]record.Service, error) {
	all := map[string]record.Service{}
	for block := range strings.SplitSeq(string(data), "\n\n") {
		values := map[string]string{}
		for line := range strings.SplitSeq(block, "\n") {
			name, value, _ := strings.Cut(line, "=")
			values[name] = value
		}
		started, err := time.Parse(systemdTime, values["ExecMainStartTimestamp"])
		states := []string{record.ServiceActive, "reloading", "inactive", "failed", "activating", "deactivating",
			"maintenance", "refreshing"}
		if err != nil || !strings.HasSuffix(values["ExecMainStartTimestamp"], " UTC") || started.UnixMicro() <= 0 ||
			!slices.Contains(states, values["ActiveState"]) || values["Id"] == "" {
			return nil, fmt.Errorf("systemctl show printed a unit that cannot be read: %q", block)
		}
		all[values["Id"]] = record.Service{State: values["ActiveState"], Start: started.UnixMicro()}
	}
	return all, nil
}

// readPrograms takes the static Pods from what crictl listed in this round, and asks systemd.
func (c *Client) readPrograms(ctx context.Context, all []container) (*record.Programs, error) {
	var p record.Programs
	for name, into := range map[string]*record.StaticPod{"kube-apiserver": &p.APIServer, "etcd": &p.Etcd,
		"kube-controller-manager": &p.ControllerManager, "kube-scheduler": &p.Scheduler} {
		last, err := newest(all, name)
		if err != nil {
			return nil, err
		}
		*into = record.StaticPod{Attempt: last.Attempt, State: last.State, Start: last.Created}
	}
	data, err := c.command(ctx, "systemctl", showArgs...)
	if err != nil {
		return nil, err
	}
	services, err := readServices(data)
	if err != nil {
		return nil, err
	}
	for name, into := range map[string]*record.Service{"kubelet.service": &p.Kubelet, "minus.service": &p.Minus} {
		s, ok := services[name]
		if !ok {
			return nil, fmt.Errorf("systemctl show printed nothing about %s", name)
		}
		*into = s
	}
	return &p, nil
}
