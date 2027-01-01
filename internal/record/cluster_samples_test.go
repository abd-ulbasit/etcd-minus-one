package record

// Good lines of a cluster run, written by hand: one or more for each row of the table in issue 117.
// The pieces of a round are named, so that a test can take one out or change it. The times of a
// round are in the order in which the client asks: the lists before, the gets, the node, the
// programs, the lists after. The lists before and after differ, and every list that may hold
// two things does, so that a reader that mixes them up or looks at the first alone is seen.
const (
	clusterRun = `{"kind":"run","run":"r1","part":"B","commit":"abc","format":2}`

	reqCreate = `{"kind":"request","start":1,"end":2,"who":"one","op":"create","resource":"statefulsets","name":"web","mark":"w1","ok":true,"version":"10","error":""}`
	reqUpdate = `{"kind":"request","start":3,"end":4,"who":"two","op":"update","resource":"deployments","name":"web","mark":"w2","ok":false,"version":"","error":"refused"}`
	reqDelete = `{"kind":"request","start":5,"end":6,"who":"one","op":"delete","resource":"configmaps","name":"ghost","ok":true,"version":"","error":""}`

	jsonPod = `{"name":"keep","uid":"u1","version":"11","marks":["w1"],"template_mark":"","phase":"Running","ready":true,"deleting":false}`
	// web-0 is gone after the list before, and web-1 comes up before the list after.
	jsonOldPod = `{"name":"web-0","uid":"u4","version":"14","marks":[],"template_mark":"w1","phase":"Running","ready":true,"deleting":true}`
	jsonNewPod = `{"name":"web-1","uid":"u5","version":"19","marks":[],"template_mark":"w2","phase":"Pending","ready":false,"deleting":false}`
	jsonSet    = `{"name":"web","uid":"u2","version":"12","marks":["w1","w2","w3"],"wanted":1,"template_mark":"w2","generation":2,` +
		`"observed_generation":1,"replicas":1,"ready_replicas":0,"updated_replicas":0}`
	jsonLaterSet = `{"name":"web","uid":"u2","version":"18","marks":["w1","w2","w3"],"wanted":1,"template_mark":"w2","generation":2,` +
		`"observed_generation":2,"replicas":1,"ready_replicas":1,"updated_replicas":1}`
	jsonMap = `{"name":"count","uid":"u3","version":"13","marks":[]}`

	jsonBeforePods = `{"start":20,"end":21,"ok":true,"error":"","items":[` + jsonPod + `,` + jsonOldPod + `]}`
	jsonBeforeSets = `{"resource":"statefulsets","start":22,"end":23,"ok":true,"error":"","items":[` + jsonSet + `]}`
	jsonBefore     = `{"pods":` + jsonBeforePods + `,"objects":` + jsonBeforeSets + `}`
	jsonAfterPods  = `{"start":36,"end":37,"ok":true,"error":"","items":[` + jsonPod + `,` + jsonNewPod + `]}`
	jsonAfterSets  = `{"resource":"statefulsets","start":38,"end":39,"ok":true,"error":"","items":[` + jsonLaterSet + `]}`
	jsonAfter      = `{"pods":` + jsonAfterPods + `,"objects":` + jsonAfterSets + `}`

	jsonSetGet = `{"resource":"statefulsets","name":"web","start":24,"end":25,"ok":true,"error":"","found":true,"object":` + jsonSet + `}`
	jsonPodGet = `{"resource":"pods","name":"keep","start":26,"end":27,"ok":true,"error":"","found":true,"pod":` + jsonPod + `}`
	jsonGone   = `{"resource":"pods","name":"web-0","start":28,"end":29,"ok":true,"error":"","found":false}`
	jsonFailed = `{"resource":"pods","name":"web-2","start":30,"end":31,"ok":false,"error":"refused"}`

	jsonContainer  = `{"name":"pause","attempt":0,"state":"CONTAINER_RUNNING"}`
	jsonSidecar    = `{"name":"web","attempt":1,"state":"CONTAINER_RUNNING"}`
	jsonNodePod    = `{"sandbox":"s1","name":"keep","uid":"u1","mark":"w1","containers":[` + jsonContainer + `]}`
	jsonNewSandbox = `{"sandbox":"s2","name":"web-1","uid":"u5","mark":"w2","containers":[` + jsonContainer + `,` + jsonSidecar + `]}`
	// A second sandbox of the same Pod.
	jsonBarePod  = `{"sandbox":"s3","name":"web-1","uid":"u5","mark":"w2","containers":[]}`
	jsonNodePods = `[` + jsonNodePod + `,` + jsonNewSandbox + `,` + jsonBarePod + `]`
	jsonNode     = `{"start":32,"end":33,"ok":true,"error":"","items":` + jsonNodePods + `}`

	jsonSixPrograms = `"apiserver":{"attempt":1,"state":"CONTAINER_RUNNING","start":11},` +
		`"etcd":{"attempt":0,"state":"CONTAINER_RUNNING","start":12},` +
		`"controller_manager":{"attempt":0,"state":"CONTAINER_RUNNING","start":13},` +
		`"scheduler":{"attempt":0,"state":"CONTAINER_RUNNING","start":14},` +
		`"kubelet":{"state":"active","start":15},"minus":{"state":"failed","start":16}`
	jsonPrograms = `{"start":34,"end":35,"ok":true,"error":"",` + jsonSixPrograms + `}`

	fullRound = `{"kind":"round","start":19,"end":50,"before":` + jsonBefore + `,"after":` + jsonAfter +
		`,"gets":[` + jsonSetGet + `,` + jsonPodGet + `,` + jsonGone + `,` + jsonFailed + `]` +
		`,"node":` + jsonNode + `,"programs":` + jsonPrograms + `}`

	// A round in which the API server was away and neither crictl nor systemctl answered.
	jsonBlindNode     = `{"start":53,"end":53,"ok":false,"error":"crictl: no answer","items":[]}`
	jsonBlindPrograms = `{"start":54,"end":54,"ok":false,"error":"systemctl: no answer"}`
	blindRound        = `{"kind":"round","start":51,"end":56,` +
		`"before":{"pods":{"start":51,"end":51,"ok":false,"error":"refused","items":[]},` +
		`"objects":{"resource":"configmaps","start":51,"end":51,"ok":false,"error":"refused","items":[]}},` +
		`"after":{"pods":{"start":55,"end":55,"ok":true,"error":"","items":[]},` +
		`"objects":{"resource":"configmaps","start":55,"end":55,"ok":true,"error":"","items":[` + jsonMap + `]}},` +
		`"gets":[{"resource":"configmaps","name":"count","start":52,"end":52,"ok":false,"error":"refused"}],` +
		`"node":` + jsonBlindNode + `,"programs":` + jsonBlindPrograms + `}`

	// A get that found a ConfigMap, and a get of a Pod of the same name, which there is not.
	jsonGhost    = `{"name":"ghost","uid":"u6","version":"22","marks":["w1"]}`
	jsonMapGet   = `{"resource":"configmaps","name":"ghost","start":59,"end":59,"ok":true,"error":"","found":true,"object":` + jsonGhost + `}`
	jsonNoGhost  = `{"resource":"pods","name":"ghost","start":60,"end":60,"ok":true,"error":"","found":false}`
	jsonGhosts   = `{"resource":"configmaps","start":58,"end":58,"ok":true,"error":"","items":[` + jsonGhost + `]}`
	jsonMapLists = `{"pods":{"start":57,"end":57,"ok":true,"error":"","items":[]},"objects":` + jsonGhosts + `}`
	// The same two lists, asked again after the programs.
	jsonMapAfter = `{"pods":{"start":63,"end":63,"ok":true,"error":"","items":[]},` +
		`"objects":{"resource":"configmaps","start":64,"end":64,"ok":true,"error":"","items":[` + jsonGhost + `]}}`
	mapRound = `{"kind":"round","start":57,"end":64,"before":` + jsonMapLists + `,"after":` + jsonMapAfter +
		`,"gets":[` + jsonMapGet + `,` + jsonNoGhost + `]` +
		`,"node":{"start":61,"end":61,"ok":true,"error":"","items":[]},` +
		`"programs":{"start":62,"end":62,"ok":true,"error":"",` + jsonSixPrograms + `}}`

	jsonPairList = `{"start":72,"end":73,"ok":true,"error":"","items":[` + jsonPod + `]}`
	fullPair     = `{"kind":"pair","outage":"put-back-old","get":{"resource":"pods","name":"ghost","start":70,"end":71,"ok":true,"error":"","found":false},` +
		`"list":` + jsonPairList + `}`
	fullStep      = `{"kind":"step","what":"apiserver","start":74,"ready":75}`
	clusterOutage = `{"kind":"outage","what":"copy","start":76,"ready":77,"failed":0}`

	alertsRun   = `{"kind":"run","run":"r1","part":"B","commit":"abc","format":2}`
	fullReading = `{"kind":"reading","t":80,"data":true,"alerts":[{"name":"KubePodNotReady","state":"firing","object":"default/web-0"},` +
		`{"name":"KubePodCrashLooping","state":"pending","object":"default/web-1"}]}`
	gapReading = `{"kind":"reading","t":81,"data":false,"alerts":[]}`
)

func clusterLines() []string {
	return []string{clusterRun, reqCreate, reqUpdate, reqDelete, fullRound, blindRound, mapRound, fullPair, fullStep, clusterOutage,
		`{"kind":"end","lines":10}`}
}

func alertLines() []string {
	return []string{alertsRun, fullReading, gapReading, `{"kind":"end","lines":3}`}
}
