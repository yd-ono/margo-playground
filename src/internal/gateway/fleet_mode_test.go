package gateway

import (
	"testing"
)

// fleetModeGateway has three real devices: edge-01 approved through flightctl,
// edge-03 registered only in standalone mode (a zero-touch VM the mode switch
// stopped), and a conformance client that is never a fleet member.
func fleetModeGateway(t *testing.T, flightctl bool) *Gateway {
	t.Helper()
	g := testGateway(t)
	if flightctl {
		g.Fctl = &Flightctl{} // flightctl mode (never called by the code under test)
	}
	e1 := addClient(g, "edge-01")
	e1.SPIFFEID, e1.FlightctlDevice = "", "fc-edge-01"
	e1.Labels = map[string]string{"site": "Tokyo"}
	e3 := addClient(g, "edge-03")
	e3.ZTP = &ZTPIdentity{Serial: "KE-0003"}
	e3.Labels = map[string]string{"site": "Tokyo", "margo.org/onboarding": "zero-touch"}
	addClient(g, "conformance-c1").Labels = map[string]string{"site": "Tokyo"}
	return g
}

func fleetIDs(g *Gateway) []string {
	var ids []string
	for _, c := range g.fleetDevicesLocked() {
		ids = append(ids, c.ClientID)
	}
	return ids
}

func TestDeviceRegisteredInOtherModeIsNotAFleetMember(t *testing.T) {
	g := fleetModeGateway(t, true)
	if m := g.registeredInOtherMode(g.Store.S.Clients["edge-03"]); m != "standalone" {
		t.Errorf("When flightctl mode runs a device known only from standalone mode should be reported as such: %q", m)
	}
	for _, id := range []string{"edge-01", "conformance-c1"} {
		if m := g.registeredInOtherMode(g.Store.S.Clients[id]); m != "" {
			t.Errorf("When flightctl mode runs %s should be usable: %q", id, m)
		}
	}
	if ids := fleetIDs(g); len(ids) != 1 || ids[0] != "edge-01" {
		t.Errorf("When flightctl mode runs only the flightctl devices should be fleet members: %v", ids)
	}

	// back in standalone mode the same record is usable again; a device known
	// only from flightctl mode is the one left out
	g.Fctl = nil
	if ids := fleetIDs(g); len(ids) != 1 || ids[0] != "edge-03" {
		t.Errorf("When standalone mode runs the standalone device should be a fleet member again: %v", ids)
	}
	if m := g.registeredInOtherMode(g.Store.S.Clients["edge-01"]); m != "flightctl" {
		t.Errorf("When standalone mode runs a device known only from flightctl mode should be reported as such: %q", m)
	}
}

func TestPolicySkipsDeviceRegisteredInOtherMode(t *testing.T) {
	g := fleetModeGateway(t, true)
	g.Store.S.Policies["p1"] = &FleetPolicy{ID: "p1", Name: "Line Monitor", Selector: map[string]string{"site": "Tokyo"},
		Repository: "margo/apps/missing", Version: "1.0.0", BatchSize: 1}
	// a deployment the policy made for edge-03 before (pending forever: nothing manages the device here)
	const stale = "33333333-3333-4333-8333-333333333333"
	d := testDeployment(stale, "edge-03", "edge-03", "web")
	d.PolicyID, d.Version = "p1", "1.0.0"
	g.Store.S.Deployments[stale] = d

	g.reconcilePolicy("p1")

	st := g.Store.S.Policies["p1"].Status
	if st.Matched != 1 || len(st.Devices) != 1 || st.Devices[0].ClientID != "edge-01" {
		t.Errorf("When flightctl mode runs the policy should count only edge-01: matched=%d devices=%+v", st.Matched, st.Devices)
	}
	if got := g.Store.S.Deployments[stale].Phase; got != "deleting" {
		t.Errorf("When the device is not managed in this mode its policy deployment should be removed: %s", got)
	}
	// the wave of one is not taken by edge-03: edge-01's creation is attempted
	// (and fails here only because the test catalog is empty)
	if len(st.Ineligible) != 1 || st.Ineligible[0].ClientID != "edge-01" {
		t.Errorf("When edge-03 is skipped the staged rollout slot should go to edge-01: %+v (inProgress=%d, %s)", st.Ineligible, st.InProgress, st.Message)
	}
	for _, x := range g.Store.S.Deployments {
		if x.ClientID == "edge-03" && x.Phase == "active" {
			t.Errorf("When flightctl mode runs no deployment should be pending on edge-03: %s", x.ID)
		}
	}
}
