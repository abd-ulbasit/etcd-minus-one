// Package observe is the client of run B. It asks a real API server the same things kubectl would and
// writes down every answer, with one clock, in observation.jsonl and metrics.jsonl. It exists so that
// what Kubernetes showed can be judged after the run. If it were wrong, a failed request could look
// like an empty answer, or a lost watch event like a change that never came, and we would blame
// Kubernetes for our own mistake.
//
// It is plain HTTPS and JSON, so that nothing between the server and the file hides, retries or
// reorders anything. It never reopens a watch.
//
// Each write leaves a mark in the object, and a second client reads and watches after the row's
// steps. The files are of format 2. steps.go says what each row does.
package observe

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
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const configMaps = "/api/v1/namespaces/default/configmaps"

// Config says which API server to ask and where to write.
type Config struct {
	Server       string // https://host:port
	PKI          string // the folder with ca.crt, admin.crt and admin.key, as lab/certs.sh makes it
	Clock        record.Clock
	Observations *record.Writer
	Metrics      *record.Writer
}

// Client asks one API server. A method that returns an error either got no good answer, and has
// recorded that, or could not write a line. In the second case the Writer refuses its end line too.
// Two errors leave no trace in a file, so the caller must not end the files after them: a read of
// /metrics that got no good answer, and a Watch from a list without a version.
type Client struct {
	config  Config
	http    *http.Client
	timeout time.Duration     // for one request and its whole answer; a watch has none
	every   time.Duration     // between two reads of /metrics
	series  map[string]string // the last value written of each series
	mu      sync.Mutex        // for marks: two updates of row 5 are under way at once
	marks   map[string]int    // how many marks each object was given
	token   string            // of page two, once page one was read
	told    *told             // what the watches were told
}

// New reads the certificates. It does not call the server.
func New(c Config) (*Client, error) {
	if u, err := url.Parse(c.Server); err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, fmt.Errorf("making a client: the server %q is not an https://host:port address", c.Server)
	}
	ca, err := os.ReadFile(filepath.Join(c.PKI, "ca.crt"))
	if err != nil {
		return nil, fmt.Errorf("making a client: %w", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(ca) {
		return nil, errors.New("making a client: ca.crt holds no certificate")
	}
	admin, err := tls.LoadX509KeyPair(filepath.Join(c.PKI, "admin.crt"), filepath.Join(c.PKI, "admin.key"))
	if err != nil {
		return nil, fmt.Errorf("making a client: reading admin.crt and admin.key: %w", err)
	}
	// Without keep-alives each request has its own connection. On a reused one, net/http would send
	// a GET again by itself when the connection breaks, and the file would not show the failure.
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, Certificates: []tls.Certificate{admin}},
		DisableKeepAlives: true}
	// A redirect would be a second request that the file does not show.
	noRedirect := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{config: c, http: &http.Client{Transport: transport, CheckRedirect: noRedirect},
		every: 30 * time.Second, timeout: 10 * time.Second, series: map[string]string{}, marks: map[string]int{},
		told: newTold()}, nil
}

// reply is one whole answer and the times around the request.
type reply struct {
	start, end int64
	body       []byte
}

// statusError is an answer that is not a success.
type statusError struct {
	Code    int    `json:"-"`
	Kind    string `json:"kind"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

func (e *statusError) Error() string {
	return fmt.Sprintf("%d %s: %s", e.Code, e.Reason, e.Message)
}

func newStatusError(code int, body []byte) *statusError {
	e := &statusError{}
	if json.Unmarshal(body, e) != nil || e.Kind != "Status" {
		e = &statusError{Message: strings.TrimSpace(string(body[:min(len(body), 200)]))}
	}
	e.Code = code
	return e
}

// send sends one request. On success the caller reads and closes the body.
func (c *Client) send(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, c.config.Server+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if body != nil {
		kind := "application/json"
		if method == http.MethodPatch {
			kind = "application/merge-patch+json"
		}
		request.Header.Set("Content-Type", kind)
	}
	response, err := c.http.Do(request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode/100 == 2 {
		return response, nil
	}
	defer response.Body.Close()
	refusal, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, fmt.Errorf("reading the body of a %d answer: %w", response.StatusCode, err)
	}
	return nil, newStatusError(response.StatusCode, refusal)
}

// ask sends one request and reads the whole answer. The times are set also when it fails.
func (c *Client) ask(ctx context.Context, method, path string, body []byte) (r reply, err error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	r.start = c.config.Clock.Now()
	defer func() { r.end = c.config.Clock.Now() }()
	response, err := c.send(ctx, method, path, body)
	if err != nil {
		return r, err
	}
	defer response.Body.Close()
	r.body, err = io.ReadAll(response.Body)
	if err == nil {
		// A server may end its answer cleanly when we give up. It is still not the whole answer.
		err = ctx.Err()
	}
	return r, err
}

// An address with its port, as in an error of the net package or a label of a metric.
var address = regexp.MustCompile(`(localhost|\[[0-9a-fA-F:]+\]|(\d{1,3}\.){3}\d{1,3}):\d+`)

// errorText is what the file says about an error. Addresses stay out of our files.
func errorText(err error) string {
	if err == nil {
		return ""
	}
	var urlError *url.Error
	if errors.As(err, &urlError) {
		err = urlError.Err
	}
	return address.ReplaceAllString(err.Error(), "ADDRESS")
}
