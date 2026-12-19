package gateway

// Fleet management on top of the Margo model (WFM features, not Margo
// interfaces): the plant operator's user story — prove two apps on a test
// line, roll them out to hundreds of devices across plants, control when
// sites update, watch fleet health in one place and automate the routine.
//
//   - FleetPolicy: "run application A (version, parameters) on every device
//     whose labels match the selector". The reconciler creates, updates and
//     removes ordinary ApplicationDeployments (one per device) — devices still
//     see nothing but their Margo State Manifest. Newly onboarded devices
//     (e.g. zero-touch) that match get the application automatically.
//   - Staged rollout: a new version/parameter set is rolled out in waves of
//     batchSize devices; the next wave starts when the previous one is
//     installed. A failure pauses the rollout automatically.
//   - Fleet settings: polling windows / downtime (Extended device downtime)
//     applied to all devices of a site/line at once — "control when devices
//     receive updates".
//   - Deployment pattern: a policy exported as a document and imported
//     elsewhere (a system integrator's reusable pattern).

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/margo-demo/margo/pkg/margo"
)

type FleetPolicy struct {
	ID          string                 `json:"id"`
	Name        string                 `json:"name"`
	Description string                 `json:"description,omitempty"`
	Selector    map[string]string      `json:"selector"` // label = value, all must match (empty: every device)
	Repository  string                 `json:"repository"`
	Version     string                 `json:"version"`
	ProfileID   string                 `json:"profileId"`
	Values      map[string]interface{} `json:"values,omitempty"`
	BatchSize   int                    `json:"batchSize"` // devices updated per wave (0: all at once)
	Paused      bool                   `json:"paused"`
	CreatedAt   time.Time              `json:"createdAt"`
	UpdatedAt   time.Time              `json:"updatedAt"`
	Status      PolicyStatus           `json:"status"`
}

type PolicyStatus struct {
	Matched    int                `json:"matched"`
	Deployed   int                `json:"deployed"`  // deployments owned by the policy
	UpToDate   int                `json:"upToDate"`  // at the policy's version/parameters
	Installed  int                `json:"installed"` // up to date and reported installed
	Failed     int                `json:"failed"`
	InProgress int                `json:"inProgress"`
	Ineligible []PolicyTargetNote `json:"ineligible,omitempty"`
	Message    string             `json:"message,omitempty"`
	Devices    []PolicyDevice     `json:"devices,omitempty"`
	At         time.Time          `json:"at"`
}

type PolicyTargetNote struct {
	ClientID string `json:"clientId"`
	Reason   string `json:"reason"`
}

type PolicyDevice struct {
	ClientID     string `json:"clientId"`
	DeploymentID string `json:"deploymentId,omitempty"`
	Version      string `json:"version,omitempty"`
	State        string `json:"state,omitempty"`
	UpToDate     bool   `json:"upToDate"`
}

func labelsMatch(sel, labels map[string]string) bool {
	for k, v := range sel {
		if labels[k] != v {
			return false
		}
	}
	return true
}

func (g *Gateway) fleetLoop() {
	t := time.NewTicker(8 * time.Second)
	defer t.Stop()
	for range t.C {
		g.reconcilePolicies()
	}
}

// realDevice: a device of the plant, not a virtual (playground) or conformance client.
func realDevice(c *ClientRecord) bool {
	return c.Role != "virtual" && c.Role != "probe" && !isConformanceClient(c.ClientID) && !strings.HasPrefix(c.ClientID, "ui-")
}

// registeredInOtherMode names the deployment mode a real device was registered in
// when the running mode does not manage it: in flightctl mode a device known only
// from standalone mode (no flightctl device, e.g. a zero-touch VM stopped by the
// mode switch), in standalone mode one known only from flightctl mode. Such a
// device keeps its record and labels, so it is usable again in its own mode, but
// it is neither a fleet member nor a deployment target here. "" = usable.
func (g *Gateway) registeredInOtherMode(c *ClientRecord) string {
	if c == nil || !realDevice(c) {
		return ""
	}
	switch {
	case !g.Standalone() && !c.Adapted():
		return "standalone"
	case g.Standalone() && c.Adapted():
		return "flightctl"
	}
	return ""
}

// fleetDevices are the real, active devices (not virtual/conformance clients)
// that the running mode manages.
func (g *Gateway) fleetDevicesLocked() []*ClientRecord {
	var out []*ClientRecord
	for _, c := range g.Store.S.Clients {
		if c.Status != "active" || !realDevice(c) || g.registeredInOtherMode(c) != "" {
			continue
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ClientID < out[j].ClientID })
	return out
}

func (g *Gateway) reconcilePolicies() {
	g.Store.RLock()
	ids := make([]string, 0, len(g.Store.S.Policies))
	for id := range g.Store.S.Policies {
		ids = append(ids, id)
	}
	g.Store.RUnlock()
	sort.Strings(ids)
	for _, id := range ids {
		g.reconcilePolicy(id)
	}
	g.removeOrphans()
}

type policyAction struct {
	kind     string // create | update | delete
	clientID string
	depID    string
}

func (g *Gateway) reconcilePolicy(id string) {
	g.Store.RLock()
	p := g.Store.S.Policies[id]
	if p == nil {
		g.Store.RUnlock()
		return
	}
	pol := *p
	st := PolicyStatus{At: time.Now()}
	owned := map[string]*DeploymentRecord{} // clientID -> deployment
	for _, d := range g.Store.S.Deployments {
		if d.PolicyID == id && d.Phase == "active" {
			owned[d.ClientID] = d
		}
	}
	var actions []policyAction
	matched := map[string]bool{}
	for _, c := range g.fleetDevicesLocked() {
		if !labelsMatch(pol.Selector, c.Labels) {
			continue
		}
		matched[c.ClientID] = true
		st.Matched++
		d := owned[c.ClientID]
		pd := PolicyDevice{ClientID: c.ClientID}
		if d == nil {
			actions = append(actions, policyAction{kind: "create", clientID: c.ClientID})
			st.Devices = append(st.Devices, pd)
			continue
		}
		st.Deployed++
		pd.DeploymentID, pd.Version = d.ID, d.Version
		state := ""
		if d.Status != nil {
			state = d.Status.Status.State
		}
		pd.State = state
		upToDate := d.Version == pol.Version && valuesSubset(pol.Values, d.UserValues)
		pd.UpToDate = upToDate
		reported := d.Status != nil && d.Status.AdoptedManifestVersion > 0 && d.Status.DeploymentID == d.ID
		switch {
		case upToDate && state == margo.StateInstalled && reported && statusIsCurrent(d):
			st.UpToDate++
			st.Installed++
		case state == margo.StateFailed && statusIsCurrent(d):
			st.Failed++
			if upToDate {
				st.UpToDate++
			}
		case upToDate:
			st.UpToDate++
			st.InProgress++
		default:
			actions = append(actions, policyAction{kind: "update", clientID: c.ClientID, depID: d.ID})
		}
		st.Devices = append(st.Devices, pd)
	}
	for cid, d := range owned {
		if !matched[cid] {
			actions = append(actions, policyAction{kind: "delete", clientID: cid, depID: d.ID})
		}
	}
	g.Store.RUnlock()

	// staged rollout: at most batchSize devices in flight (created/updated and
	// not yet installed); a failure pauses the rollout
	if st.Failed > 0 && !pol.Paused && pol.BatchSize > 0 && hasKind(actions, "update", "create") {
		pol.Paused = true
		st.Message = fmt.Sprintf("rollout paused automatically: %d device(s) failed", st.Failed)
		g.Events.Add(Event{Channel: "gateway", Summary: fmt.Sprintf("fleet policy %s: %s", pol.Name, st.Message)})
	}
	budget := 1 << 30
	if pol.BatchSize > 0 {
		budget = pol.BatchSize - st.InProgress
	}
	for _, a := range actions {
		switch a.kind {
		case "delete":
			_ = g.DeleteDeployment(a.depID)
			continue
		}
		if pol.Paused {
			continue
		}
		if budget <= 0 {
			if st.Message == "" {
				st.Message = fmt.Sprintf("staged rollout: waiting for the current wave (%d device(s)) to be installed", st.InProgress)
			}
			continue
		}
		var err error
		switch a.kind {
		case "create":
			var rec *DeploymentRecord
			rec, err = g.CreateDeployment(DeploymentRequest{Repository: pol.Repository, Version: pol.Version, ProfileID: pol.ProfileID,
				WorkloadTargetID: a.clientID, ClientID: a.clientID, Values: pol.Values, Name: policyDeploymentName(&pol, a.clientID)})
			if err == nil {
				g.Store.Lock()
				rec.PolicyID = pol.ID
				_ = g.Store.SaveLocked()
				g.Store.Unlock()
			}
		case "update":
			_, err = g.UpdateDeployment(a.depID, pol.Version, pol.Values)
		}
		if err != nil {
			st.Ineligible = append(st.Ineligible, PolicyTargetNote{ClientID: a.clientID, Reason: err.Error()})
			continue
		}
		budget--
		st.InProgress++
	}
	g.Store.Lock()
	if cur := g.Store.S.Policies[id]; cur != nil {
		if pol.Paused && !cur.Paused {
			cur.Paused = true
		}
		if st.Message == "" && cur.Paused {
			st.Message = "paused"
		}
		if st.Message == "" && st.Matched > 0 && st.Installed == st.Matched {
			st.Message = "all matching devices run the policy's version"
		}
		sort.Slice(st.Devices, func(i, j int) bool { return st.Devices[i].ClientID < st.Devices[j].ClientID })
		cur.Status = st
	}
	g.Store.Unlock()
}

func hasKind(as []policyAction, kinds ...string) bool {
	for _, a := range as {
		for _, k := range kinds {
			if a.kind == k {
				return true
			}
		}
	}
	return false
}

// statusIsCurrent: the reported status refers to the deployment's current revision.
func statusIsCurrent(d *DeploymentRecord) bool {
	if d.Status == nil {
		return false
	}
	return !d.StatusAt.Before(d.UpdatedAt)
}

// valuesSubset: every policy value is set on the deployment with the same value.
func valuesSubset(want, have map[string]interface{}) bool {
	for k, v := range want {
		hv, ok := have[k]
		if !ok {
			continue // not used by this deployment profile (e.g. a Helm-only parameter)
		}
		if fmt.Sprint(hv) != fmt.Sprint(v) && !reflect.DeepEqual(hv, v) {
			return false
		}
	}
	return true
}

func policyDeploymentName(p *FleetPolicy, clientID string) string {
	n := strings.ToLower(nonName.ReplaceAllString(strings.ToLower(p.Name), "-"))
	n = strings.Trim(n, "-")
	if len(n) > 40 {
		n = n[:40]
	}
	return strings.Trim(n+"-"+clientID, "-")
}

// removeOrphans deletes deployments of policies that no longer exist.
func (g *Gateway) removeOrphans() {
	g.Store.RLock()
	var ids []string
	for id, d := range g.Store.S.Deployments {
		if d.PolicyID != "" && d.Phase == "active" && g.Store.S.Policies[d.PolicyID] == nil {
			ids = append(ids, id)
		}
	}
	g.Store.RUnlock()
	for _, id := range ids {
		_ = g.DeleteDeployment(id)
	}
}

// ---------------------------------------------------------------------------
// north-bound API
// ---------------------------------------------------------------------------

type siteHealth struct {
	Site        string         `json:"site"`
	Lines       []string       `json:"lines"`
	Devices     int            `json:"devices"`
	Online      int            `json:"online"`
	Deployments map[string]int `json:"deployments"` // state -> count
	Versions    map[string]int `json:"versions"`    // app@version -> count
	Simulated   int            `json:"simulated"`
}

func (g *Gateway) apiFleet(w http.ResponseWriter, r *http.Request) error {
	g.Store.RLock()
	defer g.Store.RUnlock()
	ps := []*FleetPolicy{}
	for _, p := range g.Store.S.Policies {
		ps = append(ps, p)
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].CreatedAt.Before(ps[j].CreatedAt) })
	sites := map[string]*siteHealth{}
	labelKeys := map[string]map[string]bool{}
	now := time.Now()
	for _, c := range g.fleetDevicesLocked() {
		site := c.Labels["site"]
		if site == "" {
			site = "(未設定)"
		}
		s := sites[site]
		if s == nil {
			s = &siteHealth{Site: site, Lines: []string{}, Deployments: map[string]int{}, Versions: map[string]int{}}
			sites[site] = s
		}
		s.Devices++
		online := false
		if c.Adapted() {
			online = now.Sub(c.LastSeen) < 3*time.Minute
		} else {
			online = !c.LastSeen.IsZero() && now.Sub(c.LastSeen) < 3*time.Minute
		}
		if online {
			s.Online++
		}
		if c.Labels["margo.org/simulated"] == "true" {
			s.Simulated++
		}
		if l := c.Labels["line"]; l != "" && !containsStr(s.Lines, l) {
			s.Lines = append(s.Lines, l)
		}
		for k, v := range c.Labels {
			if strings.HasPrefix(k, "margo.org/") {
				continue
			}
			if labelKeys[k] == nil {
				labelKeys[k] = map[string]bool{}
			}
			labelKeys[k][v] = true
		}
		for _, d := range g.Store.S.Deployments {
			if d.ClientID != c.ClientID || d.Phase != "active" {
				continue
			}
			state := "pending"
			if d.Status != nil {
				state = d.Status.Status.State
			}
			s.Deployments[state]++
			s.Versions[d.AppID+"@"+d.Version]++
		}
	}
	out := []*siteHealth{}
	for _, s := range sites {
		sort.Strings(s.Lines)
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Site < out[j].Site })
	labels := map[string][]string{}
	for k, vs := range labelKeys {
		for v := range vs {
			labels[k] = append(labels[k], v)
		}
		sort.Strings(labels[k])
	}
	writeJSON(w, 200, map[string]interface{}{"policies": ps, "sites": out, "labels": labels})
	return nil
}

func containsStr(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func (g *Gateway) validatePolicyLocked(p *FleetPolicy) error {
	if strings.TrimSpace(p.Name) == "" {
		return &APIError{Status: 422, Msg: "name is required"}
	}
	_, ver, err := g.findVersion(p.Repository, p.Version)
	if err != nil {
		return err
	}
	if _, err := findProfile(ver.Description, p.ProfileID); err != nil {
		return err
	}
	if p.BatchSize < 0 {
		return &APIError{Status: 422, Msg: "batchSize MUST be >= 0"}
	}
	return nil
}

// apiPutPolicy creates (POST) or replaces (PUT) a fleet policy. Changing the
// version or the parameters starts a (staged) rollout.
func (g *Gateway) apiPutPolicy(w http.ResponseWriter, r *http.Request) error {
	var p FleetPolicy
	if err := readJSON(r, &p); err != nil {
		return err
	}
	if p.Selector == nil {
		p.Selector = map[string]string{}
	}
	g.Store.Lock()
	if err := g.validatePolicyLocked(&p); err != nil {
		g.Store.Unlock()
		return err
	}
	now := time.Now()
	if id := r.PathValue("id"); id != "" {
		old := g.Store.S.Policies[id]
		if old == nil {
			g.Store.Unlock()
			return &APIError{Status: 404, Msg: "unknown policy"}
		}
		p.ID, p.CreatedAt, p.Status = id, old.CreatedAt, old.Status
		if old.Version != p.Version || !reflect.DeepEqual(old.Values, p.Values) {
			p.Paused = false // a new rollout starts
		}
	} else {
		p.ID, p.CreatedAt = newUUID()[:8], now
	}
	p.UpdatedAt = now
	g.Store.S.Policies[p.ID] = &p
	_ = g.Store.SaveLocked()
	g.Store.Unlock()
	g.Events.Add(Event{Channel: "gateway", Summary: fmt.Sprintf("fleet policy %s: %s %s on devices matching %v (batch %d)", p.Name, p.Repository, p.Version, p.Selector, p.BatchSize)})
	go g.reconcilePolicy(p.ID)
	writeJSON(w, 200, p)
	return nil
}

func (g *Gateway) apiDeletePolicy(w http.ResponseWriter, r *http.Request) error {
	g.Store.Lock()
	p := g.Store.S.Policies[r.PathValue("id")]
	delete(g.Store.S.Policies, r.PathValue("id"))
	_ = g.Store.SaveLocked()
	g.Store.Unlock()
	if p != nil {
		g.Events.Add(Event{Channel: "gateway", Summary: "fleet policy " + p.Name + " deleted: its deployments are removed"})
	}
	go g.removeOrphans()
	w.WriteHeader(204)
	return nil
}

func (g *Gateway) apiPolicyAction(w http.ResponseWriter, r *http.Request) error {
	g.Store.Lock()
	p := g.Store.S.Policies[r.PathValue("id")]
	if p == nil {
		g.Store.Unlock()
		return &APIError{Status: 404, Msg: "unknown policy"}
	}
	switch r.PathValue("action") {
	case "pause":
		p.Paused = true
	case "resume":
		p.Paused = false
	default:
		g.Store.Unlock()
		return &APIError{Status: 404, Msg: "unknown action"}
	}
	_ = g.Store.SaveLocked()
	cp := *p
	g.Store.Unlock()
	go g.reconcilePolicy(cp.ID)
	writeJSON(w, 200, cp)
	return nil
}

// DeploymentPattern is a policy without identity or state: a reusable
// deployment pattern a system integrator hands over to many plants.
type DeploymentPattern struct {
	Kind        string                 `json:"kind"`
	Name        string                 `json:"name"`
	Description string                 `json:"description,omitempty"`
	Selector    map[string]string      `json:"selector"`
	Repository  string                 `json:"repository"`
	Version     string                 `json:"version"`
	ProfileID   string                 `json:"profileId"`
	Values      map[string]interface{} `json:"values,omitempty"`
	BatchSize   int                    `json:"batchSize"`
}

func (g *Gateway) apiExportPolicy(w http.ResponseWriter, r *http.Request) error {
	g.Store.RLock()
	p := g.Store.S.Policies[r.PathValue("id")]
	g.Store.RUnlock()
	if p == nil {
		return &APIError{Status: 404, Msg: "unknown policy"}
	}
	pat := DeploymentPattern{Kind: "x-margo-demo-deployment-pattern", Name: p.Name, Description: p.Description, Selector: p.Selector,
		Repository: p.Repository, Version: p.Version, ProfileID: p.ProfileID, Values: p.Values, BatchSize: p.BatchSize}
	w.Header().Set("Content-Disposition", `attachment; filename="`+policyDeploymentName(p, "pattern")+`.json"`)
	writeJSON(w, 200, pat)
	return nil
}

func (g *Gateway) apiImportPolicy(w http.ResponseWriter, r *http.Request) error {
	var pat DeploymentPattern
	if err := readJSON(r, &pat); err != nil {
		return err
	}
	if pat.Kind != "x-margo-demo-deployment-pattern" {
		return &APIError{Status: 422, Msg: "kind MUST be x-margo-demo-deployment-pattern"}
	}
	p := FleetPolicy{Name: pat.Name, Description: pat.Description, Selector: pat.Selector, Repository: pat.Repository, Version: pat.Version,
		ProfileID: pat.ProfileID, Values: pat.Values, BatchSize: pat.BatchSize, Paused: true} // imported paused: review first
	if p.Selector == nil {
		p.Selector = map[string]string{}
	}
	g.Store.Lock()
	if err := g.validatePolicyLocked(&p); err != nil {
		g.Store.Unlock()
		return err
	}
	p.ID, p.CreatedAt, p.UpdatedAt = newUUID()[:8], time.Now(), time.Now()
	g.Store.S.Policies[p.ID] = &p
	_ = g.Store.SaveLocked()
	g.Store.Unlock()
	writeJSON(w, 200, p)
	return nil
}

// apiFleetSettings (PUT /wfm/v1/fleet/settings) applies polling windows and
// downtime to every device matching the selector (e.g. all devices of a site).
func (g *Gateway) apiFleetSettings(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Selector               map[string]string `json:"selector"`
		PollingIntervalSeconds *int              `json:"pollingIntervalSeconds"`
		PollingWindows         *[]TimeWindow     `json:"pollingWindows"`
		Downtime               *[]DowntimeWindow `json:"downtime"`
	}
	if err := readJSON(r, &req); err != nil {
		return err
	}
	g.Store.Lock()
	var changed, skipped []string
	for _, c := range g.fleetDevicesLocked() {
		if !labelsMatch(req.Selector, c.Labels) {
			continue
		}
		if c.Adapted() {
			skipped = append(skipped, c.ClientID)
			continue
		}
		if req.PollingIntervalSeconds != nil && *req.PollingIntervalSeconds > 0 {
			c.Settings.PollingIntervalSeconds = *req.PollingIntervalSeconds
		}
		if req.PollingWindows != nil {
			c.Settings.PollingWindows = *req.PollingWindows
		}
		if req.Downtime != nil {
			c.Settings.Downtime = *req.Downtime
		}
		changed = append(changed, c.ClientID)
	}
	_ = g.Store.SaveLocked()
	g.Store.Unlock()
	for _, id := range changed {
		g.kick(id)
	}
	sel, _ := json.Marshal(req.Selector)
	g.Events.Add(Event{Channel: "gateway", Summary: fmt.Sprintf("fleet settings for %s applied to %d device(s)", sel, len(changed))})
	writeJSON(w, 200, map[string]interface{}{"changed": changed, "skipped": skipped})
	return nil
}

// apiClientLabels (PUT /wfm/v1/clients/{id}/labels) sets the operator's labels
// of a device (site, line, ...). margo.org/* labels are managed by the WFM.
func (g *Gateway) apiClientLabels(w http.ResponseWriter, r *http.Request) error {
	var req map[string]string
	if err := readJSON(r, &req); err != nil {
		return err
	}
	g.Store.Lock()
	defer g.Store.Unlock()
	c := g.Store.S.Clients[r.PathValue("id")]
	if c == nil {
		return &APIError{Status: 404, Msg: "unknown client"}
	}
	nl := map[string]string{}
	for k, v := range c.Labels {
		if strings.HasPrefix(k, "margo.org/") {
			nl[k] = v
		}
	}
	for k, v := range req {
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if k == "" || strings.HasPrefix(k, "margo.org/") {
			continue
		}
		nl[k] = v
	}
	c.Labels = nl
	_ = g.Store.SaveLocked()
	writeJSON(w, 200, c.Labels)
	return nil
}
