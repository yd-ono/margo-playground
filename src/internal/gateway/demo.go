package gateway

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Demo reset: brings the WFM back to the starting point of the demo so the
// whole Margo flow can be shown again from scratch.
//   - devices onboarded by zero-touch provisioning are removed: simulated ones at
//     once, real ones (e.g. edge-03) after their applications are gone; a real
//     device then knocks again with its IDevID and waits as an unclaimed device
//   - every other device keeps its enrollment; only its applications are removed
//     and its settings restored. The trust domain PKI is kept.

type DemoResetRequest struct {
	Catalog bool `json:"catalog"` // also unregister every application package from the catalog
	// keep the zero-touch devices and their claims (deploy/uninstall.sh: after a mode
	// switch the devices onboard again with the same name)
	KeepDevices bool `json:"keepDevices"`
}

type DemoResetResult struct {
	DeploymentsRemoved int      `json:"deploymentsRemoved"`
	PackagesRemoved    int      `json:"packagesRemoved"`
	ClientsReset       []string `json:"clientsReset"`
	SimulatedRemoved   int      `json:"simulatedRemoved"`
	ZeroTouchRemoved   []string `json:"zeroTouchRemoved"` // removed once their applications are gone
	Steps              []string `json:"steps"`
}

func (g *Gateway) ResetDemo(req DemoResetRequest) DemoResetResult {
	var res DemoResetResult
	if g.RotationState().Phase != "idle" {
		if err := g.RotationStep("abort", true); err == nil {
			res.Steps = append(res.Steps, "rotation aborted")
		}
	}
	// zero-touch devices: the simulated ones go at once
	if n := g.resetSimulator(); n > 0 {
		res.SimulatedRemoved = n
		res.Steps = append(res.Steps, fmt.Sprintf("%d simulated devices removed", n))
	}
	g.Store.Lock()
	// 0. fleet policies would re-create their deployments: remove them first
	if n := len(g.Store.S.Policies); n > 0 {
		g.Store.S.Policies = map[string]*FleetPolicy{}
		res.Steps = append(res.Steps, fmt.Sprintf("%d fleet policies removed", n))
	}
	// 1. every ApplicationDeployment leaves the desired state at once: the next
	//    State Manifest no longer lists them and flightctl drops the apps.
	now := time.Now()
	for id, d := range g.Store.S.Deployments {
		switch {
		case d.Phase == "active" || d.Phase == "deleting":
			// removal is signalled by absence from the manifest; the record is
			// purged automatically when the client reports "removed"
			if d.Phase == "active" {
				d.DeletedAt, d.RemovalSeenAt = now, time.Time{}
			}
			d.Phase, d.AutoPurge, d.UpdatedAt = "deleting", true, now
			res.DeploymentsRemoved++
		default:
			delete(g.Store.S.Deployments, id)
		}
	}
	// 2. virtual (playground) clients and their targets
	for id, cl := range g.Store.S.Clients {
		if cl.Role != "virtual" {
			continue
		}
		delete(g.Store.S.Clients, id)
		for k, t := range g.Store.S.Targets {
			if t.ClientID == id {
				delete(g.Store.S.Targets, k)
			}
		}
	}
	// 3. per-client settings back to their defaults; real zero-touch devices are
	//    removed (with their claims) once their applications are gone
	ztp := []string{}
	for _, id := range sortedClientIDs(g.Store.S.Clients) {
		cl := g.Store.S.Clients[id]
		if cl.Role == "probe" || strings.HasPrefix(id, "conformance-") {
			continue
		}
		if cl.ZTP != nil && !req.KeepDevices {
			ztp = append(ztp, id)
			res.ZeroTouchRemoved = append(res.ZeroTouchRemoved, id)
			continue
		}
		cl.Status = "active"
		cl.Settings = defaultSettings(cl.Role)
		cl.ObservabilityExport = false
		g.recomputeManifestLocked(id)
		res.ClientsReset = append(res.ClientsReset, id)
	}
	// 4. WFM switches
	s := &g.Store.S.Settings
	s.MaintenanceMode = false
	s.RateLimitPerMinute = 0
	s.BundleRefreshHint = 300
	if req.Catalog {
		res.PackagesRemoved = len(g.Store.S.Packages)
		for k := range g.Store.S.Packages {
			delete(g.Store.S.Packages, k)
		}
	}
	_ = g.Store.SaveLocked()
	g.Store.Unlock()
	g.kickAll()
	if len(ztp) > 0 {
		go g.removeZeroTouchDevices(ztp)
		res.Steps = append(res.Steps, fmt.Sprintf("zero-touch devices %v are removed once their applications are gone", ztp))
	}
	// a client that never adopted a deployment will not report its removal:
	// forget whatever is still pending after a grace period
	go func() {
		time.Sleep(3 * time.Minute)
		g.Store.Lock()
		for id, d := range g.Store.S.Deployments {
			if d.AutoPurge && d.Phase != "active" {
				delete(g.Store.S.Deployments, id)
			}
		}
		_ = g.Store.SaveLocked()
		g.Store.Unlock()
	}()
	res.Steps = append(res.Steps,
		fmt.Sprintf("%d deployments removed from the desired state", res.DeploymentsRemoved),
		"client settings, observability export and gateway children restored to defaults",
		"maintenance mode off, rate limit off, bundle refresh hint 300s")
	if req.Catalog {
		res.Steps = append(res.Steps, fmt.Sprintf("%d application packages unregistered", res.PackagesRemoved))
	}
	g.Events.Clear()
	g.Events.Add(Event{Channel: "gateway", Time: time.Now(), Summary: "demo reset: " + fmt.Sprint(res.Steps)})
	return res
}

func (g *Gateway) apiDemoReset(w http.ResponseWriter, r *http.Request) error {
	var req DemoResetRequest
	if r.ContentLength > 0 {
		if err := readJSON(r, &req); err != nil {
			return err
		}
	}
	writeJSON(w, 200, g.ResetDemo(req))
	return nil
}

// removeZeroTouchDevices waits (up to 3 minutes) until the devices reported their
// applications removed, then forgets them and their claims. Each device then
// returns to zero-touch onboarding by itself (the WFM client discards its SVID
// when it is no longer accepted) and shows up as an unclaimed device.
func (g *Gateway) removeZeroTouchDevices(ids []string) {
	deadline := time.Now().Add(3 * time.Minute)
	for {
		g.Store.Lock()
		pending := 0
		for _, d := range g.Store.S.Deployments {
			for _, id := range ids {
				if d.ClientID == id {
					pending++
				}
			}
		}
		if pending == 0 || time.Now().After(deadline) {
			for _, id := range ids {
				cl := g.Store.S.Clients[id]
				if cl == nil || cl.ZTP == nil {
					continue
				}
				k := claimKey(cl.ZTP.Manufacturer, cl.ZTP.Serial)
				delete(g.Store.S.Claims, k)
				delete(g.Store.S.Attempts, k)
				g.forgetClientLocked(id)
			}
			_ = g.Store.SaveLocked()
			g.Store.Unlock()
			g.Events.Add(Event{Channel: "gateway", Time: time.Now(), Summary: fmt.Sprintf("demo reset: zero-touch devices %v removed; they return to onboarding", ids)})
			return
		}
		g.Store.Unlock()
		time.Sleep(2 * time.Second)
	}
}
