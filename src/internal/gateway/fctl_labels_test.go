package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A label removed in the gateway is removed from the flightctl device too
// (flightctl gives the device the labels of the enrollment request).
func TestSyncDeviceLabelsReplacesFlightctlLabels(t *testing.T) {
	var got []map[string]interface{}
	var ct string
	calls := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != http.MethodPatch || r.URL.Path != "/api/v1/devices/dev-1" {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		ct = r.Header.Get("Content-Type")
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &got)
		w.WriteHeader(200)
		_, _ = w.Write([]byte("{}"))
	}))
	defer srv.Close()
	o, err := newOIDCIssuer(t.TempDir(), "https://gw.example")
	if err != nil {
		t.Fatal(err)
	}
	f := &Flightctl{base: srv.URL, http: srv.Client(), oidc: o, events: NewEventLog(10)}
	g := &Gateway{Fctl: f}

	want := map[string]string{"margo.org/client-id": "dev-1", "line": "line-1"}
	dev := map[string]interface{}{"metadata": map[string]interface{}{"labels": map[string]interface{}{
		"margo.org/client-id": "dev-1", "line": "line-1", "site": "Osaka"}}}
	g.syncDeviceLabels("dev-1", dev, want)
	if calls != 1 || ct != "application/json-patch+json" {
		t.Fatalf("calls=%d content-type=%q", calls, ct)
	}
	if len(got) != 1 || got[0]["op"] != "add" || got[0]["path"] != "/metadata/labels" {
		t.Fatalf("patch = %v", got)
	}
	v, _ := got[0]["value"].(map[string]interface{})
	if len(v) != 2 || v["line"] != "line-1" || v["site"] != nil {
		t.Fatalf("labels sent = %v", v)
	}
	// equal labels: nothing is written
	g.syncDeviceLabels("dev-1", dev, want)
	if calls != 1 {
		t.Fatalf("labels already equal, but flightctl was called again (%d)", calls)
	}
}
