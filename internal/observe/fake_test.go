package observe

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// fake is a fake API server with scripted answers, and a Client that records into real files.
type fake struct {
	*Client
	server           *httptest.Server
	obsPath, metPath string
	obs, met         *record.Writer
}

// newFake starts a server that, like the real one, wants a client certificate.
func newFake(t *testing.T, handler http.HandlerFunc) *fake {
	t.Helper()
	server := httptest.NewUnstartedServer(handler)
	server.TLS = &tls.Config{ClientAuth: tls.RequireAnyClientCert}
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	// Close waits for handlers, and one that holds a watch open ends only with its connection.
	t.Cleanup(func() {
		server.CloseClientConnections()
		server.Close()
	})

	dir := t.TempDir()
	f := &fake{server: server, obsPath: filepath.Join(dir, "observation.jsonl"), metPath: filepath.Join(dir, "metrics.jsonl")}
	f.obs = newWriter(t, f.obsPath, record.ObservationFile)
	f.met = newWriter(t, f.metPath, record.MetricsFile)
	client, err := New(Config{Server: server.URL, PKI: writePKI(t, server), Clock: record.NewClock(), Observations: f.obs, Metrics: f.met})
	if err != nil {
		t.Fatal(err)
	}
	f.Client = client
	return f
}

func newWriter(t *testing.T, path string, file record.File) *record.Writer {
	t.Helper()
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { out.Close() })
	w, err := record.NewWriter(out, file, record.Run{ID: "r1", Part: record.PartB, Commit: "c", Format: record.Format2})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// writePKI writes the three files a Client reads: the server's certificate and one for the client.
func writePKI(t *testing.T, server *httptest.Server) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "admin"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	cert, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	private, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, block := range map[string]*pem.Block{
		"ca.crt":    {Type: "CERTIFICATE", Bytes: server.Certificate().Raw},
		"admin.crt": {Type: "CERTIFICATE", Bytes: cert},
		"admin.key": {Type: "EC " + "PRIVATE KEY", Bytes: private},
	} {
		if err := os.WriteFile(filepath.Join(dir, name), pem.EncodeToMemory(block), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// lines ends the observation file and reads it back: what was written must pass internal/record.
func (f *fake) lines(t *testing.T) []record.ObservationLine {
	t.Helper()
	if err := f.obs.End(); err != nil {
		t.Fatal(err)
	}
	o, err := record.ReadObservation(f.obsPath)
	if err != nil {
		t.Fatal(err)
	}
	return o.Lines
}

// answer answers every request with one status and body.
func answer(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		io.WriteString(w, body)
	}
}

func hangUp(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }
