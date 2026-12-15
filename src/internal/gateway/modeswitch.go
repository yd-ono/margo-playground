package gateway

// Deployment-mode switch from the UI (vendor extension of the demo).
//
// Switching modes rebuilds the control plane on the host (podman, libvirt, the
// devices over SSH), which the gateway container cannot do itself. The gateway
// only drops a request file into its data directory; the host's systemd path
// unit margo-mode-switch.path (deploy/mode-switch.sh) notices it and runs
// deploy/uninstall.sh + deploy/up.sh, writing status.json and log.txt next to
// it. The gateway itself is replaced during the switch, so the files (not the
// gateway's memory) carry the progress across the restart.

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (g *Gateway) modeSwitchDir() string { return filepath.Join(g.Cfg.DataDir, "mode-switch") }

func (g *Gateway) currentMode() string {
	return map[bool]string{true: "standalone", false: "flightctl"}[g.Standalone()]
}

// apiModeSwitch (GET /wfm/v1/mode-switch): current mode, helper availability, progress.
func (g *Gateway) apiModeSwitch(w http.ResponseWriter, r *http.Request) error {
	d := g.modeSwitchDir()
	out := map[string]interface{}{"mode": g.currentMode(), "available": false, "status": nil, "log": ""}
	if _, err := os.Stat(filepath.Join(d, "helper-installed")); err == nil {
		out["available"] = true
	}
	if b, err := os.ReadFile(filepath.Join(d, "status.json")); err == nil {
		var st map[string]interface{}
		if json.Unmarshal(b, &st) == nil {
			out["status"] = st
		}
	}
	if _, err := os.Stat(filepath.Join(d, "request.json")); err == nil {
		out["pending"] = true
	}
	if b, err := os.ReadFile(filepath.Join(d, "log.txt")); err == nil {
		lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
		if len(lines) > 200 {
			lines = lines[len(lines)-200:]
		}
		out["log"] = strings.Join(lines, "\n")
	}
	writeJSON(w, 200, out)
	return nil
}

// apiModeSwitchStart (POST /wfm/v1/mode-switch {"mode": "standalone"|"flightctl"}).
func (g *Gateway) apiModeSwitchStart(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Mode string `json:"mode"`
	}
	if err := readJSON(r, &req); err != nil {
		return err
	}
	if req.Mode != "standalone" && req.Mode != "flightctl" {
		return &APIError{Status: 422, Msg: "mode MUST be standalone or flightctl"}
	}
	if req.Mode == g.currentMode() {
		return &APIError{Status: 409, Msg: "already in " + req.Mode + " mode"}
	}
	d := g.modeSwitchDir()
	if _, err := os.Stat(filepath.Join(d, "helper-installed")); err != nil {
		return &APIError{Status: 503, Msg: "the host-side mode switch helper is not installed (deploy/mode-switch.sh install)"}
	}
	if _, err := os.Stat(filepath.Join(d, "request.json")); err == nil {
		return &APIError{Status: 409, Msg: "a mode switch is already requested"}
	}
	if b, err := os.ReadFile(filepath.Join(d, "status.json")); err == nil {
		var st struct {
			State string `json:"state"`
		}
		if json.Unmarshal(b, &st) == nil && st.State == "running" {
			return &APIError{Status: 409, Msg: "a mode switch is already running"}
		}
	}
	body, _ := json.Marshal(map[string]string{"mode": req.Mode, "from": g.currentMode(), "requestedAt": time.Now().UTC().Format(time.RFC3339)})
	tmp := filepath.Join(d, ".request.tmp")
	if err := os.WriteFile(tmp, body, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(d, "request.json")); err != nil { // atomic: the path unit sees a complete file
		return err
	}
	g.Events.Add(Event{Channel: "gateway", Summary: "deployment mode switch requested: " + g.currentMode() + " → " + req.Mode})
	writeJSON(w, 202, map[string]string{"mode": req.Mode})
	return nil
}
