package gateway

// Container devices (vendor extension of the demo): Margo devices that run as
// bootc containers on the host instead of VMs (images/device,
// deploy/container-devices.sh). They are "bought" through zero-touch
// onboarding: the factory issues their device certificate, they boot and
// onboard themselves, and they can be logged in to and run applications like
// the VM devices.
//
// Creating a container needs the host's podman, which the gateway container
// cannot reach. As with the mode switch, the gateway only drops a request file
// into <data>/container-devices/requests/; the host's systemd path unit
// margo-container-devices.path runs deploy/container-devices.sh process, which
// writes inventory.json, status.json and log.txt next to it.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const maxContainerDevices = 10

var labelValue = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._-]{0,61}[A-Za-z0-9])?$`)

func (g *Gateway) containerDevicesDir() string {
	return filepath.Join(g.Cfg.DataDir, "container-devices")
}

type containerDevice struct {
	Name      string `json:"name"`
	Address   string `json:"address"`
	Serial    string `json:"serial"`
	Site      string `json:"site,omitempty"`
	Line      string `json:"line,omitempty"`
	Claimed   bool   `json:"claimed"`
	Mode      string `json:"mode"`  // mode the container was created in
	State     string `json:"state"` // podman container state, "missing" when not created
	CreatedAt string `json:"createdAt,omitempty"`
	// filled in by the gateway
	ClientID string `json:"clientId,omitempty"`
	Phase    string `json:"phase"` // booting | waiting-for-claim | waiting-for-approval | onboarded | stopped
	// a client record exists for the device (also while its container is stopped)
	Onboarded bool `json:"onboarded,omitempty"`
}

func (g *Gateway) readContainerDevices() []*containerDevice {
	out := []*containerDevice{}
	b, err := os.ReadFile(filepath.Join(g.containerDevicesDir(), "inventory.json"))
	if err != nil {
		return out
	}
	_ = json.Unmarshal(b, &out)
	return out
}

// apiContainerDevices (GET /wfm/v1/container-devices).
func (g *Gateway) apiContainerDevices(w http.ResponseWriter, r *http.Request) error {
	d := g.containerDevicesDir()
	devs := g.readContainerDevices()
	g.Store.RLock()
	for _, cd := range devs {
		cd.Phase = "booting"
		for _, c := range g.Store.S.Claims {
			if c.Serial == cd.Serial {
				cd.ClientID = c.ClientID
			}
		}
		for _, a := range g.Store.S.Attempts {
			if a.Serial == cd.Serial {
				cd.Phase = "waiting-for-claim"
			}
		}
		for id, cl := range g.Store.S.Clients {
			if (cl.ZTP != nil && cl.ZTP.Serial == cd.Serial) || (!g.Standalone() && cl.FlightctlDevice != "" && cl.Labels["margo.org/serial"] == cd.Serial) ||
				(!g.Standalone() && cl.FlightctlDevice != "" && cd.ClientID == "" && id == cd.Name) {
				cd.ClientID, cd.Phase, cd.Onboarded = id, "onboarded", true
			}
		}
		if cd.Phase == "booting" && !g.Standalone() && cd.State == "running" {
			cd.Phase = "waiting-for-approval" // until the enrollment request is approved
		}
		if cd.State != "running" {
			cd.Phase = "stopped"
		}
	}
	g.Store.RUnlock()
	out := map[string]interface{}{"mode": g.currentMode(), "available": false, "devices": devs, "max": maxContainerDevices, "log": ""}
	if _, err := os.Stat(filepath.Join(d, "helper-installed")); err == nil {
		out["available"] = true
	}
	if b, err := os.ReadFile(filepath.Join(d, "status.json")); err == nil {
		var st map[string]interface{}
		if json.Unmarshal(b, &st) == nil {
			out["status"] = st
		}
	}
	if m, _ := filepath.Glob(filepath.Join(d, "requests", "*.json")); len(m) > 0 {
		out["pending"] = len(m)
	}
	if b, err := os.ReadFile(filepath.Join(d, "log.txt")); err == nil {
		lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
		if len(lines) > 120 {
			lines = lines[len(lines)-120:]
		}
		out["log"] = strings.Join(lines, "\n")
	}
	writeJSON(w, 200, out)
	return nil
}

func (g *Gateway) containerDeviceRequest(req map[string]interface{}) error {
	d := g.containerDevicesDir()
	if _, err := os.Stat(filepath.Join(d, "helper-installed")); err != nil {
		return &APIError{Status: 503, Msg: "the host-side container device helper is not installed (deploy/container-devices.sh helper install)"}
	}
	rd := filepath.Join(d, "requests")
	if err := os.MkdirAll(rd, 0o755); err != nil {
		return err
	}
	req["requestedAt"] = time.Now().UTC().Format(time.RFC3339)
	body, _ := json.Marshal(req)
	name := fmt.Sprintf("%d.json", time.Now().UnixNano())
	tmp := filepath.Join(rd, "."+name+".tmp")
	if err := os.WriteFile(tmp, body, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(rd, name)) // atomic: the path unit sees a complete file
}

// apiContainerDevicesAdd (POST /wfm/v1/container-devices {"count", "site", "line", "claim"}):
// the operator buys devices; the factory issues their device certificates and powers them on.
func (g *Gateway) apiContainerDevicesAdd(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Count int    `json:"count"`
		Site  string `json:"site"`
		Line  string `json:"line"`
		Claim bool   `json:"claim"`
	}
	if err := readJSON(r, &req); err != nil {
		return err
	}
	if req.Count == 0 {
		req.Count = 1
	}
	n := len(g.readContainerDevices())
	if req.Count < 1 || n+req.Count > maxContainerDevices {
		return &APIError{Status: 422, Msg: fmt.Sprintf("at most %d container devices (now %d)", maxContainerDevices, n)}
	}
	req.Site, req.Line = strings.TrimSpace(req.Site), strings.TrimSpace(req.Line)
	for _, v := range []string{req.Site, req.Line} {
		if v != "" && !labelValue.MatchString(v) {
			return &APIError{Status: 422, Msg: "site and line MUST be label values (letters, digits, '.', '-', '_'; no spaces)"}
		}
	}
	if err := g.containerDeviceRequest(map[string]interface{}{"action": "add", "count": req.Count, "site": req.Site, "line": req.Line, "claim": req.Claim}); err != nil {
		return err
	}
	g.Events.Add(Event{Channel: "gateway", Summary: fmt.Sprintf("%d container device(s) ordered (zero-touch onboarding)", req.Count)})
	writeJSON(w, 202, map[string]int{"count": req.Count})
	return nil
}

// apiContainerDeviceRemove (DELETE /wfm/v1/container-devices/{name}; "all" removes every one).
func (g *Gateway) apiContainerDeviceRemove(w http.ResponseWriter, r *http.Request) error {
	name := r.PathValue("name")
	if name != "all" {
		found := false
		for _, cd := range g.readContainerDevices() {
			found = found || cd.Name == name
		}
		if !found {
			return &APIError{Status: 404, Msg: "unknown container device"}
		}
	}
	if err := g.containerDeviceRequest(map[string]interface{}{"action": "remove", "name": name}); err != nil {
		return err
	}
	g.Events.Add(Event{Channel: "gateway", Summary: "container device removal requested: " + name})
	w.WriteHeader(202)
	return nil
}
