package record

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"
)

// Lines in the shape of Kubernetes's audit log, written by hand, with fields the reader does not take.
const (
	auditDelete = `{"kind":"Event","apiVersion":"audit.k8s.io/v1","level":"RequestResponse","auditID":"a1","stage":"ResponseComplete",` +
		`"requestURI":"/api/v1/namespaces/default/pods/web-0","verb":"delete","user":{"username":"system:node:n","groups":["g"]},` +
		`"objectRef":{"resource":"pods","namespace":"default","name":"web-0","apiVersion":"v1"},"responseStatus":{"metadata":{},"code":200},` +
		`"responseObject":{"kind":"Pod","metadata":{"name":"web-0","uid":"u1","resourceVersion":"300",` +
		`"deletionTimestamp":"1970-01-01T00:00:09Z"},"spec":{}},` +
		`"requestReceivedTimestamp":"1970-01-01T00:00:01.000002Z","stageTimestamp":"1970-01-01T00:00:01.000005Z"}`
	auditWatch = `{"stage":"ResponseStarted","requestURI":"/api/v1/namespaces/default/configmaps?sendInitialEvents=true&watch=true","verb":"watch",` +
		`"user":{"username":"kubelet"},"objectRef":{"resource":"configmaps"},"responseStatus":{"code":200},` +
		`"requestReceivedTimestamp":"1970-01-01T00:00:02Z","stageTimestamp":"1970-01-01T00:00:03Z"}`
	auditStatus = `{"stage":"Panic","requestURI":"/u","verb":"update","user":{"username":"c"},` +
		`"objectRef":{"resource":"deployments","namespace":"default","name":"web","subresource":"status"},` +
		`"responseStatus":{"code":409},"responseObject":{"kind":"Status","metadata":{}},` +
		`"requestReceivedTimestamp":"1970-01-01T00:00:04Z","stageTimestamp":"1970-01-01T00:00:04Z"}`
)

// Kubernetes writes these two too: nobody was recognised, and a handler ended without an answer.
const (
	auditDenied = `{"stage":"ResponseStarted","requestURI":"/d","verb":"get","user":{},"objectRef":{"resource":"pods"},` +
		`"responseStatus":{"metadata":{},"message":"Authentication failed, attempted: bearer","code":401},"requestReceivedTimestamp":"1970-01-01T00:00:05Z","stageTimestamp":"1970-01-01T00:00:05Z"}`
	auditClosed = `{"stage":"ResponseComplete","requestURI":"/e","verb":"patch","user":{"username":"c"},` +
		`"objectRef":{"resource":"pods"},"responseStatus":{"code":200,"message":"Connection closed early"},` +
		`"requestReceivedTimestamp":"1970-01-01T00:00:06Z","stageTimestamp":"1970-01-01T00:00:06Z"}`
)

func auditLines() []string {
	return []string{auditDelete, auditWatch, auditStatus, auditDenied, auditClosed}
}

func TestAuditEventsAreReadAsTheseValues(t *testing.T) {
	events, err := readAudit(strings.NewReader(join(auditLines())), "good")
	want := []AuditEvent{
		{Verb: "delete", User: "system:node:n", Resource: "pods", Namespace: "default", Name: "web-0", Stage: StageResponseComplete,
			URI: "/api/v1/namespaces/default/pods/web-0", Start: 1000002, End: 1000005, Code: 200,
			Answer: &AuditAnswer{Name: "web-0", Version: "300", UID: "u1", Deleted: 9000000}},
		{Verb: "watch", User: "kubelet", Resource: "configmaps", Stage: StageResponseStarted,
			URI: "/api/v1/namespaces/default/configmaps?sendInitialEvents=true&watch=true", Start: 2000000, End: 3000000, Code: 200},
		{Verb: "update", User: "c", Resource: "deployments", Namespace: "default", Name: "web", Subresource: "status", Stage: StagePanic,
			URI: "/u", Start: 4000000, End: 4000000, Code: 409, Answer: &AuditAnswer{}},
		{Verb: "get", Resource: "pods", Stage: StageResponseStarted, URI: "/d", Start: 5000000, End: 5000000, Code: 401,
			Message: "Authentication failed, attempted: bearer"},
		{Verb: "patch", User: "c", Resource: "pods", Stage: StageResponseComplete, URI: "/e", Start: 6000000, End: 6000000,
			Code: 200, Message: "Connection closed early"},
	}
	if err != nil || !reflect.DeepEqual(events, want) {
		t.Errorf("read %+v, %v\nwant %+v", events, err, want)
	}
}

// Each rule of the audit reader broken once, on one line.
var brokenAudit = []struct {
	rule     string
	line     int
	old, new string
	want     string
}{
	{"no stage", 1, `"stage":"ResponseComplete",`, ``, `stage is empty`},
	{"empty stage", 1, `"stage":"ResponseComplete"`, `"stage":""`, `stage is empty`},
	{"unknown stage", 1, `"stage":"ResponseComplete"`, `"stage":"Done"`, `stage "Done"`},
	{"stage is no text", 1, `"stage":"ResponseComplete"`, `"stage":1`, `field "stage"`},
	{"nobody with code 200", 4, `"code":401`, `"code":200`, `username is empty`},
	{"nobody with code 403", 4, `"code":401`, `"code":403`, `username is empty`},
	{"nobody with code 400", 4, `"code":401`, `"code":400`, `username is empty`},
	{"an empty name with code 200", 1, `"username":"system:node:n"`, `"username":""`, `username is empty`},
	{"no user with code 401", 4, `"user":{},`, ``, `user`},
	{"message is no text", 5, `"message":"Connection closed early"`, `"message":1`, `field "message"`},
	{"no verb", 1, `"verb":"delete",`, ``, `verb`},
	{"empty verb", 1, `"verb":"delete"`, `"verb":""`, `verb`},
	{"verb in the wrong case", 1, `"verb":"delete"`, `"Verb":"delete"`, `verb`},
	{"verb twice", 1, `"verb":"delete"`, `"verb":"delete","verb":"get"`, `twice`},
	{"verb null", 1, `"verb":"delete"`, `"verb":null`, `verb`},
	{"no user", 1, `"user":{"username":"system:node:n","groups":["g"]},`, ``, `user`},
	{"no username", 1, `"username":"system:node:n",`, ``, `username`},
	{"user is no object", 1, `{"username":"system:node:n","groups":["g"]}`, `"x"`, `user`},
	{"username is no text", 1, `"username":"system:node:n"`, `"username":5`, `field "username"`},
	{"no objectRef", 2, `"objectRef":{"resource":"configmaps"},`, ``, `objectRef`},
	{"no resource", 2, `{"resource":"configmaps"}`, `{}`, `resource`},
	{"namespace is no text", 1, `"namespace":"default"`, `"namespace":1`, `namespace`},
	{"name is no text", 1, `"name":"web-0","apiVersion"`, `"name":1,"apiVersion"`, `name`},
	{"subresource is no text", 3, `"subresource":"status"`, `"subresource":1`, `subresource`},
	{"no requestURI", 1, `"requestURI":"/api/v1/namespaces/default/pods/web-0",`, ``, `requestURI`},
	{"no time received", 1, `"requestReceivedTimestamp":"1970-01-01T00:00:01.000002Z",`, ``, `requestReceivedTimestamp`},
	{"no stage time", 1, `,"stageTimestamp":"1970-01-01T00:00:01.000005Z"`, ``, `stageTimestamp`},
	{"a time that is none", 1, `"1970-01-01T00:00:01.000002Z"`, `"yesterday"`, `requestReceivedTimestamp`},
	{"a time of 0", 1, `"1970-01-01T00:00:01.000005Z"`, `"1970-01-01T00:00:00Z"`, `stageTimestamp`},
	{"no responseStatus", 2, `"responseStatus":{"code":200},`, ``, `responseStatus`},
	{"no code", 2, `{"code":200}`, `{}`, `code`},
	{"code 99", 2, `"code":200`, `"code":99`, `code 99`},
	{"code is no number", 2, `"code":200`, `"code":"200"`, `field "code"`},
	{"answer is no object", 1, `"responseObject":{`, `"responseObject":5,"x":{`, `responseObject`},
	{"metadata is no object", 3, `"metadata":{}},"requestReceived`, `"metadata":5},"requestReceived`, `metadata`},
	{"answer version is no text", 1, `"resourceVersion":"300"`, `"resourceVersion":300`, `resourceVersion`},
	{"answer uid is no text", 1, `"uid":"u1"`, `"uid":1`, `uid`},
	{"answer uid twice", 1, `"uid":"u1"`, `"uid":"u1","uid":"u2"`, `twice`},
	{"deletion time", 1, `"1970-01-01T00:00:09Z"`, `"soon"`, `deletionTimestamp`},
	{"not JSON", 2, `"verb":"watch",`, `"verb":"watch"`, `invalid`},
	{"not an object", 2, auditWatch, `[]`, `not an object`},
	{"not UTF-8", 2, `kubelet`, "kube\xff", `UTF-8`},
	{"lone surrogate", 2, `kubelet`, `kube\ud800`, `surrogate`},
}

func TestBrokenAuditLinesAreRefused(t *testing.T) {
	for _, e := range brokenAudit {
		t.Run(e.rule, func(t *testing.T) {
			data := editedIn(t, auditLines(), e.line, e.old, e.new)
			events, err := readAudit(strings.NewReader(data), "audit.jsonl")
			at := "audit.jsonl:" + strconv.Itoa(e.line) + ":"
			if err == nil || events != nil || !strings.Contains(err.Error(), e.want) || !strings.Contains(err.Error(), at) {
				t.Errorf("got %+v, %v, want %q at %s", events, err, e.want, at)
			}
		})
	}
}

// A policy that does not leave the first stage out gives lines without a code. The error has to say
// what to change, not that a code is missing.
func TestTheFirstStageOfARequestIsRefusedByName(t *testing.T) {
	received := `{"stage":"RequestReceived","requestURI":"/u","verb":"watch","user":{"username":"c"},` +
		`"objectRef":{"resource":"pods"},"requestReceivedTimestamp":"1970-01-01T00:00:02Z","stageTimestamp":"1970-01-01T00:00:02Z"}`
	events, err := readAudit(strings.NewReader(join([]string{auditWatch, received})), "audit.jsonl")
	want := `audit.jsonl:2: stage "RequestReceived": the audit policy has to leave this stage out`
	if err == nil || events != nil || !strings.Contains(err.Error(), want) {
		t.Errorf("got %+v, %v, want %q", events, err, want)
	}
}

// An answer may lack what another has: these stay empty and are not refused.
func TestAnAnswerMayLackItsFields(t *testing.T) {
	for _, answer := range []string{`{}`, `{"kind":"Status"}`, `{"metadata":{"uid":"u"}}`} {
		data := editedIn(t, auditLines(), 3, `{"kind":"Status","metadata":{}}`, answer)
		if _, err := readAudit(strings.NewReader(data), "good"); err != nil {
			t.Errorf("%s: %v", answer, err)
		}
	}
	data := editedIn(t, auditLines(), 4, `"user":{}`, `"user":{"username":""}`)
	if _, err := readAudit(strings.NewReader(data), "good"); err != nil {
		t.Error(err)
	}
	data = editedIn(t, auditLines(), 2, `"code":200`, `"code":100`)
	if _, err := readAudit(strings.NewReader(data), "good"); err != nil {
		t.Error(err)
	}
}

func TestAnAuditFileMustBeWhole(t *testing.T) {
	good := join(auditLines())
	for data, want := range map[string]string{
		"":                             "audit.jsonl:1: no event",
		good[:len(good)-1]:             "audit.jsonl:5: the line is cut off",
		good[:len(good)-40]:            "audit.jsonl:5: the line is cut off",
		good + "\n":                    "audit.jsonl:6:",
		auditDelete[:40] + "\n" + good: "audit.jsonl:1:",
	} {
		events, err := readAudit(strings.NewReader(data), "audit.jsonl")
		if err == nil || events != nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %q", err, want)
		}
	}
	failing := io.MultiReader(strings.NewReader(good), iotest.ErrReader(errors.New("bad disk")))
	if events, err := readAudit(failing, "audit.jsonl"); err == nil || events != nil || !strings.Contains(err.Error(), "bad disk") {
		t.Errorf("a failing disk: %v", err)
	}
}

func TestReadAuditOpensPlainAndGzippedFiles(t *testing.T) {
	var zipped bytes.Buffer
	z := gzip.NewWriter(&zipped)
	z.Write([]byte(join(auditLines())))
	z.Close()
	dir := t.TempDir()
	put := func(name string, data []byte) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	for _, path := range []string{put("audit.jsonl", []byte(join(auditLines()))), put("audit.jsonl.gz", zipped.Bytes())} {
		if events, err := ReadAudit(path); err != nil || len(events) != 5 {
			t.Errorf("%s: %+v, %v", path, events, err)
		}
	}
	// A cut gzip file, a file that is not gzip and a missing file.
	cut := put("cut.jsonl.gz", zipped.Bytes()[:zipped.Len()-4])
	for _, path := range []string{cut, put("plain.gz", []byte("x")), filepath.Join(dir, "absent")} {
		if _, err := ReadAudit(path); err == nil || !strings.Contains(err.Error(), filepath.Base(path)) {
			t.Errorf("ReadAudit(%s) = %v", path, err)
		}
	}
}
