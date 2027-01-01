// Package clusterrun is the client of run B in a whole cluster. It runs in the node, asks the API
// server, crictl and systemd, and writes down what it saw, with one clock, in cluster.jsonl. It
// exists so that what a cluster showed can be judged after the run. If it were wrong, a failed
// request or reading could look like an empty answer, or a request of ours could fall into a
// round, and we would blame Kubernetes for our own mistake.
//
// It decides nothing about which rounds count. That is internal/cluster.
//
// It is plain HTTPS and JSON, with no client library between the server and the file. One thing is
// done again by itself: Go sends a GET a second time when the server closed the connection that it
// reused. The line then has one request, and its times are around both. Everything happens one
// after the other, so the order in the code is the order of the requests.
package clusterrun

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/observe"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// Config says which API server to ask, what for, and where to write.
type Config struct {
	Server        string          // https://host:port
	CA, Cert, Key []byte          // PEM
	Row           rows.ClusterRow // which object the rounds get and list
	Now           func() int64    // record.Clock.Now, or a clock of a test
	Out           *record.Writer

	// Execute runs a program of the node. nil means the real thing.
	Execute func(ctx context.Context, out, said io.Writer, name string, args ...string) error
}

// Client asks one API server and one node.
type Client struct {
	config Config
	http   *http.Client
	// expected are the names of the Pods that our requests asked for, and onNode those the node
	// showed in the round before. Each gets a get.
	expected []string
	onNode   []string
}

// New takes the certificates. It does not call the server.
func New(c Config) (*Client, error) {
	if c.Row.Number != 4 {
		return nil, fmt.Errorf("making a client: row %d is not built yet", c.Row.Number)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(c.CA) {
		return nil, errors.New("making a client: the CA holds no certificate")
	}
	admin, err := tls.X509KeyPair(c.Cert, c.Key)
	if err != nil {
		return nil, fmt.Errorf("making a client: reading our certificate and key: %w", err)
	}
	// Our requests follow one another, so one connection serves them all. A new one for each was
	// thousands a run. When the server has closed the one we reuse, net/http sends a GET again by
	// itself. The times of a request are around that too.
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, Certificates: []tls.Certificate{admin}}}
	// A redirect would be a second request that the file does not show.
	noRedirect := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if c.Execute == nil {
		c.Execute = execute
	}
	return &Client{config: c, http: &http.Client{Transport: transport, CheckRedirect: noRedirect}}, nil
}

// requestTimeout is for one request or command and its whole answer. An API server may be slow for
// a while, and a round may take 30 seconds: longer is "cannot judge".
const requestTimeout = 20 * time.Second

// errNotFound is the answer that the object is not there.
var errNotFound = errors.New("404 NotFound")

// ask sends one request and reads the whole answer.
func (c *Client) ask(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, method, c.config.Server+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := c.http.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	answer, err := io.ReadAll(response.Body)
	if err == nil {
		// A server may end its answer cleanly when we give up. It is still not the whole answer.
		err = ctx.Err()
	}
	if err != nil {
		return nil, fmt.Errorf("reading a %d answer: %w", response.StatusCode, err)
	}
	if response.StatusCode/100 != 2 {
		return nil, refusal(response.StatusCode, answer)
	}
	return answer, nil
}

// refusal is an answer that is not a success, as an error.
func refusal(code int, body []byte) error {
	var status struct{ Kind, Reason, Message string }
	if json.Unmarshal(body, &status) != nil || status.Kind != "Status" {
		status.Reason, status.Message = "", string(body[:min(len(body), 200)])
	}
	if code == http.StatusNotFound && status.Reason == "NotFound" {
		return fmt.Errorf("%w: %s", errNotFound, status.Message)
	}
	return fmt.Errorf("%d %s: %s", code, status.Reason, status.Message)
}

// timed does one request or command and says when. The start is read before and the end after.
func (c *Client) timed(do func() error) record.Asked {
	a := record.Asked{Start: c.config.Now()}
	err := do()
	a.End, a.OK, a.Error = c.config.Now(), err == nil, observe.ErrorText(err)
	return a
}
