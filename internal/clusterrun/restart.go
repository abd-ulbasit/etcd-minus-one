package clusterrun

// The two restarts. No round is made from a stop of ours until the program is ready again.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const (
	// grace is what crictl gives the API server to end by itself. Without -t it is killed at once.
	grace = 70 * time.Second
	// stopTimeout is for the command that stops or restarts, which may take the whole grace.
	stopTimeout = grace + 20*time.Second
	// readyLimit is how long we wait for a program. Beyond 3 minutes the run cannot be judged,
	// and that is said by the judge, which sees both times.
	readyLimit = 10 * time.Minute
	askAgain   = time.Second
	// lastReadTimeout is for one try of the read of /metrics before the stop.
	lastReadTimeout = 5 * time.Second
	// keep is the Pod that is there before a row and that we never touch.
	keep = "keep"
)

// apiServer is the container of the API server that was created last.
func (c *Client) apiServer(ctx context.Context) (container, error) {
	var last container
	err := c.again(ctx, func() error {
		data, err := c.crictl(ctx, "ps", "-a", "-o", "json")
		if err != nil {
			return err
		}
		all, err := readContainers(data)
		if err != nil {
			return err
		}
		last, err = newest(all, "kube-apiserver")
		return err
	})
	return last, err
}

// restartAPIServer gives the ID of the container it stopped, and when the new one was ready.
func (c *Client) restartAPIServer(ctx context.Context) (string, int64, error) {
	// What the old one counted is gone with it, so this read has to be good. Each try has a limit of
	// its own: three that hang for 20 seconds each would leave no round for 30.
	read := func() error {
		ctx, cancel := context.WithTimeout(ctx, lastReadTimeout)
		defer cancel()
		return c.scrape(ctx)
	}
	if err := c.again(ctx, read); err != nil {
		c.metricsLost = err
	}
	old, err := c.apiServer(ctx)
	// If it ended by itself, our stop would find nothing to do and hide that.
	if err == nil && old.State != record.StateRunning {
		err = errors.New("it does not run before our stop")
	}
	if err != nil {
		return "", 0, fmt.Errorf("restarting the API server: %w", err)
	}
	ready, err := c.restart(ctx, record.StepAPIServer, c.answers,
		"crictl", crictlArgs("stop", "-t", "70", old.ID)...)
	if err != nil {
		return "", 0, err
	}
	c.scrape(ctx)
	return old.ID, ready, nil
}

func (c *Client) restartKubelet(ctx context.Context) (int64, error) {
	c.scrape(ctx)
	return c.restart(ctx, record.StepKubelet, c.healthy, "systemctl", "restart", "kubelet")
}

// restart runs the command and asks until the program is ready. It writes the step line.
func (c *Client) restart(ctx context.Context, what string, ready func(context.Context) error,
	name string, args ...string) (int64, error) {
	step := record.Step{What: what, Start: c.config.Now()}
	command := func() error {
		_, err := c.commandFor(ctx, stopTimeout, name, args...)
		return err
	}
	if err := c.again(ctx, command); err != nil {
		return 0, fmt.Errorf("restarting the %s: %w", what, err)
	}
	for {
		err := ready(ctx)
		step.Ready = c.config.Now()
		if err == nil {
			c.stops = append(c.stops, stop{start: step.Start, end: step.Ready, kubelet: what == record.StepKubelet})
			return step.Ready, c.config.Out.Add(step)
		}
		if step.Ready > step.Start+readyLimit.Microseconds() {
			return 0, fmt.Errorf("the %s is not ready after %s: %w", what, readyLimit, err)
		}
		if err := c.config.Sleep(ctx, askAgain); err != nil {
			return 0, err
		}
	}
}

// answers says whether a get and a list of each kind succeed.
func (c *Client) answers(ctx context.Context) error {
	object := c.config.Row.Object
	asked := []record.Asked{c.listPods(ctx).Asked, c.listObjects(ctx).Asked,
		c.get(ctx, record.ResourcePods, keep).Asked, c.get(ctx, object.Resource, object.Name).Asked}
	for _, a := range asked {
		if !a.OK {
			return errors.New(a.Error)
		}
	}
	return nil
}

// healthy asks the health check of the kubelet.
func (c *Client) healthy(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.config.Health, nil)
	if err != nil {
		return err
	}
	response, err := c.http.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("the health check of the kubelet says %d", response.StatusCode)
	}
	return nil
}

// saveLogs keeps the logs of the stopped container of the API server and of the one that runs now.
// crictl logs gives them without the prefix of the runtime's files, on standard error.
func (c *Client) saveLogs(ctx context.Context, old string) error {
	now, err := c.apiServer(ctx)
	if err != nil {
		return fmt.Errorf("saving the logs of the API server: %w", err)
	}
	for i, id := range []string{old, now.ID} {
		if err := c.saveLog(ctx, filepath.Join(c.config.Dir, fmt.Sprintf("apiserver-%d.log", i+1)), id); err != nil {
			return fmt.Errorf("saving the log of the container %s: %w", id, err)
		}
	}
	return nil
}

func (c *Client) saveLog(ctx context.Context, path, id string) error {
	var log bytes.Buffer
	err := c.again(ctx, func() error {
		log.Reset()
		fmt.Fprintf(&log, "run %s\n", c.config.RunID)
		ctx, cancel := context.WithTimeout(ctx, stopTimeout)
		defer cancel()
		return c.config.Execute(ctx, &log, &log, "crictl", crictlArgs("logs", id)...)
	})
	if err != nil {
		return err
	}
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = out.Write(log.Bytes())
	return errors.Join(err, out.Close())
}

// again makes up to three tries, a second apart. It is for what is not part of a round: there a
// single failure must not end a run of half an hour.
func (c *Client) again(ctx context.Context, do func() error) error {
	for try := 1; ; try++ {
		err := do()
		if err == nil || try == 3 {
			return err
		}
		if err := c.config.Sleep(ctx, askAgain); err != nil {
			return err
		}
	}
}
