package gateway

// Device simulator integration (cmd/margo-device-sim). "Adding N devices to a
// site" models the plant operator's purchase: the simulated manufacturer's CA
// is trusted, the N serial numbers are claimed with the site/line labels, and
// the devices are powered on — they onboard themselves (zero-touch) and become
// ordinary Margo WFM clients speaking the WM API.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/margo-demo/margo/pkg/spiffe"
)

func simURL() string {
	if v := os.Getenv("SIMULATOR_URL"); v != "" {
		return v
	}
	return "http://margo-device-sim:8099"
}

var simHTTP = &http.Client{Timeout: 10 * time.Second}

func (g *Gateway) apiSimulator(w http.ResponseWriter, r *http.Request) error {
	if !g.Standalone() { // simulated devices are Margo clients onboarding zero-touch: standalone mode only
		writeJSON(w, 200, map[string]interface{}{"available": false, "reason": "standalone-only", "devices": []interface{}{}})
		return nil
	}
	resp, err := simHTTP.Get(simURL() + "/devices")
	if err != nil {
		writeJSON(w, 200, map[string]interface{}{"available": false, "error": err.Error(), "devices": []interface{}{}})
		return nil
	}
	defer resp.Body.Close()
	var out map[string]interface{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if out == nil {
		out = map[string]interface{}{}
	}
	out["available"] = g.Standalone()
	writeJSON(w, 200, out)
	return nil
}

func (g *Gateway) apiSimulatorAdd(w http.ResponseWriter, r *http.Request) error {
	if !g.Standalone() {
		return &APIError{Status: 409, Msg: "the device simulator onboards zero-touch (standalone mode)"}
	}
	var req struct {
		Count int    `json:"count"`
		Site  string `json:"site"`
		Line  string `json:"line"`
		Model string `json:"model"`
	}
	if err := readJSON(r, &req); err != nil {
		return err
	}
	if req.Count < 1 || req.Count > 200 {
		return &APIError{Status: 422, Msg: "count MUST be between 1 and 200"}
	}
	req.Site = strings.TrimSpace(req.Site)
	if req.Site == "" {
		return &APIError{Status: 422, Msg: "site is required"}
	}
	// 1. trust the simulated manufacturer
	resp, err := simHTTP.Get(simURL() + "/ca")
	if err != nil {
		return &APIError{Status: 503, Msg: "device simulator not reachable: " + err.Error()}
	}
	caPEM, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	certs, err := spiffe.ParseCertsPEM(caPEM)
	if err != nil {
		return &APIError{Status: 502, Msg: "device simulator returned no CA certificate"}
	}
	mfrID := fingerprint16(certs[0].Raw)
	site := clientNameFor("", req.Site)
	g.Store.Lock()
	if g.Store.S.Manufacturers[mfrID] == nil {
		g.Store.S.Manufacturers[mfrID] = &Manufacturer{ID: mfrID, Name: certs[0].Subject.Organization[0], CertPEM: string(caPEM), AddedAt: time.Now()}
	}
	// 2. claim the serial numbers (the operator's purchase order)
	n := 0
	for _, c := range g.Store.S.Claims {
		if c.Manufacturer == mfrID && strings.HasPrefix(c.Serial, "KE-"+strings.ToUpper(site)+"-") {
			n++
		}
	}
	labels := map[string]string{"site": req.Site, "margo.org/simulated": "true"}
	if req.Line != "" {
		labels["line"] = req.Line
	}
	var serials []string
	for i := 0; i < req.Count; i++ {
		var sn string
		for {
			n++
			sn = fmt.Sprintf("KE-%s-%04d", strings.ToUpper(site), n)
			if g.Store.S.Claims[claimKey(mfrID, sn)] == nil {
				break
			}
		}
		g.Store.S.Claims[claimKey(mfrID, sn)] = &DeviceClaim{Key: claimKey(mfrID, sn), Manufacturer: mfrID, Serial: sn,
			ClientID: clientNameFor("sim-", sn[3:]), Role: "device", Labels: copyLabels(labels), Source: "operator", Status: "claimed", ClaimedAt: time.Now()}
		serials = append(serials, sn)
	}
	_ = g.Store.SaveLocked()
	g.Store.Unlock()
	// 3. power the devices on
	body, _ := json.Marshal(map[string]interface{}{"serials": serials, "model": req.Model})
	resp, err = simHTTP.Post(simURL()+"/devices", "application/json", bytes.NewReader(body))
	if err != nil {
		return &APIError{Status: 503, Msg: "device simulator not reachable: " + err.Error()}
	}
	resp.Body.Close()
	g.Events.Add(Event{Channel: "gateway", Summary: fmt.Sprintf("%d simulated devices claimed for site %s and powered on (zero-touch onboarding)", len(serials), req.Site)})
	writeJSON(w, 200, map[string]interface{}{"serials": serials})
	return nil
}

func (g *Gateway) apiSimulatorReset(w http.ResponseWriter, r *http.Request) error {
	removed := g.resetSimulator()
	g.Events.Add(Event{Channel: "gateway", Summary: fmt.Sprintf("device simulator reset: %d simulated devices removed", removed)})
	w.WriteHeader(204)
	return nil
}

// resetSimulator powers off every simulated device and forgets them (clients,
// their deployments, claims and onboarding attempts).
func (g *Gateway) resetSimulator() int {
	if req, err := http.NewRequest("DELETE", simURL()+"/devices", nil); err == nil {
		if resp, err := simHTTP.Do(req); err == nil {
			resp.Body.Close()
		}
	}
	g.Store.Lock()
	defer g.Store.Unlock()
	removed := 0
	for id, c := range g.Store.S.Clients {
		if c.Labels["margo.org/simulated"] != "true" {
			continue
		}
		g.forgetClientLocked(id)
		removed++
	}
	for k, c := range g.Store.S.Claims {
		if c.Labels["margo.org/simulated"] == "true" {
			delete(g.Store.S.Claims, k)
		}
	}
	for k := range g.Store.S.Attempts {
		if strings.Contains(k, "|KE-") {
			delete(g.Store.S.Attempts, k)
		}
	}
	_ = g.Store.SaveLocked()
	return removed
}

// forgetClientLocked removes a client with its targets and deployment records.
func (g *Gateway) forgetClientLocked(id string) {
	delete(g.Store.S.Clients, id)
	for k, t := range g.Store.S.Targets {
		if t.ClientID == id {
			delete(g.Store.S.Targets, k)
		}
	}
	for k, d := range g.Store.S.Deployments {
		if d.ClientID == id {
			delete(g.Store.S.Deployments, k)
		}
	}
}
