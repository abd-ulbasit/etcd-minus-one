package record

import (
	"strconv"
	"strings"
	"testing"
)

// at is an edit of a line of cluster.jsonl. The places are those of clusterLines.
func at(rule string, line int, old, new, want string) edit {
	return edit{rule, ClusterFile, line, old, new, want}
}

const (
	atCreate, atUpdate, atDelete = 2, 3, 4
	atRound, atBlind, atMap      = 5, 6, 7
	atPair, atStep, atOutageLine = 8, 9, 10
)

// Each rule of the files of a cluster run broken once. A field left out is its own test.
func brokenCluster() []edit {
	return []edit{
		at("who empty", atCreate, `"who":"one"`, `"who":""`, `who is empty`),
		at("op", atCreate, `"op":"create"`, `"op":"patch"`, `op "patch"`),
		at("resource", atCreate, `"statefulsets"`, `"secrets"`, `resource "secrets"`),
		at("request name", atCreate, `"name":"web"`, `"name":""`, `name is empty`),
		at("request start", atCreate, `"start":1`, `"start":0`, `time start`),
		at("request end", atCreate, `"end":2`, `"end":0`, `time end`),
		at("empty mark", atCreate, `"mark":"w1"`, `"mark":""`, `mark is empty`),
		at("create without a mark", atCreate, `"mark":"w1",`, ``, `needs a mark`),
		at("update without a mark", atUpdate, `"mark":"w2",`, ``, `needs a mark`),
		at("delete with a mark", atDelete, `"ok":true`, `"mark":"w1","ok":true`, `a delete has no mark`),
		at("ok with an error", atCreate, `"error":""`, `"error":"x"`, `ok true and error`),
		at("failed without an error", atUpdate, `"error":"refused"`, `"error":""`, `ok false and error`),
		at("accepted create without a version", atCreate, `"version":"10"`, `"version":""`, `version is empty`),
		at("failed with a version", atUpdate, `"version":""`, `"version":"9"`, `a failed request has no version`),

		at("round start", atRound, `"start":19`, `"start":0`, `time start`),
		at("round end", atRound, `"end":50`, `"end":0`, `time end`),
		at("list start", atRound, `"start":20`, `"start":0`, `time start`),
		at("list end", atRound, `"end":21`, `"end":0`, `time end`),
		at("object list start", atRound, `"start":22`, `"start":0`, `time start`),
		at("list ok with an error", atRound, `"ok":true,"error":"","items"`, `"ok":true,"error":"x","items"`, `ok true and error`),
		at("failed list with items", atRound, `"ok":true,"error":"","items"`, `"ok":false,"error":"x","items"`, `a failed reading has no items`),
		at("failed object list with items", atRound, `"end":23,"ok":true,"error":""`, `"end":23,"ok":false,"error":"x"`, `a failed reading has no items`),
		at("before pod", atRound, `"uid":"u1"`, `"uid":""`, `uid is empty`),
		at("pods as the object of the row", atBlind, `"objects":{"resource":"configmaps"`, `"objects":{"resource":"pods"`, `resource "pods"`),
		at("another resource after", atBlind, `"objects":{"resource":"configmaps","start":51`, `"objects":{"resource":"deployments","start":51`, `the same resource`),

		at("the list after", atBlind, `"after":{"pods":{"start":55`, `"after":{"pods":{"start":0`, `time start`),
		at("another object listed before", atRound, `"items":[{"name":"web"`, `"items":[{"name":"other"`, `is not the object of the row`),

		at("pod name", atRound, jsonPod, strings.Replace(jsonPod, `"keep"`, `""`, 1), `name is empty`),
		at("pod version", atRound, `"version":"11"`, `"version":""`, `version is empty`),
		at("pod marks not sorted", atRound, `["w1"],"template_mark"`, `["w2","w1"],"template_mark"`, `sorted`),
		at("phase", atRound, `"phase":"Running"`, `"phase":"running"`, `phase "running"`),
		at("object name", atRound, `{"name":"web","uid":"u2"`, `{"name":"","uid":"u2"`, `name is empty`),
		at("object uid", atRound, `"uid":"u2"`, `"uid":""`, `uid is empty`),
		at("object version", atRound, `"version":"12"`, `"version":""`, `version is empty`),
		at("object mark twice", atRound, `["w1","w2","w3"],"wanted"`, `["w1","w1","w3"],"wanted"`, `sorted`),
		at("wanted", atRound, `"wanted":1`, `"wanted":-1`, `wanted -1`),
		at("generation", atRound, `"generation":2`, `"generation":0`, `generation 0`),
		at("observed", atRound, `"observed_generation":1`, `"observed_generation":-1`, `observed_generation -1`),
		at("replicas", atRound, `"replicas":1,"ready`, `"replicas":-1,"ready`, `replicas -1`),
		at("ready replicas", atRound, `"ready_replicas":0`, `"ready_replicas":-1`, `ready_replicas -1`),
		at("updated replicas", atRound, `"updated_replicas":0`, `"updated_replicas":-1`, `updated_replicas -1`),
		at("a set without any number", atRound, jsonSet, `{"name":"web","uid":"u2","version":"12","marks":[]}`, `needs its numbers`),
		at("a set list in a ConfigMap list", atBlind, jsonMap, strings.Replace(jsonSet, `"web"`, `"count"`, 1), `a ConfigMap has no numbers`),
		at("the data of a ConfigMap", atBlind, `"marks":[]}`, `"marks":[],"data":{"k":"v"}}`, `unknown field "data"`),
		at("the spec of a Pod", atRound, `"deleting":false}`, `"deleting":false,"spec":{}}`, `unknown field "spec"`),
		at("another ConfigMap listed", atBlind, `{"name":"count"`, `{"name":"kube-root-ca.crt"`, `is not the object of the row`),

		at("get resource", atRound, `{"resource":"pods","name":"web-2"`, `{"resource":"secrets","name":"web-2"`, `resource "secrets"`),
		at("get name", atRound, `"name":"web-2"`, `"name":""`, `name is empty`),
		at("get start", atRound, `"start":30`, `"start":0`, `time start`),
		at("get end", atRound, `"end":31`, `"end":0`, `time end`),
		at("get ok with an error", atRound, `"end":29,"ok":true,"error":""`, `"end":29,"ok":true,"error":"x"`, `ok true and error`),
		at("failed get with found", atRound, `"error":"refused"}]`, `"error":"refused","found":false}]`, `found`),
		at("answered get without found", atRound, `,"found":false}`, `}`, `found`),
		at("found without the Pod", atRound, `,"pod":`+jsonPod, ``, `the Pod or the object`),
		at("not found with a Pod", atRound, `"found":false}`, `"found":false,"pod":`+strings.Replace(jsonPod, `"keep"`, `"web-0"`, 1)+`}`, `the Pod or the object`),
		at("an object for a Pod", atRound, `"found":false}`, `"found":true,"object":`+strings.Replace(jsonMap, `"count"`, `"web-0"`, 1)+`}`, `the Pod or the object`),
		at("a Pod for an object", atRound, `"found":true,"object":`+jsonSet, `"found":true,"pod":`+strings.Replace(jsonPod, `"keep"`, `"web"`, 1), `the Pod or the object`),
		at("a Pod and an object", atRound, `"found":true,"pod":`+jsonPod, `"found":true,"pod":`+jsonPod+`,"object":`+jsonMap, `the Pod or the object`),
		at("another Pod shown", atRound, `"pod":{"name":"keep"`, `"pod":{"name":"other"`, `shows "other"`),
		at("another object shown", atRound, `"object":{"name":"web"`, `"object":{"name":"other"`, `shows "other"`),
		at("got Pod", atRound, `"found":true,"pod":{"name":"keep","uid":"u1"`, `"found":true,"pod":{"name":"keep","uid":""`, `uid is empty`),
		at("got object", atRound, `"object":{"name":"web","uid":"u2"`, `"object":{"name":"web","uid":""`, `uid is empty`),
		at("got a set without numbers", atRound, `"object":`+jsonSet, `"object":{"name":"web","uid":"u2","version":"12","marks":[]}`, `needs its numbers`),
		at("a get twice", atRound, `"name":"web-2"`, `"name":"web-0"`, `twice`),
		at("no get of the object", atRound, jsonSetGet+`,`, ``, `one get of the object of the row`),
		at("two gets of objects", atRound, `{"resource":"pods","name":"web-2"`, `{"resource":"statefulsets","name":"web-2"`, `one get of the object of the row`),
		at("get of another kind of object", atBlind, `"gets":[{"resource":"configmaps"`, `"gets":[{"resource":"deployments"`, `resource "deployments"`),
		at("a listed Pod without a get", atRound, `,`+jsonPodGet, ``, `no get of the Pod "keep"`),
		at("no gets at all", atRound, `"gets":[`+jsonSetGet+`,`+jsonPodGet+`,`+jsonGone+`,`+jsonFailed+`]`, `"gets":[]`, `one get of the object`),

		at("sandbox empty", atRound, `"sandbox":"s1"`, `"sandbox":""`, `sandbox is empty`),
		at("a sandbox twice", atRound, `"sandbox":"s2"`, `"sandbox":"s1"`, `sandbox "s1" twice`),
		at("node name", atRound, `"sandbox":"s1","name":"keep"`, `"sandbox":"s1","name":""`, `name is empty`),
		at("node uid", atRound, `"name":"keep","uid":"u1","mark"`, `"name":"keep","uid":"","mark"`, `uid is empty`),
		at("container name", atRound, `"name":"pause"`, `"name":""`, `name is empty`),
		at("attempt", atRound, `"name":"pause","attempt":0`, `"name":"pause","attempt":-1`, `attempt -1`),
		at("state", atRound, `CONTAINER_RUNNING`, `Running`, `state "Running"`),
		at("a container without a sandbox", atRound, jsonBarePod, jsonContainer, `missing field "sandbox"`),
		at("containers without a sandbox", atRound, `"sandbox":"s1",`, ``, `missing field "sandbox"`),
		at("apiserver attempt", atRound, `"apiserver":{"attempt":1`, `"apiserver":{"attempt":-1`, `attempt -1`),
		at("apiserver state", atRound, `"apiserver":{"attempt":1,"state":"CONTAINER_RUNNING"`, `"apiserver":{"attempt":1,"state":"Running"`, `state "Running"`),
		at("etcd state", atRound, `"etcd":{"attempt":0,"state":"CONTAINER_RUNNING"`, `"etcd":{"attempt":0,"state":""`, `state ""`),
		at("controller manager state", atRound, `"controller_manager":{"attempt":0,"state":"CONTAINER_RUNNING"`, `"controller_manager":{"attempt":0,"state":""`, `state ""`),
		at("scheduler state", atRound, `"scheduler":{"attempt":0,"state":"CONTAINER_RUNNING"`, `"scheduler":{"attempt":0,"state":""`, `state ""`),
		at("apiserver start", atRound, `"start":11`, `"start":0`, `time start`),
		at("etcd start", atRound, `"start":12`, `"start":0`, `time start`),
		at("controller manager start", atRound, `"start":13`, `"start":0`, `time start`),
		at("scheduler start", atRound, `"start":14`, `"start":0`, `time start`),
		at("kubelet start", atRound, `"start":15`, `"start":0`, `time start`),
		at("kubelet state", atRound, `"state":"active"`, `"state":"running"`, `state "running"`),
		at("minus state", atRound, `"state":"failed"`, `"state":""`, `state ""`),
		at("minus start", atRound, `"start":16`, `"start":0`, `time start`),
		at("node reading start", atRound, `"start":32`, `"start":0`, `time start`),
		at("node reading end", atRound, `"end":33`, `"end":0`, `time end`),
		at("node ok with an error", atRound, `"end":33,"ok":true,"error":""`, `"end":33,"ok":true,"error":"x"`, `ok true and error`),
		at("failed node with Pods", atRound, `"end":33,"ok":true,"error":""`, `"end":33,"ok":false,"error":"x"`, `a failed reading has no items`),
		at("failed node without an error", atBlind, `"error":"crictl: no answer"`, `"error":""`, `ok false and error`),
		at("programs start", atRound, `"start":34`, `"start":0`, `time start`),
		at("programs end", atRound, `"end":35`, `"end":0`, `time end`),
		at("programs ok with an error", atRound, `"end":35,"ok":true,"error":""`, `"end":35,"ok":true,"error":"x"`, `ok true and error`),
		at("failed programs with programs", atRound, `"end":35,"ok":true,"error":""`, `"end":35,"ok":false,"error":"x"`, `the six programs`),
		at("programs without the six", atRound, `,`+jsonSixPrograms, ``, `the six programs`),
		at("failed programs without an error", atBlind, `"error":"systemctl: no answer"`, `"error":""`, `ok false and error`),

		// The second of each list, which a reader that looks at the first alone would pass.
		at("second listed Pod", atRound, `"uid":"u4"`, `"uid":""`, `uid is empty`),
		at("second Pod of the list after", atRound, `"uid":"u5"`, `"uid":""`, `uid is empty`),
		at("second listed object", atRound, jsonSet+`]}`, jsonSet+`,`+strings.Replace(jsonSet, `"u2"`, `""`, 1)+`]}`, `uid is empty`),
		at("second listed object of another name", atRound, jsonSet+`]}`, jsonSet+`,`+strings.Replace(jsonSet, `"web"`, `"db"`, 1)+`]}`, `is not the object of the row`),
		at("second container", atRound, `"attempt":1,"state":"CONTAINER_RUNNING"}]`, `"attempt":1,"state":"Running"}]`, `state "Running"`),
		at("second node Pod", atRound, `"sandbox":"s2","name":"web-1"`, `"sandbox":"s2","name":""`, `name is empty`),
		at("marks compared with the first alone", atRound, `["w1","w2","w3"],"wanted"`, `["w1","w3","w2"],"wanted"`, `sorted`),
		// Another UID, so that a reader that tells them apart by UID would pass it.
		at("a Pod listed twice", atRound, jsonOldPod, strings.Replace(jsonPod, `"u1"`, `"u9"`, 1), `"keep" is there twice`),
		at("an object listed twice", atRound, jsonSet+`]}`, jsonSet+`,`+jsonSet+`]}`, `"web" is there twice`),
		at("a Pod listed twice in a pair", atPair, jsonPod+`]}`, jsonPod+`,`+jsonPod+`]}`, `"keep" is there twice`),
		at("the second listed Pod without a get", atRound, `,`+jsonGone, ``, `no get of the Pod "web-0"`),
		at("found ConfigMap", atMap, `"object":{"name":"ghost","uid":"u6"`, `"object":{"name":"ghost","uid":""`, `uid is empty`),

		at("outage of a pair", atPair, `"put-back-old"`, `"stop"`, `outage "stop"`),
		at("failed get in a pair", atPair, `"ok":true,"error":"","found":false`, `"ok":false,"error":"x"`, `both succeeded`),
		at("failed list in a pair", atPair, jsonPairList, `{"start":72,"end":73,"ok":false,"error":"x","items":[]}`, `both succeeded`),
		at("get of an object in a pair", atPair, `{"resource":"pods","name":"ghost"`, `{"resource":"configmaps","name":"ghost"`, `a get of a Pod`),
		at("bad get in a pair", atPair, `"start":70`, `"start":0`, `time start`),
		at("bad list in a pair", atPair, `"start":72`, `"start":0`, `time start`),
		at("step", atStep, `"apiserver"`, `"etcd"`, `what "etcd"`),
		at("step start", atStep, `"start":74`, `"start":0`, `time start`),
		at("step ready", atStep, `"ready":75`, `"ready":0`, `time ready`),
		at("outage", atOutageLine, `"copy"`, `"stop"`, `what "stop"`),
		at("null in a list", atPair, `"list":{"start":72,"end":73,"ok":true,"error":"","items":[`, `"list":{"start":72,"end":73,"ok":true,"error":"","items":[null,`, `not an object`),
		at("a metric in cluster.jsonl", atStep, fullStep, metMetric, `does not belong`),

		{"reading time", AlertsFile, 2, `"t":80`, `"t":0`, `time t`},
		{"alert name", AlertsFile, 2, `"KubePodNotReady"`, `""`, `name is empty`},
		{"alert state", AlertsFile, 2, `"firing"`, `"inactive"`, `state "inactive"`},
		{"second alert", AlertsFile, 2, `"pending"`, `"inactive"`, `state "inactive"`},
		{"alert object", AlertsFile, 2, `"default/web-0"`, `""`, `object is empty`},
		{"an outage in alerts.jsonl", AlertsFile, 3, gapReading, clusterOutage, `does not belong`},
		{"part A of a cluster", ClusterFile, 1, `"part":"B"`, `"part":"A"`, `part B`},
		{"part A of alerts", AlertsFile, 1, `"part":"B"`, `"part":"A"`, `part B`},
		{"a flag on a cluster", ClusterFile, 1, clusterRun, fullLogRun, `only there`},
		{"a flag on alerts", AlertsFile, 1, alertsRun, fullLogRun, `only there`},

		{"after empty", MinusFile, 1, `"late_us":0`, `"late_us":0,"after":""`, `after is empty`},
		{"after without a flag", MinusFile, 1, `"flag":"stale-read","target":"UPDATE:/k","late_us":0`,
			`"flag":"","target":"","late_us":0,"after":"/go"`, `after without a flag`},
		{"after alone", MinusFile, 1, `"flag":"stale-read","target":"UPDATE:/k","late_us":0`, `"after":"/go"`, `after without a flag`},
		{"after outside minus.jsonl", MetricsFile, 1, `"format":2`, `"format":2,"after":"/go"`, `only there`},
	}
}

func TestBrokenClusterFilesAreRefused(t *testing.T) {
	for _, e := range brokenCluster() {
		t.Run(e.rule, func(t *testing.T) {
			data := editedIn(t, fullLines(e.file), e.line, e.old, e.new)
			_, _, err := read(strings.NewReader(data), "some.jsonl", e.file)
			if err == nil || !strings.Contains(err.Error(), e.want) {
				t.Errorf("got %v, want %q", err, e.want)
			}
			if at := "some.jsonl:" + strconv.Itoa(e.line) + ":"; err != nil && !strings.Contains(err.Error(), at) {
				t.Errorf("got %v, want it at %s", err, at)
			}
		})
	}
}
