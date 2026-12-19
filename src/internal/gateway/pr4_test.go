package gateway

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/margo-demo/margo/pkg/margo"
)

// testGateway is a gateway with only the parts the Workload Management API
// handlers and the flightctl adapter touch (no PKI, no listeners).
func testGateway(t *testing.T) *Gateway {
	t.Helper()
	dir := t.TempDir()
	st, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	st.S.Settings.RateLimitPerMinute = 0
	return &Gateway{Cfg: Config{TrustDomain: "margo.test", WFMID: "wfm"}, Store: st, Events: NewEventLog(100),
		limiter: newRateLimiter(), syncCh: make(chan string, 8), blobs: newBlobCache(filepath.Join(dir, "blobs"))}
}

func addClient(g *Gateway, id string) *ClientRecord {
	cl := &ClientRecord{ClientID: id, Status: "active", SPIFFEID: "spiffe://margo.test/margo/wfm/wfm/client/" + id, Role: "device"}
	g.Store.S.Clients[id] = cl
	return cl
}

// call sends a request to the Workload Management API as an authenticated client.
// rawPath is sent as written (so %2F stays encoded, as on the wire).
func call(t *testing.T, g *Gateway, client, method, rawPath, body string) (*httptest.ResponseRecorder, map[string]interface{}) {
	t.Helper()
	r := httptest.NewRequest(method, "https://wfm.test"+rawPath, strings.NewReader(body))
	id, _ := url.Parse("spiffe://margo.test/margo/wfm/wfm/client/" + client)
	r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{{URIs: []*url.URL{id}}}}
	w := httptest.NewRecorder()
	g.wfmHandler().ServeHTTP(w, r)
	var p map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &p)
	return w, p
}

const testProfile = `{"characteristics":[
 {"key":"margo.org/resource/cpu","properties":{"cpus":[{"cores":2,"architecture":"amd64"}]}},
 {"key":"margo.org/resource/memory","properties":{"available":2}},
 {"key":"margo.org/resource/storage","properties":{"available":8}},
 {"key":"margo.org/peripherals","properties":{"peripherals":[]}},
 {"key":"margo.org/interfaces","properties":{"interfaces":[{"type":"ethernet"}]}},
 {"key":"margo.org/deployment/compose","properties":{}}]}`

func problemIs(p map[string]interface{}, kind string) bool {
	s, _ := p["type"].(string)
	return s == margo.ProblemBase+kind
}

func TestProfileRouteParameterIsPercentDecoded(t *testing.T) {
	g := testGateway(t)
	addClient(g, "gw-01")

	if w, p := call(t, g, "gw-01", "PUT", "/api/v1/profile/gw-01%2Fsensor-b", testProfile); w.Code != 404 || !problemIs(p, "gateway-not-found") {
		t.Fatalf("When a child is reported before its gateway it should be 404 gateway-not-found: %d %v", w.Code, p)
	}
	if w, _ := call(t, g, "gw-01", "PUT", "/api/v1/profile/gw-01", testProfile); w.Code != 201 {
		t.Fatalf("When the gateway reports its profile first it should be 201: %d %s", w.Code, w.Body)
	}
	if w, _ := call(t, g, "gw-01", "PUT", "/api/v1/profile/gw-01%2Fsensor-b", testProfile); w.Code != 201 {
		t.Fatalf("When a child is sent as gw%%2Fchild it should be 201: %d %s", w.Code, w.Body)
	}
	tr := g.Store.S.Targets[TargetKey("gw-01", "gw-01/sensor-b")]
	if tr == nil || tr.WorkloadTargetID != "gw-01/sensor-b" || tr.Parent != "gw-01" {
		t.Fatalf("When the route parameter is decoded the target should be stored as gw-01/sensor-b: %+v", g.Store.S.Targets)
	}
	if w, _ := call(t, g, "gw-01", "PUT", "/api/v1/profile/gw-01%2fsensor-b", testProfile); w.Code != 200 {
		t.Errorf("When the same child is sent again (lower-case %%2f) it should replace the profile with 200: %d", w.Code)
	}
	// {workloadTargetId} is one path segment: a literal "/" matches no route
	if w, p := call(t, g, "gw-01", "PUT", "/api/v1/profile/gw-01/sensor-b", testProfile); w.Code != 404 || problemIs(p, "workload-target-not-found") || problemIs(p, "gateway-not-found") {
		t.Errorf("When the separator is not encoded it should match no route (plain 404): %d %v", w.Code, p)
	}
	if w, p := call(t, g, "gw-01", "PUT", "/api/v1/profile/gw-01%2F%2A", testProfile); w.Code != 400 || !problemIs(p, "invalid-request") {
		t.Errorf("When the decoded id has reserved characters it should be 400 invalid-request: %d %v", w.Code, p)
	}
	if w, _ := call(t, g, "gw-01", "PUT", "/api/v1/profile/mapping/gw-01%2Fsensor-b", `{"cpu":{"key":"margo.org/resource/cpu","property":"$.cpus[0].cores"}}`); w.Code != 201 {
		t.Errorf("When a mapping is put for an encoded child it should be 201: %d %s", w.Code, w.Body)
	}
}

func TestWorkloadTargetNotFoundProblem(t *testing.T) {
	g := testGateway(t)
	addClient(g, "gw-01")
	call(t, g, "gw-01", "PUT", "/api/v1/profile/gw-01", testProfile)
	call(t, g, "gw-01", "PUT", "/api/v1/profile/gw-01%2Fsensor-b", testProfile)

	for _, c := range []struct{ method, path string }{
		{"DELETE", "/api/v1/profile/unknown"},
		{"DELETE", "/api/v1/profile/gw-01%2Funknown"},
		{"PUT", "/api/v1/profile/mapping/gw-01%2Funknown"},
		{"DELETE", "/api/v1/profile/mapping/gw-01%2Fsensor-b"}, // target exists, no mapping
	} {
		w, p := call(t, g, "gw-01", c.method, c.path, `{}`)
		if w.Code != 404 || !problemIs(p, "workload-target-not-found") {
			t.Errorf("%s %s: want 404 workload-target-not-found, got %d %v", c.method, c.path, w.Code, p)
		}
		if strings.Contains(w.Body.String(), "device-not-found") {
			t.Errorf("%s %s: the Preview Release 3 problem type must not be used: %s", c.method, c.path, w.Body)
		}
		if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/problem+json") {
			t.Errorf("%s %s: Content-Type %q", c.method, c.path, ct)
		}
		if inst, _ := p["instance"].(string); inst != c.path {
			t.Errorf("%s %s: instance should be the path as sent (still encoded), got %q", c.method, c.path, inst)
		}
	}
	// deleting a gateway removes the children it fronts
	if w, _ := call(t, g, "gw-01", "DELETE", "/api/v1/profile/gw-01", ""); w.Code != 204 || len(g.Store.S.Targets) != 0 {
		t.Errorf("When the gateway profile is deleted its children should go too: %d %v", w.Code, g.Store.S.Targets)
	}
}

func testDeployment(id, client, target string, comps ...string) *DeploymentRecord {
	doc := &margo.ApplicationDeployment{ID: id, Metadata: margo.DeploymentMetadata{Name: "app", Namespace: "margo", WorkloadTargetID: target}}
	doc.Spec.ApplicationID = "com-example-app"
	doc.Spec.DeploymentProfile.Key = margo.DeploymentKeyCompose
	for _, c := range comps {
		doc.Spec.DeploymentProfile.Components = append(doc.Spec.DeploymentProfile.Components, margo.Component{Name: c})
	}
	return &DeploymentRecord{ID: id, ClientID: client, WorkloadTargetID: target, Doc: doc, Phase: "active"}
}

func TestStatusReportRequiresWorkloadTargetID(t *testing.T) {
	g := testGateway(t)
	cl := addClient(g, "gw-01")
	cl.ManifestVersion = 3
	const id = "11111111-2222-3333-4444-555555555555"
	g.Store.S.Deployments[id] = testDeployment(id, "gw-01", "gw-01/*", "web")
	path := "/api/v1/deployments/" + id + "/status"

	old := `{"deploymentId":"` + id + `","deviceId":"gw-01/sensor-b","adoptedManifestVersion":3,"status":{"state":"installed"},"components":[{"name":"web","state":"installed"}]}`
	if w, p := call(t, g, "gw-01", "POST", path, old); w.Code != 422 || !problemIs(p, "semantic-error") || !strings.Contains(w.Body.String(), "workloadTargetId") {
		t.Fatalf("When a report carries deviceId instead of workloadTargetId it should be 422 naming the member: %d %s", w.Code, w.Body)
	}
	cur := strings.Replace(old, "deviceId", "workloadTargetId", 1)
	if w, _ := call(t, g, "gw-01", "POST", path, cur); w.Code != 201 {
		t.Fatalf("When the first report is valid it should be 201: %d %s", w.Code, w.Body)
	}
	if w, _ := call(t, g, "gw-01", "POST", path, cur); w.Code != 200 {
		t.Errorf("When the report is repeated it should be 200: %d", w.Code)
	}
	rec := g.Store.S.Deployments[id]
	if rec.Status == nil || rec.Status.WorkloadTargetID != "gw-01/sensor-b" || len(rec.StatusHistory) != 1 || rec.StatusHistory[0].WorkloadTargetID != "gw-01/sensor-b" {
		t.Errorf("When a report is accepted the reporting Workload Target should be recorded: %+v %+v", rec.Status, rec.StatusHistory)
	}
}

func TestLegacyStateIsUpgradedAndRerendered(t *testing.T) {
	dir := t.TempDir()
	const id = "11111111-2222-3333-4444-555555555555"
	legacyYAML := "id: " + id + "\nmetadata:\n    name: app\n    namespace: margo\n    deviceId: gw-01/sensor-b\nspec:\n    applicationId: com-example-app\n"
	state := map[string]interface{}{
		"clients": map[string]interface{}{"gw-01": map[string]interface{}{"clientId": "gw-01", "status": "active", "manifestVersion": 7,
			"manifestJson": `{"manifestVersion":7}`, "manifestKey": id + "@sha256:old"}},
		"targets": map[string]interface{}{"gw-01|gw-01/sensor-b": map[string]interface{}{"clientId": "gw-01", "deviceId": "gw-01/sensor-b", "parent": "gw-01"}},
		"deployments": map[string]interface{}{id: map[string]interface{}{"id": id, "clientId": "gw-01", "deviceId": "gw-01/sensor-b", "phase": "active",
			"yaml": legacyYAML, "digest": "sha256:old", "digests": []string{"sha256:old"},
			"doc": map[string]interface{}{"id": id, "metadata": map[string]interface{}{"name": "app", "namespace": "margo", "deviceId": "gw-01/sensor-b"},
				"spec": map[string]interface{}{"applicationId": "com-example-app", "deploymentProfile": map[string]interface{}{"key": "margo.org/deployment/compose",
					"components": []interface{}{map[string]interface{}{"name": "web"}}}}},
			"status": map[string]interface{}{"deploymentId": id, "deviceId": "gw-01/sensor-b", "adoptedManifestVersion": 7, "status": map[string]interface{}{"state": "installed"}}}},
	}
	b, _ := json.Marshal(state)
	if err := os.WriteFile(filepath.Join(dir, "state.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	rec := st.S.Deployments[id]
	if tr := st.S.Targets["gw-01|gw-01/sensor-b"]; tr == nil || tr.WorkloadTargetID != "gw-01/sensor-b" {
		t.Fatalf("When an old state.json is opened the targets should load: %+v", st.S.Targets)
	}
	if rec.WorkloadTargetID != "gw-01/sensor-b" || rec.Doc.Metadata.WorkloadTargetID != "gw-01/sensor-b" || rec.Status.WorkloadTargetID != "gw-01/sensor-b" {
		t.Fatalf("When an old state.json is opened the deployment should load with workloadTargetId: %+v", rec)
	}

	g := &Gateway{Store: st, Events: NewEventLog(10), syncCh: make(chan string, 8), blobs: newBlobCache(filepath.Join(dir, "blobs"))}
	g.rerenderLegacyDeployments()
	if strings.Contains(rec.YAML, "deviceId") || !strings.Contains(rec.YAML, "workloadTargetId: gw-01/sensor-b") {
		t.Errorf("When re-rendered the document should use metadata.workloadTargetId:\n%s", rec.YAML)
	}
	if rec.Digest == "sha256:old" || rec.Digest != margo.Digest([]byte(rec.YAML)) || rec.Digests[len(rec.Digests)-1] != rec.Digest {
		t.Errorf("When re-rendered the digest should follow the new document: %s %v", rec.Digest, rec.Digests)
	}
	if y, ok := g.blobs.Get(rec.Digest); !ok || string(y) != rec.YAML {
		t.Errorf("When re-rendered the new document should be served by its digest")
	}
	cl := st.S.Clients["gw-01"]
	if cl.ManifestVersion != 8 || !strings.Contains(cl.ManifestJSON, rec.Digest) {
		t.Errorf("When a document changes the client should get a newer State Manifest: v%d %s", cl.ManifestVersion, cl.ManifestJSON)
	}
	// the upgrade is persisted, and a second start changes nothing
	saved, _ := os.ReadFile(filepath.Join(dir, "state.json"))
	if strings.Contains(string(saved), "deviceId") {
		t.Errorf("When saved the state should no longer contain deviceId")
	}
	g.rerenderLegacyDeployments()
	if cl.ManifestVersion != 8 {
		t.Errorf("When nothing is left to re-render the manifestVersion should not move: %d", cl.ManifestVersion)
	}
}

// fctlDevice is a flightctl Device resource as the flightctl API returns it.
func fctlDevice(apps ...map[string]interface{}) map[string]interface{} {
	as := []interface{}{}
	for _, a := range apps {
		as = append(as, a)
	}
	return map[string]interface{}{
		"metadata": map[string]interface{}{"name": "fc-edge-01"},
		"status": map[string]interface{}{
			"lastSeen":     "2026-12-19T12:00:00Z",
			"updated":      map[string]interface{}{"status": "UpToDate"},
			"applications": as,
			"systemInfo": map[string]interface{}{"architecture": "x86_64", "cpuCores": "2", "cpuProcessors": "4", "memoryTotalKb": "4194304",
				"biosVendor": "SeaBIOS", "productName": "KVM", "productSerial": "S-1", "netInterfaceDefault": "enp1s0", "netIpDefault": "192.168.150.11/24",
				"hostname": "edge-01", "customInfo": map[string]interface{}{"margoMemoryAvailableGiB": "2.34", "margoStorageAvailableGiB": "27.25"}},
		},
	}
}

func TestFlightctlAdapterProfile(t *testing.T) {
	chars, ext, seen := adapterProfile(fctlDevice(map[string]interface{}{"name": "margo-otel-collector", "status": "Running"}), map[string]string{"margo.org/k8s": "true"})
	body, _ := json.Marshal(margo.Profile{Characteristics: chars})
	if _, kind, errs := margo.ParseProfile(body); kind != "" || len(errs) > 0 {
		t.Fatalf("When a profile is derived from flightctl it should be a valid Margo profile: %s %v", kind, errs)
	}
	idx := map[string]interface{}{}
	for _, c := range chars {
		idx[c.Key] = c.Properties
	}
	cpu, _ := margo.JSONPointer(idx["margo.org/resource/cpu"], "/cpus/0")
	if m, _ := cpu.(map[string]interface{}); m["architecture"] != "amd64" || fmt.Sprint(m["cores"]) != "4" {
		t.Errorf("When systemInfo says x86_64 with 4 processors the CPU should be amd64/4: %v", cpu)
	}
	if m, _ := idx["margo.org/resource/memory"].(map[string]interface{}); m["available"] != 2.3 {
		t.Errorf("When the device reports available memory it should be used (rounded down to 0.1): %v", m)
	}
	if m, _ := idx["margo.org/resource/storage"].(map[string]interface{}); m["available"] != 27.2 {
		t.Errorf("storage: %v", m)
	}
	if _, ok := idx[margo.DeploymentKeyCompose]; !ok {
		t.Errorf("When derived the profile should offer Compose")
	}
	if _, ok := idx[margo.DeploymentKeyHelm]; !ok {
		t.Errorf("When the device is labelled margo.org/k8s=true the profile should offer Helm")
	}
	if m, _ := idx[margo.CharServices].(map[string]interface{}); m["otelCollector"] != true {
		t.Errorf("When the collector application runs it should be reported: %v", m)
	}
	host, _ := ext[ExtensionKey].(map[string]interface{})["host"].(map[string]interface{})
	if host["address"] != "192.168.150.11" || host["mode"] != "flightctl" {
		t.Errorf("host extension: %v", host)
	}
	if seen.IsZero() {
		t.Errorf("When flightctl reports lastSeen it should be parsed")
	}
	chars, _, _ = adapterProfile(fctlDevice(), map[string]string{})
	for _, c := range chars {
		if c.Key == margo.DeploymentKeyHelm {
			t.Errorf("When the device has no Kubernetes label the profile should not offer Helm")
		}
	}
}

func TestFlightctlAdapterStatusCarriesWorkloadTargetID(t *testing.T) {
	g := testGateway(t)
	cl := addClient(g, "edge-01")
	cl.FlightctlDevice, cl.ManifestVersion = "fc-edge-01", 5
	const id = "11111111-2222-3333-4444-555555555555"
	d := testDeployment(id, "edge-01", "edge-01", "db", "web")
	d.Southbound = SouthboundState{Mode: "flightctl", Synced: true, ManifestVersion: 4}
	g.Store.S.Deployments[id] = d
	// a child target left over from standalone mode must not survive: there is no Margo client on the device
	g.Store.S.Targets[TargetKey("edge-01", "edge-01/child")] = &TargetRecord{ClientID: "edge-01", WorkloadTargetID: "edge-01/child"}
	app := func(c, status string) map[string]interface{} {
		return map[string]interface{}{"name": AppName(id, c), "status": status, "ready": "1/1", "restarts": 0}
	}
	want := func(step, overall string, comps ...string) {
		t.Helper()
		s := d.Status
		if s == nil || s.WorkloadTargetID != "edge-01" || s.DeploymentID != id {
			t.Fatalf("%s: the derived report should carry deploymentId and workloadTargetId: %+v", step, s)
		}
		if errs := margo.ValidateStatus(s); len(errs) > 0 {
			t.Fatalf("%s: the derived report should be a valid Deployment Status: %v", step, errs)
		}
		var got []string
		for _, c := range s.Components {
			got = append(got, c.Name+"="+c.State)
		}
		if s.Status.State != overall || strings.Join(got, ",") != strings.Join(comps, ",") {
			t.Errorf("%s: got %s [%s], want %s %v", step, s.Status.State, strings.Join(got, ","), overall, comps)
		}
	}

	g.adaptDevice("edge-01", fctlDevice())
	want("handed to flightctl, not reported yet", margo.StateInstalling, "db=installing", "web=installing")
	if d.Status.AdoptedManifestVersion != 4 {
		t.Errorf("When derived the adopted version should be the one handed to flightctl: %d", d.Status.AdoptedManifestVersion)
	}
	if tr := g.Store.S.Targets[TargetKey("edge-01", "edge-01")]; tr == nil || tr.WorkloadTargetID != "edge-01" || len(g.Store.S.Targets) != 1 {
		t.Errorf("When adapted the device should have exactly its own Workload Target: %v", g.Store.S.Targets)
	}

	g.adaptDevice("edge-01", fctlDevice(app("db", "Running"), app("web", "Starting")))
	want("one application starting", margo.StateInstalling, "db=installed", "web=installing")

	g.adaptDevice("edge-01", fctlDevice(app("db", "Running"), app("web", "Running")))
	want("all running", margo.StateInstalled, "db=installed", "web=installed")
	n := len(d.StatusHistory)
	g.adaptDevice("edge-01", fctlDevice(app("db", "Running"), app("web", "Running")))
	if len(d.StatusHistory) != n {
		t.Errorf("When nothing changed no new report should be recorded")
	}
	for _, h := range d.StatusHistory {
		if h.WorkloadTargetID != "edge-01" {
			t.Errorf("history entry without workloadTargetId: %+v", h)
		}
	}

	g.adaptDevice("edge-01", fctlDevice(app("db", "Running"), app("web", "Error")))
	want("one application in Error", margo.StateFailed, "db=installed", "web=failed")
	if e := d.Status.Status.Error; e == nil || e.Code != "CONTAINER_EXITED" || e.Source != "web" {
		t.Errorf("When an application fails the error should name the component: %+v", e)
	}

	d.Phase = "deleting"
	g.adaptDevice("edge-01", fctlDevice(app("db", "Running")))
	want("removal in progress", margo.StateRemoving, "db=removing", "web=removed")
	if d.Status.AdoptedManifestVersion != 5 {
		t.Errorf("When removing the adopted version should be the current manifest: %d", d.Status.AdoptedManifestVersion)
	}
	g.adaptDevice("edge-01", fctlDevice())
	if d.Phase != "deleted" || d.Status.Status.State != margo.StateRemoved || d.Status.WorkloadTargetID != "edge-01" {
		t.Errorf("When flightctl no longer lists the applications the deployment should be removed: %s %+v", d.Phase, d.Status)
	}
}

func TestWFMHandlerRejectsUnknownClient(t *testing.T) {
	g := testGateway(t)
	if w, p := call(t, g, "stranger", "GET", "/api/v1/deployments", ""); w.Code != http.StatusForbidden || !problemIs(p, "not-authorized") {
		t.Errorf("When the client is not accepted it should be 403 not-authorized: %d %v", w.Code, p)
	}
}

func TestKeepOperatorLabels(t *testing.T) {
	old := map[string]string{"site": "Tokyo", "line": "line-1", "margo.org/onboarding": "zero-touch", "margo.org/role": "gateway"}
	got := keepOperatorLabels(old, map[string]string{"margo.org/client-id": "edge-01", "margo.org/role": "device", "line": "line-9"})
	want := map[string]string{"margo.org/client-id": "edge-01", "margo.org/role": "device", "site": "Tokyo", "line": "line-9"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("When a device is registered again it should keep operator labels and take the new margo.org/ labels: %v", got)
	}
	if got := keepOperatorLabels(nil, nil); got == nil || len(got) != 0 {
		t.Errorf("When there is nothing to keep it should return an empty map: %v", got)
	}
}
