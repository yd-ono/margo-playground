package gateway

// flightctl adapter (flightctl mode)
//
// In flightctl mode the devices run only the flightctl agent: there is no
// Margo WFM client on them. The Margo Gateway is the upper layer and makes the
// existing fleet manager conform to the Margo workload management model by
// playing the WFM-client role for every flightctl device itself:
//
//   - Profile:   derived from the flightctl device status (systemInfo collected
//                by the agent, device-owner custom info, installed runtimes) and
//                stored exactly as a PUT /api/v1/profile/{id} would store it;
//   - desired state: the ApplicationDeployments of the device's State Manifest
//                are translated into the flightctl device spec (translate.go);
//   - Deployment Status: derived from the flightctl application status and
//                recorded exactly as a POST .../status report would be.
//
// The Margo semantics (states, aggregation, adoptedManifestVersion, error
// codes, removal by absence from the manifest) are kept; only the transport
// between WFM and device is flightctl's own.

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/margo-demo/margo/pkg/margo"
)

// AdapterAgent identifies profiles and statuses produced by the adapter.
const AdapterAgent = "flightctl-agent (via Margo Gateway adapter)"

func (g *Gateway) adapterLoop() {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for range t.C {
		g.adaptAll()
	}
}

func (g *Gateway) adaptAll() {
	g.Store.RLock()
	type pair struct {
		id, dev string
		labels  map[string]string
	}
	var ps []pair
	for id, c := range g.Store.S.Clients {
		if c.FlightctlDevice != "" {
			ps = append(ps, pair{id, c.FlightctlDevice, copyLabels(c.Labels)})
		}
	}
	g.Store.RUnlock()
	for _, p := range ps {
		dev, err := g.Fctl.GetDevice(p.dev)
		if err != nil {
			continue
		}
		g.syncDeviceLabels(p.dev, dev, p.labels)
		if ls, err := g.Fctl.LastSeen(p.dev); err == nil && ls != "" {
			if st, ok := dev["status"].(map[string]interface{}); ok {
				st["lastSeen"] = ls // the "last contact" of an adapted device
			}
		}
		g.adaptDevice(p.id, dev)
	}
}

func str(m map[string]interface{}, k string) string {
	if m == nil {
		return ""
	}
	v, _ := m[k].(string)
	return v
}

// adapterProfile builds the Margo profile of a flightctl device.
func adapterProfile(dev map[string]interface{}, labels map[string]string) ([]margo.Characteristic, map[string]interface{}, time.Time) {
	st, _ := dev["status"].(map[string]interface{})
	si, _ := st["systemInfo"].(map[string]interface{})
	custom, _ := si["customInfo"].(map[string]interface{})
	md, _ := dev["metadata"].(map[string]interface{})
	arch := str(si, "architecture")
	switch arch {
	case "x86_64":
		arch = "amd64"
	case "aarch64":
		arch = "arm64"
	}
	cores, _ := strconv.Atoi(str(si, "cpuCores"))
	if n, _ := strconv.Atoi(str(si, "cpuProcessors")); n > cores {
		cores = n
	}
	memKb, _ := strconv.ParseFloat(str(si, "memoryTotalKb"), 64)
	memAvail := memKb / 1024 / 1024
	if v, err := strconv.ParseFloat(str(custom, "margoMemoryAvailableGiB"), 64); err == nil {
		memAvail = v
	}
	storage, _ := strconv.ParseFloat(str(custom, "margoStorageAvailableGiB"), 64)
	round := func(f float64) float64 { return float64(int(f*10)) / 10 }
	vendor := str(si, "biosVendor")
	if vendor == "" {
		vendor = "Unknown"
	}
	serial := str(si, "productSerial")
	if serial == "" {
		serial = str(si, "productUuid")
	}
	if serial == "" {
		serial = str(md, "name")
	}
	otel := false
	if apps, ok := st["applications"].([]interface{}); ok {
		for _, a := range apps {
			am, _ := a.(map[string]interface{})
			if str(am, "name") == "margo-otel-collector" && str(am, "status") == "Running" {
				otel = true
			}
		}
	}
	ifs := []interface{}{}
	if str(si, "netInterfaceDefault") != "" {
		ifs = append(ifs, map[string]interface{}{"type": "ethernet"})
	}
	chars := []margo.Characteristic{
		{Key: margo.CharNameplate, Properties: map[string]interface{}{"vendor": vendor, "modelNumber": str(si, "productName"), "serialNumber": serial}},
		{Key: "margo.org/resource/cpu", Properties: map[string]interface{}{"cpus": []interface{}{map[string]interface{}{"cores": cores, "architecture": arch}}}},
		{Key: "margo.org/resource/memory", Properties: map[string]interface{}{"available": round(memAvail)}},
		{Key: "margo.org/resource/storage", Properties: map[string]interface{}{"available": round(storage)}},
		// flightctl reports no peripherals: the required characteristic is reported empty
		{Key: "margo.org/peripherals", Properties: map[string]interface{}{"peripherals": []interface{}{}}},
		{Key: "margo.org/interfaces", Properties: map[string]interface{}{"interfaces": ifs}},
		{Key: margo.CharServices, Properties: map[string]interface{}{"otelCollector": otel}},
		// the flightctl agent installs Compose applications with podman
		{Key: margo.DeploymentKeyCompose, Properties: map[string]interface{}{}},
	}
	if labels["margo.org/k8s"] == "true" {
		// ... and Helm applications on devices with Kubernetes (MicroShift)
		chars = append(chars, margo.Characteristic{Key: margo.DeploymentKeyHelm, Properties: map[string]interface{}{}})
	}
	host := map[string]interface{}{"agent": AdapterAgent, "mode": "flightctl", "architecture": arch,
		"hostname": str(si, "hostname"), "kernel": str(si, "kernel"), "distroName": str(si, "distroName"),
		"distroVersion": str(si, "distroVersion"), "operatingSystem": strings.TrimSpace(str(si, "distroName") + " " + str(si, "distroVersion")),
		"cpus": cores, "address": str(si, "netIpDefault"), "agentVersion": str(si, "agentVersion")}
	if i := strings.IndexByte(host["address"].(string), '/'); i > 0 {
		host["address"] = host["address"].(string)[:i]
	}
	var lastSeen time.Time
	if ls := str(st, "lastSeen"); ls != "" {
		lastSeen, _ = time.Parse(time.RFC3339, ls)
	}
	return chars, map[string]interface{}{ExtensionKey: map[string]interface{}{"host": host}}, lastSeen
}

// appState maps a flightctl application status to a Margo component state.
func appState(a map[string]interface{}) (string, *margo.StatusError) {
	switch str(a, "status") {
	case "Running", "Completed":
		return margo.StateInstalled, nil
	case "Preparing", "Starting", "Unknown", "":
		return margo.StateInstalling, nil
	case "Error":
		return margo.StateFailed, &margo.StatusError{Code: "CONTAINER_EXITED", Message: fmt.Sprintf("flightctl reports the application in Error (ready %s, restarts %v)", str(a, "ready"), a["restarts"])}
	default: // Stopped, Stopping
		return margo.StateFailed, &margo.StatusError{Code: "CONTAINER_EXITED", Message: "flightctl reports the application " + str(a, "status")}
	}
}

func (g *Gateway) adaptDevice(clientID string, dev map[string]interface{}) {
	st, _ := dev["status"].(map[string]interface{})
	apps := map[string]map[string]interface{}{}
	if as, ok := st["applications"].([]interface{}); ok {
		for _, a := range as {
			if am, ok := a.(map[string]interface{}); ok {
				apps[str(am, "name")] = am
			}
		}
	}
	upd, _ := st["updated"].(map[string]interface{})
	updStatus, updInfo := str(upd, "status"), str(upd, "info")

	g.Store.Lock()
	defer g.Store.Unlock()
	cl := g.Store.S.Clients[clientID]
	if cl == nil {
		return
	}
	changed := false

	// --- Profile ------------------------------------------------------------
	for k, t := range g.Store.S.Targets { // no child workload targets without a Margo client
		if t.ClientID == clientID && t.WorkloadTargetID != clientID {
			delete(g.Store.S.Targets, k)
			changed = true
		}
	}
	chars, ext, lastSeen := adapterProfile(dev, cl.Labels)
	if !lastSeen.IsZero() && lastSeen.After(cl.LastSeen) {
		cl.LastSeen = lastSeen
		changed = true
	}
	if si, _ := st["systemInfo"].(map[string]interface{}); si != nil && str(si, "architecture") != "" {
		k := TargetKey(clientID, clientID)
		t := g.Store.S.Targets[k]
		now := time.Now()
		nj, _ := json.Marshal(struct {
			C []margo.Characteristic
			E map[string]interface{}
		}{chars, ext})
		var oj []byte
		if t != nil {
			oj, _ = json.Marshal(struct {
				C []margo.Characteristic
				E map[string]interface{}
			}{t.Profile.Characteristics, t.Extensions})
		}
		if t == nil || string(oj) != string(nj) {
			if t == nil {
				t = &TargetRecord{ClientID: clientID, WorkloadTargetID: clientID, CreatedAt: now}
				g.Store.S.Targets[k] = t
			}
			t.Profile = margo.Profile{Characteristics: chars}
			t.Extensions = ext
			t.UpdatedAt = now
			t.Revision++
			changed = true
			g.Events.Add(Event{Channel: "flightctl", Client: clientID, Method: "ADAPT", Path: "profile/" + clientID,
				Summary: fmt.Sprintf("profile derived from flightctl device %s status (revision %d)", cl.FlightctlDevice, t.Revision)})
		}
	}

	// --- Deployment Status ----------------------------------------------------
	for _, d := range g.Store.S.Deployments {
		if d.ClientID != clientID || d.Phase == "deleted" || d.Doc == nil {
			continue
		}
		s := margo.DeploymentStatusManifest{DeploymentID: d.ID, WorkloadTargetID: d.WorkloadTargetID, AdoptedManifestVersion: d.Southbound.ManifestVersion}
		if d.Phase == "deleting" {
			// removal is signalled by absence from the current manifest
			s.AdoptedManifestVersion = cl.ManifestVersion
		}
		var states []string
		var firstErr *margo.StatusError
		for _, c := range d.Doc.Spec.DeploymentProfile.Components {
			cs := margo.ComponentStatus{Name: c.Name}
			a, present := apps[AppName(d.ID, c.Name)]
			switch {
			case d.Phase == "deleting":
				cs.State = margo.StateRemoved
				if present || updStatus == "Updating" {
					cs.State = margo.StateRemoving
				}
			case d.Southbound.Error != "":
				cs.State = margo.StateFailed
				code := "FLEET_MANAGER_REJECTED"
				if strings.Contains(d.Southbound.Error, "placement") {
					code = PlacementErrorCode
				}
				cs.Error = &margo.StatusError{Code: code, Source: c.Name, Message: d.Southbound.Error}
			case !d.Southbound.Synced:
				cs.State = margo.StatePending
			case present:
				cs.State, cs.Error = appState(a)
				if cs.Error != nil {
					cs.Error.Source = c.Name
				}
			case updStatus == "OutOfDate" && updInfo != "" && strings.Contains(strings.ToLower(updInfo), "fail"):
				cs.State = margo.StateFailed
				cs.Error = &margo.StatusError{Code: "INSTALL_FAILED", Source: c.Name, Message: "flightctl: " + updInfo}
			default:
				cs.State = margo.StateInstalling // handed to flightctl, not yet reported by the agent
			}
			if cs.Error != nil && firstErr == nil {
				firstErr = cs.Error
			}
			states = append(states, cs.State)
			s.Components = append(s.Components, cs)
		}
		s.Status = margo.OverallStatus{State: margo.AggregateState(states)}
		if s.Status.State == margo.StateFailed {
			s.Status.Error = firstErr
		}
		if d.Status != nil && sameStatus(d.Status, &s) {
			continue
		}
		g.applyStatusLocked(d, &s)
		changed = true
		g.Events.Add(Event{Channel: "flightctl", Client: clientID, Method: "ADAPT", Path: "deployments/" + d.ID + "/status",
			Status: 0, Summary: fmt.Sprintf("deployment %s: %s (derived from flightctl application status)", d.ID[:8], s.Status.State)})
	}
	if changed {
		_ = g.Store.SaveLocked()
	}
}

// PlacementErrorCode is reported when a deployment's placement constraints are
// not satisfied by the target (same code the WFM client uses).
const PlacementErrorCode = "PLACEMENT_CONSTRAINTS_NOT_SATISFIED"

func sameStatus(a, b *margo.DeploymentStatusManifest) bool {
	aj, _ := json.Marshal(a)
	bj, _ := json.Marshal(b)
	return string(aj) == string(bj)
}

// syncDeviceLabels keeps the labels of a flightctl device equal to the labels
// the gateway records for the device. flightctl gives an approved device the
// labels of its enrollment request merged with those of the approval, and
// labels edited in the gateway later are not flightctl's: without this, a label
// the operator removed stays on the flightctl device.
func (g *Gateway) syncDeviceLabels(name string, dev map[string]interface{}, want map[string]string) {
	md, _ := dev["metadata"].(map[string]interface{})
	have, _ := md["labels"].(map[string]interface{})
	if sameLabels(have, want) {
		return
	}
	if want == nil {
		want = map[string]string{}
	}
	if err := g.Fctl.SetDeviceLabels(name, want); err == nil {
		md["labels"] = toAnyMap(want)
	}
}

func sameLabels(have map[string]interface{}, want map[string]string) bool {
	if len(have) != len(want) {
		return false
	}
	for k, v := range want {
		if s, ok := have[k].(string); !ok || s != v {
			return false
		}
	}
	return true
}

func toAnyMap(m map[string]string) map[string]interface{} {
	out := make(map[string]interface{}, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
