package gateway

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/margo-demo/margo/pkg/margo"
	"github.com/margo-demo/margo/pkg/oci"
	"github.com/margo-demo/margo/pkg/spiffe"
)

// The north-bound interface consumed by the application catalog UI. All
// resource payloads are Margo documents (Application Description,
// ApplicationDeployment, Profile, State Manifest, Deployment Status); the
// envelope endpoints are this WFM's own management surface.

func (g *Gateway) northHandler() http.Handler {
	mux := http.NewServeMux()
	h := func(pattern string, fn func(w http.ResponseWriter, r *http.Request) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := fn(w, r); err != nil {
				var ae *APIError
				var fe *FctlError
				switch {
				case errors.As(err, &ae):
					writeJSON(w, ae.Status, map[string]interface{}{"error": ae.Msg, "errors": ae.Fields})
				case errors.As(err, &fe):
					writeJSON(w, 502, map[string]interface{}{"error": "flightctl: " + fe.Error()})
				default:
					writeJSON(w, 500, map[string]interface{}{"error": err.Error()})
				}
			}
		})
	}
	h("GET /wfm/v1/info", g.apiInfo)
	h("GET /wfm/v1/overview", g.apiOverview)
	h("GET /wfm/v1/settings", func(w http.ResponseWriter, r *http.Request) error {
		g.Store.RLock()
		defer g.Store.RUnlock()
		writeJSON(w, 200, g.Store.S.Settings)
		return nil
	})
	h("PUT /wfm/v1/settings", g.apiPutSettings)
	// Application Registry / catalog
	h("GET /wfm/v1/registry/repositories", g.apiRegistryRepos)
	h("POST /wfm/v1/registry/publish", g.apiPublish)
	h("GET /wfm/v1/catalog", g.apiCatalog)
	h("POST /wfm/v1/catalog", g.apiRegister)
	h("GET /wfm/v1/catalog/{repo...}", g.apiCatalogItem)
	h("DELETE /wfm/v1/catalog/{repo...}", g.apiUnregister)
	h("GET /wfm/v1/resources/{digest}", g.apiResource)
	h("POST /wfm/v1/evaluate", g.apiEvaluate)
	// devices / clients
	h("GET /wfm/v1/devices", g.apiDevices)
	h("GET /wfm/v1/enrollments", g.apiEnrollments)
	h("POST /wfm/v1/enrollments/{name}/approve", g.apiApprove)
	h("POST /wfm/v1/enrollments/{name}/reject", g.apiReject)
	h("GET /wfm/v1/clients/{id}", g.apiClient)
	h("POST /wfm/v1/clients", g.apiRegisterClient)
	h("GET /wfm/v1/clients/{id}/bootstrap", g.apiBootstrap)
	h("PUT /wfm/v1/clients/{id}/settings", g.apiClientSettings)
	h("POST /wfm/v1/clients/{id}/{action}", g.apiClientAction)
	h("DELETE /wfm/v1/clients/{id}", g.apiDecommission)
	// deployments
	h("GET /wfm/v1/deployments", g.apiDeployments)
	h("POST /wfm/v1/deployments", g.apiCreateDeployment)
	h("POST /wfm/v1/deployments/yaml", g.apiDeploymentYAML)
	h("POST /wfm/v1/playground", g.apiPlayground)
	h("GET /wfm/v1/deployments/{id}", g.apiDeployment)
	h("PUT /wfm/v1/deployments/{id}", g.apiUpdateDeployment)
	h("DELETE /wfm/v1/deployments/{id}", g.apiDeleteDeployment)
	// identity / observability / monitoring
	h("GET /wfm/v1/identity", g.apiIdentity)
	h("GET /wfm/v1/identity/rotation", func(w http.ResponseWriter, r *http.Request) error {
		writeJSON(w, 200, g.RotationState())
		return nil
	})
	h("POST /wfm/v1/identity/rotation/{step}", func(w http.ResponseWriter, r *http.Request) error {
		force := r.URL.Query().Get("force") == "true"
		if err := g.RotationStep(r.PathValue("step"), force); err != nil {
			return &APIError{Status: 409, Msg: err.Error()}
		}
		writeJSON(w, 200, g.RotationState())
		return nil
	})
	h("PUT /wfm/v1/identity/settings", g.apiIdentitySettings)
	h("GET /wfm/v1/events", g.apiEvents)
	h("GET /wfm/v1/metrics", g.apiMetrics)
	h("GET /wfm/v1/provisioning/agent-config", g.apiAgentConfig)
	h("POST /wfm/v1/conformance/run", g.apiConformance)
	h("POST /wfm/v1/demo/reset", g.apiDemoReset)
	h("GET /wfm/v1/clients/{id}/console", g.apiConsole)
	h("PUT /wfm/v1/clients/{id}/labels", g.apiClientLabels)

	// zero-touch onboarding (vendor extension, ztp.go)
	h("GET /wfm/v1/ztp", g.apiZTP)
	h("GET /wfm/v1/ztp/image", g.apiZTPImage)
	h("POST /wfm/v1/ztp/manufacturers", g.apiAddManufacturer)
	h("PUT /wfm/v1/ztp/manufacturers/{id}", g.apiUpdateManufacturer)
	h("DELETE /wfm/v1/ztp/manufacturers/{id}", g.apiDeleteManufacturer)
	h("POST /wfm/v1/ztp/claims", g.apiClaim)
	h("DELETE /wfm/v1/ztp/claims/{key}", g.apiDeleteClaim)

	// fleet: policies, staged rollout, site settings, health (fleet.go)
	h("GET /wfm/v1/fleet", g.apiFleet)
	h("POST /wfm/v1/fleet/policies", g.apiPutPolicy)
	h("PUT /wfm/v1/fleet/policies/{id}", g.apiPutPolicy)
	h("DELETE /wfm/v1/fleet/policies/{id}", g.apiDeletePolicy)
	h("POST /wfm/v1/fleet/policies/{id}/{action}", g.apiPolicyAction)
	h("GET /wfm/v1/fleet/policies/{id}/export", g.apiExportPolicy)
	h("POST /wfm/v1/fleet/import", g.apiImportPolicy)
	h("PUT /wfm/v1/fleet/settings", g.apiFleetSettings)
	h("GET /wfm/v1/simulator", g.apiSimulator)
	h("POST /wfm/v1/simulator/devices", g.apiSimulatorAdd)
	h("DELETE /wfm/v1/simulator/devices", g.apiSimulatorReset)
	h("GET /wfm/v1/container-devices", g.apiContainerDevices)
	h("POST /wfm/v1/container-devices", g.apiContainerDevicesAdd)
	h("DELETE /wfm/v1/container-devices/{name}", g.apiContainerDeviceRemove)
	h("GET /wfm/v1/mode-switch", g.apiModeSwitch)
	h("POST /wfm/v1/mode-switch", g.apiModeSwitchStart)
	return mux
}

func readJSON(r *http.Request, v interface{}) error {
	b, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		return err
	}
	if len(b) == 0 {
		return nil
	}
	if err := json.Unmarshal(b, v); err != nil {
		return &APIError{Status: 400, Msg: "malformed JSON: " + err.Error()}
	}
	return nil
}

func (g *Gateway) apiInfo(w http.ResponseWriter, r *http.Request) error {
	writeJSON(w, 200, map[string]interface{}{
		"specification":  "Margo pre-draft (Preview Release 4: Workload Management API 1.0.0-rc.4, Trust Bundle API 1.0.0-rc.4)",
		"trustDomain":    g.Cfg.TrustDomain,
		"wfmId":          g.Cfg.WFMID,
		"wfmSpiffeId":    spiffe.WFMID(g.Cfg.TrustDomain, g.Cfg.WFMID),
		"wfmEndpoint":    fmt.Sprintf("https://%s:%d", g.Cfg.WFMHost, g.Cfg.WFMPort),
		"discoveryUrl":   fmt.Sprintf("https://%s:%d/.well-known/margo", g.Cfg.ExternalHost, g.Cfg.MISPort),
		"registry":       g.Cfg.RegistryHost,
		"mode":           map[bool]string{true: "standalone", false: "flightctl"}[g.Standalone()],
		"southbound":     map[bool]string{true: "", false: g.Cfg.FlightctlAPI}[g.Standalone()],
		"flightctlAgent": g.Cfg.FlightctlAgent,
		"centralOtlp":    g.Cfg.CentralOTLP,
	})
	return nil
}

func (g *Gateway) apiOverview(w http.ResponseWriter, r *http.Request) error {
	g.Store.RLock()
	defer g.Store.RUnlock()
	states := map[string]int{}
	active := 0
	for _, d := range g.Store.S.Deployments {
		if d.Phase == "deleted" {
			continue
		}
		active++
		s := "pending-report"
		if d.Status != nil {
			s = d.Status.Status.State
		}
		states[s]++
	}
	clients := 0
	for _, c := range g.Store.S.Clients {
		if c.Status == "active" {
			clients++
		}
	}
	writeJSON(w, 200, map[string]interface{}{"applications": len(g.Store.S.Packages), "clients": clients,
		"targets": len(g.Store.S.Targets), "deployments": active, "deploymentStates": states, "settings": g.Store.S.Settings})
	return nil
}

func (g *Gateway) apiPutSettings(w http.ResponseWriter, r *http.Request) error {
	var s GlobalSettings
	g.Store.Lock()
	defer g.Store.Unlock()
	s = g.Store.S.Settings
	if err := readJSON(r, &s); err != nil {
		return err
	}
	g.Store.S.Settings = s
	_ = g.Store.SaveLocked()
	writeJSON(w, 200, s)
	return nil
}

// ---------------------------------------------------------------------------
// Registry & catalog
// ---------------------------------------------------------------------------

type repoInfo struct {
	Repository   string   `json:"repository"`
	Kind         string   `json:"kind"` // application | compose-component | helm-chart | container-image | unknown
	ArtifactType string   `json:"artifactType"`
	Tags         []string `json:"tags"`
	Registered   bool     `json:"registered"`
	Reference    string   `json:"reference"`
}

func (g *Gateway) apiRegistryRepos(w http.ResponseWriter, r *http.Request) error {
	repos, err := g.Registry.Catalog()
	if err != nil {
		return err
	}
	out := []repoInfo{}
	g.Store.RLock()
	reg := map[string]bool{}
	for k := range g.Store.S.Packages {
		reg[k] = true
	}
	g.Store.RUnlock()
	for _, repo := range repos {
		ri := repoInfo{Repository: repo, Kind: "unknown", Registered: reg[repo], Reference: "oci://" + g.Cfg.RegistryHost + "/" + repo}
		tl, err := g.Registry.Tags(repo, 0, "")
		if err == nil {
			ri.Tags = tl.Tags
			if len(tl.Tags) > 0 {
				if m, _, _, err := g.Registry.GetManifest(repo, tl.Tags[0]); err == nil {
					ri.ArtifactType = m.ArtifactType
					switch {
					case m.ArtifactType == margo.ArtifactTypeApp:
						ri.Kind = "application"
					case m.ArtifactType == margo.ArtifactTypeCompose:
						ri.Kind = "compose-component"
					case m.Config.MediaType == "application/vnd.cncf.helm.config.v1+json":
						ri.Kind = "helm-chart"
					case strings.Contains(m.Config.MediaType, "image.config"):
						ri.Kind = "container-image"
					}
				}
			}
		}
		out = append(out, ri)
	}
	writeJSON(w, 200, out)
	return nil
}

func (g *Gateway) apiPublish(w http.ResponseWriter, r *http.Request) error {
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		return &APIError{Status: 400, Msg: "multipart form expected"}
	}
	repo := r.FormValue("repository")
	if repo == "" {
		return &APIError{Status: 400, Msg: "repository is required"}
	}
	var desc []byte
	res := map[string]PackageFile{}
	for field, fhs := range r.MultipartForm.File {
		for _, fh := range fhs {
			f, _ := fh.Open()
			b, _ := io.ReadAll(f)
			f.Close()
			if field == "description" {
				desc = b
			} else {
				res[strings.TrimPrefix(fh.Filename, "./")] = PackageFile{Data: b}
				res["resources/"+fh.Filename] = PackageFile{Data: b}
			}
		}
	}
	if desc == nil {
		return &APIError{Status: 400, Msg: "the application description (margo.yaml) is required"}
	}
	tag, digest, err := PublishPackage(g.Registry, repo, desc, res)
	if err != nil {
		return &APIError{Status: 422, Msg: err.Error()}
	}
	writeJSON(w, 201, map[string]string{"repository": repo, "tag": tag, "manifestDigest": digest})
	return nil
}

type catalogEntry struct {
	Repository string                        `json:"repository"`
	AppID      string                        `json:"appId"`
	Latest     string                        `json:"latest"`
	Versions   []string                      `json:"versions"`
	Summary    *margo.ApplicationDescription `json:"description"`
	Icon       string                        `json:"icon,omitempty"`
	Error      string                        `json:"error,omitempty"`
	Deployed   int                           `json:"deployed"`
}

func (g *Gateway) apiCatalog(w http.ResponseWriter, r *http.Request) error {
	g.Store.RLock()
	defer g.Store.RUnlock()
	out := []catalogEntry{}
	for _, p := range g.Store.S.Packages {
		e := catalogEntry{Repository: p.Repository, AppID: p.AppID, Latest: p.Latest, Error: p.Error}
		for v := range p.Versions {
			e.Versions = append(e.Versions, v)
		}
		sort.Slice(e.Versions, func(i, j int) bool { return versionLess(e.Versions[j], e.Versions[i]) })
		if lv := p.Versions[p.Latest]; lv != nil {
			e.Summary = lv.Description
			if ic, ok := lv.Resources["icon"]; ok {
				e.Icon = "/wfm/v1/resources/" + ic.Digest + "?type=" + url.QueryEscape(ic.MediaType)
			}
		}
		for _, d := range g.Store.S.Deployments {
			if d.Repository == p.Repository && d.Phase == "active" {
				e.Deployed++
			}
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].AppID < out[j].AppID })
	writeJSON(w, 200, out)
	return nil
}

func (g *Gateway) apiRegister(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Repository string `json:"repository"`
	}
	if err := readJSON(r, &req); err != nil {
		return err
	}
	pkg, err := g.RegisterPackage(req.Repository)
	if err != nil {
		return &APIError{Status: 422, Msg: err.Error()}
	}
	writeJSON(w, 201, pkg)
	return nil
}

func (g *Gateway) apiCatalogItem(w http.ResponseWriter, r *http.Request) error {
	repo := r.PathValue("repo")
	g.Store.RLock()
	defer g.Store.RUnlock()
	p, ok := g.Store.S.Packages[repo]
	if !ok {
		return &APIError{Status: 404, Msg: "unknown application package"}
	}
	writeJSON(w, 200, p)
	return nil
}

func (g *Gateway) apiUnregister(w http.ResponseWriter, r *http.Request) error {
	repo := r.PathValue("repo")
	if strings.HasSuffix(repo, ":refresh") {
		return &APIError{Status: 405, Msg: "use POST"}
	}
	g.Store.Lock()
	defer g.Store.Unlock()
	for _, d := range g.Store.S.Deployments {
		if d.Repository == repo && d.Phase == "active" {
			return &APIError{Status: 409, Msg: "the application still has active deployments"}
		}
	}
	delete(g.Store.S.Packages, repo)
	_ = g.Store.SaveLocked()
	w.WriteHeader(204)
	return nil
}

func (g *Gateway) apiResource(w http.ResponseWriter, r *http.Request) error {
	d := r.PathValue("digest")
	b, ok := g.blobs.Get(d)
	if !ok || margo.Digest(b) != d {
		return &APIError{Status: 404, Msg: "resource not found"}
	}
	mt := r.URL.Query().Get("type")
	ct := "application/octet-stream"
	switch {
	case strings.HasSuffix(mt, "+png"):
		ct = "image/png"
	case strings.HasSuffix(mt, "+jpeg"):
		ct = "image/jpeg"
	case strings.HasSuffix(mt, "+svg+xml"), strings.HasSuffix(mt, "+svg"):
		ct = "image/svg+xml"
	case strings.HasSuffix(mt, "+markdown"), strings.HasSuffix(mt, "+plain"):
		ct = "text/plain; charset=utf-8"
	case strings.HasSuffix(mt, "+pdf"):
		ct = "application/pdf"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	_, _ = w.Write(b)
	return nil
}

// apiEvaluate evaluates every deployment profile of an application version
// against every reported workload target.
func (g *Gateway) apiEvaluate(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Repository string `json:"repository"`
		Version    string `json:"version"`
	}
	if err := readJSON(r, &req); err != nil {
		return err
	}
	g.Store.RLock()
	defer g.Store.RUnlock()
	_, ver, err := g.findVersion(req.Repository, req.Version)
	if err != nil {
		return err
	}
	type tr struct {
		ClientID         string                           `json:"clientId"`
		WorkloadTargetID string                           `json:"workloadTargetId"`
		Parent           string                           `json:"parent,omitempty"`
		IsGateway        bool                             `json:"isGateway"`
		Results          map[string]margo.PlacementResult `json:"results"` // by profile id
	}
	var out []tr
	for _, t := range g.Store.S.Targets {
		cl := g.Store.S.Clients[t.ClientID]
		if cl == nil || cl.Status != "active" || g.registeredInOtherMode(cl) != "" {
			continue
		}
		e := tr{ClientID: t.ClientID, WorkloadTargetID: t.WorkloadTargetID, Parent: t.Parent, Results: map[string]margo.PlacementResult{}}
		e.IsGateway = len(g.childTargets(t.ClientID, t.WorkloadTargetID)) > 0
		for i := range ver.Description.DeploymentProfiles {
			dp := &ver.Description.DeploymentProfiles[i]
			id := dp.ID
			if id == "" {
				id = fmt.Sprintf("#%d", i)
			}
			e.Results[id] = g.EvaluateFor(t, dp)
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].WorkloadTargetID < out[j].WorkloadTargetID })
	writeJSON(w, 200, out)
	return nil
}

// ---------------------------------------------------------------------------
// Devices, enrollment, clients
// ---------------------------------------------------------------------------

type deviceView struct {
	ClientID   string                 `json:"clientId"`
	SpiffeID   string                 `json:"spiffeId"`
	Status     string                 `json:"status"`
	Role       string                 `json:"role"`
	Flightctl  string                 `json:"flightctlDevice"`
	LastSeen   time.Time              `json:"lastSeen"`
	SVIDExpiry time.Time              `json:"svidNotAfter"`
	Mode       string                 `json:"acquisitionMode"`
	SVIDAnchor string                 `json:"svidAnchor"`
	Settings   ClientSettings         `json:"settings"`
	Manifest   uint64                 `json:"manifestVersion"`
	Export     bool                   `json:"observabilityExport"`
	Labels     map[string]string      `json:"labels"`
	Targets    []*TargetRecord        `json:"targets"`
	Fctl       map[string]interface{} `json:"flightctl,omitempty"`
	Host       map[string]interface{} `json:"host,omitempty"` // reported by the client (profile extension)
	Address    string                 `json:"address,omitempty"`
	// the mode the device was registered in when the running mode does not manage it
	RegisteredIn string `json:"registeredInOtherMode,omitempty"`
}

func fctlSummary(d map[string]interface{}) map[string]interface{} {
	st, _ := d["status"].(map[string]interface{})
	out := map[string]interface{}{}
	if st == nil {
		return out
	}
	if s, ok := st["summary"].(map[string]interface{}); ok {
		out["status"] = s["status"]
		out["info"] = s["info"]
	}
	if si, ok := st["systemInfo"].(map[string]interface{}); ok {
		out["systemInfo"] = si
	}
	if a, ok := st["applicationsSummary"].(map[string]interface{}); ok {
		out["applicationsSummary"] = a
	}
	if a, ok := st["applications"]; ok {
		out["applications"] = a
	}
	if u, ok := st["updated"].(map[string]interface{}); ok {
		out["updated"] = u
	}
	if c, ok := st["config"].(map[string]interface{}); ok {
		out["renderedVersion"] = c["renderedVersion"]
	}
	if o, ok := st["os"].(map[string]interface{}); ok {
		out["os"] = o
	}
	out["lastSeen"] = st["lastSeen"]
	return out
}

func (g *Gateway) apiDevices(w http.ResponseWriter, r *http.Request) error {
	var fdevs []map[string]interface{}
	if g.Fctl != nil {
		fdevs, _ = g.Fctl.ListDevices()
	}
	byName := map[string]map[string]interface{}{}
	for _, d := range fdevs {
		md, _ := d["metadata"].(map[string]interface{})
		if n, ok := md["name"].(string); ok {
			byName[n] = d
		}
	}
	g.Store.RLock()
	defer g.Store.RUnlock()
	out := []deviceView{}
	for _, c := range g.Store.S.Clients {
		v := deviceView{ClientID: c.ClientID, SpiffeID: c.SPIFFEID, Status: c.Status, Role: c.Role, Flightctl: c.FlightctlDevice,
			LastSeen: c.LastSeen, SVIDExpiry: c.SVIDNotAfter, Settings: c.Settings, Manifest: c.ManifestVersion,
			Mode: g.acquisitionMode(c), SVIDAnchor: c.SVIDAnchor,
			Export: c.ObservabilityExport, Labels: c.Labels, Targets: []*TargetRecord{}}
		for _, t := range g.Store.S.Targets {
			if t.ClientID == c.ClientID {
				v.Targets = append(v.Targets, t)
			}
		}
		sort.Slice(v.Targets, func(i, j int) bool { return v.Targets[i].WorkloadTargetID < v.Targets[j].WorkloadTargetID })
		if d, ok := byName[c.FlightctlDevice]; ok {
			v.Fctl = fctlSummary(d)
		}
		v.Host = hostInfo(v.Targets, c.ClientID)
		v.Address = c.Address
		v.RegisteredIn = g.registeredInOtherMode(c)
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ClientID < out[j].ClientID })
	writeJSON(w, 200, out)
	return nil
}

func (g *Gateway) apiEnrollments(w http.ResponseWriter, r *http.Request) error {
	if g.Fctl == nil {
		writeJSON(w, 200, []interface{}{}) // standalone: devices are provisioned directly
		return nil
	}
	ers, err := g.Fctl.ListEnrollmentRequests()
	if err != nil {
		return err
	}
	out := []map[string]interface{}{}
	for _, er := range ers {
		md, _ := er["metadata"].(map[string]interface{})
		spec, _ := er["spec"].(map[string]interface{})
		st, _ := er["status"].(map[string]interface{})
		approved := false
		if st != nil {
			if ap, ok := st["approval"].(map[string]interface{}); ok {
				approved, _ = ap["approved"].(bool)
			}
		}
		labels, _ := spec["labels"].(map[string]interface{})
		out = append(out, map[string]interface{}{"name": md["name"], "created": md["creationTimestamp"], "labels": labels,
			"deviceStatus": spec["deviceStatus"], "approved": approved, "status": st})
	}
	writeJSON(w, 200, out)
	return nil
}

type approveReq struct {
	ClientID string            `json:"clientId"`
	Role     string            `json:"role"`
	Labels   map[string]string `json:"labels"`
	// Initial labels (site, line, ... of a zero-touch claim or of the enrollment
	// request) are used only for a device that has no labels of the operator yet
	Initial map[string]string `json:"-"`
}

func (g *Gateway) apiApprove(w http.ResponseWriter, r *http.Request) error {
	var req approveReq
	if err := readJSON(r, &req); err != nil {
		return err
	}
	// the request's own labels (margo.org/k8s, margo.org/serial; site and line as
	// initial labels) apply as in the automatic approval
	if g.Fctl != nil {
		if er, err := g.Fctl.GetEnrollmentRequest(r.PathValue("name")); err == nil {
			spec, _ := er["spec"].(map[string]interface{})
			erLabels, _ := spec["labels"].(map[string]interface{})
			fixed, initial := enrollmentRequestLabels(erLabels)
			for k, v := range req.Labels {
				fixed[k] = v
			}
			req.Labels, req.Initial = fixed, initial
		}
	}
	cl, err := g.ApproveEnrollment(r.PathValue("name"), req)
	if err != nil {
		return err
	}
	writeJSON(w, 200, cl)
	return nil
}

func (g *Gateway) apiReject(w http.ResponseWriter, r *http.Request) error {
	if g.Fctl == nil {
		return &APIError{Status: 409, Msg: "no fleet manager in standalone mode"}
	}
	if err := g.Fctl.Reject(r.PathValue("name")); err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}

func defaultSettings(role string) ClientSettings {
	s := ClientSettings{PollingIntervalSeconds: 15}
	if role == "gateway" {
		s.Children = []ChildTarget{
			{ID: "sensor-a", Vendor: "Northstar Industrial Devices", Model: "NS-IO-200", Serial: "NSA-0001", Cores: 2, MemoryGiB: 2, StorageGiB: 16, Reachable: true,
				Peripherals: []map[string]any{{"type": "camera", "manufacturer": "Basler"}}},
			{ID: "sensor-b", Vendor: "Northstar Industrial Devices", Model: "NS-IO-100", Serial: "NSB-0002", Cores: 1, MemoryGiB: 1, StorageGiB: 8, Reachable: true},
		}
	}
	return s
}

// ApproveEnrollment approves a flightctl EnrollmentRequest and establishes the
// Margo WFM Client relationship (accepted-client policy entry + SVID).
func (g *Gateway) ApproveEnrollment(er string, req approveReq) (*ClientRecord, error) {
	if req.ClientID == "" || !spiffe.ValidSegment(req.ClientID) || !margo.ValidWorkloadTargetID(req.ClientID) {
		return nil, &APIError{Status: 422, Msg: "clientId MUST be a valid wfm-client-id (letters, digits, '.', '-', '_')"}
	}
	if req.Role == "" || g.Fctl != nil {
		// flightctl mode: every device is a plain workload target managed through
		// the flightctl agent (see-thru gateways need a Margo WFM client)
		req.Role = "device"
	}
	labels := map[string]string{"margo.org/client-id": req.ClientID, "margo.org/role": req.Role}
	for k, v := range req.Labels {
		labels[k] = v
	}
	if g.Fctl == nil {
		return nil, &APIError{Status: 409, Msg: "no fleet manager in standalone mode: register the device instead"}
	}
	// a device approved again under its name (mode switch, reinstall) keeps the labels the
	// operator gave it (site, line, ...); the margo.org/ labels describe this enrollment
	g.Store.RLock()
	var prev map[string]string
	if cl := g.Store.S.Clients[req.ClientID]; cl != nil {
		prev = copyLabels(cl.Labels)
	}
	g.Store.RUnlock()
	labels = registrationLabels(prev, labels, req.Initial)
	if err := g.Fctl.Approve(er, labels); err != nil {
		var fe *FctlError
		if !(errors.As(err, &fe) && fe.Status == 409) {
			return nil, err
		}
	}
	g.Store.Lock()
	defer g.Store.Unlock()
	cl := g.Store.S.Clients[req.ClientID]
	if cl == nil {
		cl = &ClientRecord{ClientID: req.ClientID, CreatedAt: time.Now(), Settings: defaultSettings(req.Role)}
		g.Store.S.Clients[req.ClientID] = cl
	}
	// no Margo credentials: the device runs only the flightctl agent and the
	// gateway's adapter plays the WFM-client role (device identity is flightctl's)
	cl.SPIFFEID = ""
	cl.Status = "active"
	cl.Role = req.Role
	cl.EnrollToken, cl.EnrollTokenHash, cl.SVIDChainPEM = "", "", ""
	if cl.FlightctlDevice != er {
		g.Store.clearTargetsLocked(cl.ClientID) // derived again from the flightctl device
	}
	cl.FlightctlDevice = er
	cl.Labels = registrationLabels(cl.Labels, labels, req.Initial)
	g.recomputeManifestLocked(cl.ClientID)
	_ = g.Store.SaveLocked()
	g.Events.Add(Event{Channel: "gateway", Client: req.ClientID, Summary: fmt.Sprintf("enrollment %s approved; device %s is managed through flightctl (the gateway plays its WFM-client role)", er, cl.ClientID)})
	g.kick(cl.ClientID)
	return cl, nil
}

// enrollmentLoop approves enrollment requests automatically: those of devices
// the operator claimed in advance (zero-touch onboarding: the request carries
// the device's factory serial number as label margo.org/serial), and every
// request carrying a provisioned name when auto-approval is enabled.
func (g *Gateway) enrollmentLoop() {
	for range time.Tick(10 * time.Second) {
		g.Store.RLock()
		auto := g.Store.S.Settings.AutoApproveEnrollment
		claimed := map[string]*DeviceClaim{}
		for _, c := range g.Store.S.Claims { // also onboarded ones: the device may enroll again (mode switch, reinstall)
			cp := *c
			claimed[c.Serial] = &cp
		}
		g.Store.RUnlock()
		if !auto && len(claimed) == 0 {
			continue
		}
		ers, err := g.Fctl.ListEnrollmentRequests()
		if err != nil {
			continue
		}
		for _, er := range ers {
			md, _ := er["metadata"].(map[string]interface{})
			spec, _ := er["spec"].(map[string]interface{})
			st, _ := er["status"].(map[string]interface{})
			if st != nil {
				if ap, ok := st["approval"].(map[string]interface{}); ok && ap["approved"] == true {
					continue
				}
			}
			labels, _ := spec["labels"].(map[string]interface{})
			extra, initial := enrollmentRequestLabels(labels)
			erName, _ := md["name"].(string)
			if serial, _ := labels["margo.org/serial"].(string); serial != "" && claimed[serial] != nil {
				c := claimed[serial]
				extra["margo.org/onboarding"] = "zero-touch"
				// the claim's labels are the initial labels: the operator's win on a device onboarded before
				if _, err := g.ApproveEnrollment(erName, approveReq{ClientID: c.ClientID, Role: c.Role, Labels: extra, Initial: c.Labels}); err == nil {
					g.Store.Lock()
					if cc := g.Store.S.Claims[c.Key]; cc != nil {
						cc.Status, cc.OnboardedAt = "onboarded", time.Now()
						_ = g.Store.SaveLocked()
					}
					g.Store.Unlock()
					g.Events.Add(Event{Channel: "gateway", Client: c.ClientID, Summary: fmt.Sprintf("zero-touch onboarding: enrollment %s of serial %s approved for the claim %s", erName, serial, c.ClientID)})
				}
				continue
			}
			if !auto {
				continue
			}
			name, _ := labels["margo.org/provisioned-name"].(string)
			if name == "" {
				continue
			}
			role, _ := labels["margo.org/role"].(string)
			_, _ = g.ApproveEnrollment(erName, approveReq{ClientID: name, Role: role, Labels: extra, Initial: initial})
		}
	}
}

func (g *Gateway) apiClient(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	g.Store.RLock()
	cl, ok := g.Store.S.Clients[id]
	var copyCl ClientRecord
	if ok {
		copyCl = *cl
		copyCl.AcquisitionMode = g.acquisitionMode(cl)
	}
	g.Store.RUnlock()
	if !ok {
		return &APIError{Status: 404, Msg: "unknown client"}
	}
	if copyCl.EnrollToken != "" {
		copyCl.EnrollToken = "(pending: delivered through the provisioning channel)"
	}
	var manifest interface{}
	_ = json.Unmarshal([]byte(copyCl.ManifestJSON), &manifest)
	var fdev map[string]interface{}
	if copyCl.FlightctlDevice != "" && g.Fctl != nil {
		fdev, _ = g.Fctl.GetDevice(copyCl.FlightctlDevice)
	}
	writeJSON(w, 200, map[string]interface{}{"client": copyCl, "manifest": manifest, "flightctlDevice": fdev})
	return nil
}

func (g *Gateway) apiClientSettings(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	g.Store.Lock()
	cl, ok := g.Store.S.Clients[id]
	if !ok {
		g.Store.Unlock()
		return &APIError{Status: 404, Msg: "unknown client"}
	}
	if cl.Adapted() {
		g.Store.Unlock()
		return &APIError{Status: 409, Msg: "flightctl mode: polling, downtime and child devices are WFM client settings; the flightctl agent follows its own update policy"}
	}
	s := cl.Settings
	if err := readJSON(r, &s); err != nil {
		g.Store.Unlock()
		return err
	}
	if s.PollingIntervalSeconds < 5 {
		s.PollingIntervalSeconds = 5
	}
	for _, tw := range s.PollingWindows {
		if _, err := time.Parse("15:04", tw.Start); err != nil {
			g.Store.Unlock()
			return &APIError{Status: 422, Msg: "polling window start MUST be HH:MM"}
		}
		if _, err := time.Parse("15:04", tw.End); err != nil {
			g.Store.Unlock()
			return &APIError{Status: 422, Msg: "polling window end MUST be HH:MM"}
		}
	}
	cl.Settings = s
	_ = g.Store.SaveLocked()
	g.Store.Unlock()
	g.Events.Add(Event{Channel: "gateway", Client: id, Summary: "client settings (polling / downtime) updated; delivered to the device through " + g.deliveryChannel()})
	g.kick(id)
	writeJSON(w, 200, s)
	return nil
}

func (g *Gateway) apiClientAction(w http.ResponseWriter, r *http.Request) error {
	id, action := r.PathValue("id"), r.PathValue("action")
	g.Store.Lock()
	cl, ok := g.Store.S.Clients[id]
	if !ok {
		g.Store.Unlock()
		return &APIError{Status: 404, Msg: "unknown client"}
	}
	if cl.Adapted() {
		switch action {
		case "rotate-svid", "acquisition", "reenroll", "sign-csr":
			g.Store.Unlock()
			return &APIError{Status: 409, Msg: "flightctl mode: the device runs only the flightctl agent and holds no Margo client credentials"}
		}
	}
	switch action {
	case "retire":
		cl.Status = "retired"
	case "reinstate":
		cl.Status = "active"
	case "rotate-svid":
		// installed: re-provisioned with a new operator key; enrolled: the
		// client renews through a CSR signed against its current SVID
		cl.RenewAfter = time.Now()
	case "acquisition":
		var req struct {
			Mode string `json:"mode"`
		}
		_ = readJSON(r, &req)
		if req.Mode != ModeInstalled && req.Mode != ModeEnrolled {
			g.Store.Unlock()
			return &APIError{Status: 422, Msg: "mode MUST be installed or enrolled"}
		}
		if req.Mode == ModeInstalled && g.Standalone() {
			g.Store.Unlock()
			return &APIError{Status: 409, Msg: "installed mode needs an operator provisioning channel for the private key; standalone devices use enrolled mode"}
		}
		if req.Mode != g.acquisitionMode(cl) {
			cl.AcquisitionMode = req.Mode
			cl.SVIDChainPEM, cl.EnrollToken, cl.EnrollTokenHash = "", "", ""
			cl.RenewAfter = time.Now()
			cl.SVIDNotAfter = time.Time{}
		}
	case "reenroll":
		// new one-time enrollment authorization (e.g. after device replacement)
		newEnrollTokenLocked(cl)
		cl.SVIDChainPEM = ""
	case "sign-csr":
		var req struct {
			CSR string `json:"csr"`
		}
		_ = readJSON(r, &req)
		g.Store.Unlock()
		chain, err := g.SignManualCSR(id, []byte(req.CSR))
		if err != nil {
			return &APIError{Status: 422, Msg: err.Error()}
		}
		g.Events.Add(Event{Channel: "mis", Client: id, Summary: "operator signed a CSR (manual enrolled-mode round-trip); chain delivered through " + g.deliveryChannel()})
		writeJSON(w, 201, map[string]interface{}{"chain": string(spiffe.CertsPEM(chain...)), "serial": chain[0].SerialNumber.Text(16),
			"spiffeId": chain[0].URIs[0].String(), "notAfter": chain[0].NotAfter})
		return nil
	case "observability":
		var req struct {
			Export bool `json:"export"`
		}
		_ = readJSON(r, &req)
		cl.ObservabilityExport = req.Export
	default:
		g.Store.Unlock()
		return &APIError{Status: 404, Msg: "unknown action"}
	}
	_ = g.Store.SaveLocked()
	copyCl := *cl
	g.Store.Unlock()
	g.Events.Add(Event{Channel: "gateway", Client: id, Summary: "client action: " + action})
	g.kick(id)
	writeJSON(w, 200, copyCl)
	return nil
}

func (g *Gateway) apiDecommission(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	g.Store.Lock()
	cl, ok := g.Store.S.Clients[id]
	if !ok {
		g.Store.Unlock()
		return &APIError{Status: 404, Msg: "unknown client"}
	}
	dev := cl.FlightctlDevice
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
	_ = g.Store.SaveLocked()
	g.Store.Unlock()
	if dev != "" && g.Fctl != nil {
		_ = g.Fctl.Decommission(dev)
		lastSpecHash.Delete(dev)
		g.Events.Add(Event{Channel: "gateway", Client: id, Summary: "client relationship removed and device decommissioned in flightctl"})
	} else {
		g.Events.Add(Event{Channel: "gateway", Client: id, Summary: "client relationship removed (the device now gets 403 Not Authorized)"})
	}
	w.WriteHeader(204)
	return nil
}

// ---------------------------------------------------------------------------
// Deployments
// ---------------------------------------------------------------------------

func (g *Gateway) apiDeployments(w http.ResponseWriter, r *http.Request) error {
	g.Store.RLock()
	defer g.Store.RUnlock()
	out := []*DeploymentRecord{}
	for _, d := range g.Store.S.Deployments {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	writeJSON(w, 200, out)
	return nil
}

func (g *Gateway) apiCreateDeployment(w http.ResponseWriter, r *http.Request) error {
	var req DeploymentRequest
	if err := readJSON(r, &req); err != nil {
		return err
	}
	rec, err := g.CreateDeployment(req)
	if err != nil {
		return err
	}
	writeJSON(w, 201, rec)
	return nil
}

// apiDeploymentYAML parses a user-authored ApplicationDeployment YAML.
// mode=parse returns the equivalent form request (YAML -> form), mode=preview
// renders the canonical document the WFM would publish, mode=create creates it.
func (g *Gateway) apiDeploymentYAML(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		YAML     string `json:"yaml"`
		Mode     string `json:"mode"`
		Force    bool   `json:"force"`
		ClientID string `json:"clientId"`
	}
	if err := readJSON(r, &req); err != nil {
		return err
	}
	dr, warn, err := g.ParseDeploymentYAML(req.YAML)
	if err != nil {
		return err
	}
	dr.Force, dr.ClientID = req.Force, req.ClientID
	switch req.Mode {
	case "parse":
		writeJSON(w, 200, map[string]interface{}{"request": dr, "warnings": warn})
		return nil
	case "preview":
		dr.DryRun = true
	}
	rec, err := g.CreateDeployment(*dr)
	if err != nil {
		return err
	}
	status := 201
	if dr.DryRun {
		status = 200
	}
	writeJSON(w, status, map[string]interface{}{"deployment": rec, "request": dr, "warnings": warn})
	return nil
}

func (g *Gateway) apiDeployment(w http.ResponseWriter, r *http.Request) error {
	g.Store.RLock()
	d, ok := g.Store.S.Deployments[r.PathValue("id")]
	var cp DeploymentRecord
	if ok {
		cp = *d
	}
	g.Store.RUnlock()
	if !ok {
		return &APIError{Status: 404, Msg: "deployment not found"}
	}
	resp := map[string]interface{}{"deployment": cp}
	if cp.Phase == "active" {
		g.Store.RLock()
		if pc := g.portConflictsLocked(cp.Doc, cp.ClientID, cp.ID); len(pc) > 0 {
			resp["portConflicts"] = pc
		}
		g.Store.RUnlock()
	}
	if cp.Southbound.Device != "" && g.Fctl != nil {
		if fd, err := g.Fctl.GetDevice(cp.Southbound.Device); err == nil {
			if fst, ok := fd["status"].(map[string]interface{}); ok {
				if up, ok := fst["updated"].(map[string]interface{}); ok && up["status"] != "UpToDate" {
					u := map[string]interface{}{"status": up["status"], "info": up["info"]}
					if conds, ok := fst["conditions"].([]interface{}); ok {
						for _, c := range conds {
							if cm, ok := c.(map[string]interface{}); ok && cm["type"] == "Updating" && cm["reason"] == "Error" {
								u["error"] = cm["message"]
							}
						}
					}
					resp["flightctlUpdate"] = u
				}
			}
			st := fctlSummary(fd)
			if apps, ok := st["applications"].([]interface{}); ok {
				var mine []interface{}
				for _, a := range apps {
					am, _ := a.(map[string]interface{})
					for _, n := range cp.Southbound.Apps {
						if am["name"] == n {
							mine = append(mine, a)
						}
					}
				}
				resp["flightctlApplications"] = mine
			}
		}
	}
	writeJSON(w, 200, resp)
	return nil
}

func (g *Gateway) apiUpdateDeployment(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Version string                 `json:"version"`
		Values  map[string]interface{} `json:"values"`
	}
	if err := readJSON(r, &req); err != nil {
		return err
	}
	rec, err := g.updateDeployment(r.PathValue("id"), req.Version, req.Values, r.URL.Query().Get("dryRun") == "true")
	if err != nil {
		return err
	}
	writeJSON(w, 200, rec)
	return nil
}

func (g *Gateway) apiDeleteDeployment(w http.ResponseWriter, r *http.Request) error {
	if err := g.DeleteDeployment(r.PathValue("id")); err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}

// ---------------------------------------------------------------------------
// Identity, events, metrics, provisioning
// ---------------------------------------------------------------------------

func (g *Gateway) apiIdentity(w http.ResponseWriter, r *http.Request) error {
	g.wfmMu.RLock()
	leaf, _ := x509Parse(g.wfmCert.Certificate[0])
	g.wfmMu.RUnlock()
	var bundle interface{}
	_ = json.Unmarshal(g.BundleJSON(), &bundle)
	rot := g.RotationState()
	g.Store.RLock()
	defMode, life := g.Store.S.Settings.DefaultAcquisition, g.Store.S.Settings.SVIDLifetimeHours
	g.Store.RUnlock()
	writeJSON(w, 200, map[string]interface{}{
		"trustDomain": g.Cfg.TrustDomain,
		"wfm": map[string]interface{}{"spiffeId": leaf.URIs[0].String(), "notAfter": leaf.NotAfter, "serial": leaf.SerialNumber.Text(16),
			"issuer": leaf.Issuer.CommonName},
		"trustAnchor":        certInfo(g.IssuingAnchor()),
		"issuingCA":          certInfo(g.IssuerCA().Cert),
		"rotationPhase":      rot.Phase,
		"refreshHint":        rot.RefreshHint,
		"sequence":           rot.Sequence,
		"defaultAcquisition": defMode,
		"svidLifetimeHours":  life,
		"enrollmentUrl":      fmt.Sprintf("https://%s:%d/enroll/v1/svid", g.Cfg.ExternalHost, g.Cfg.MISPort),
		"bundle":             bundle,
		"discovery":          fmt.Sprintf("https://%s:%d/.well-known/margo", g.Cfg.ExternalHost, g.Cfg.MISPort),
		"initialTrustAnchor": string(g.InfraCAPEM()),
	})
	return nil
}

func (g *Gateway) apiIdentitySettings(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		RefreshHint        *int    `json:"refreshHint"`
		DefaultAcquisition *string `json:"defaultAcquisition"`
		SVIDLifetimeHours  *int    `json:"svidLifetimeHours"`
	}
	if err := readJSON(r, &req); err != nil {
		return &APIError{Status: 400, Msg: err.Error()}
	}
	g.Store.Lock()
	s := &g.Store.S.Settings
	if req.RefreshHint != nil {
		if *req.RefreshHint < 30 || *req.RefreshHint > 86400 {
			g.Store.Unlock()
			return &APIError{Status: 422, Msg: "refreshHint MUST be between 30 and 86400 seconds"}
		}
		if *req.RefreshHint != s.BundleRefreshHint {
			s.BundleRefreshHint = *req.RefreshHint
			s.MISSequence++ // the published bundle changed
		}
	}
	if req.DefaultAcquisition != nil {
		if *req.DefaultAcquisition != ModeInstalled && *req.DefaultAcquisition != ModeEnrolled {
			g.Store.Unlock()
			return &APIError{Status: 422, Msg: "defaultAcquisition MUST be installed or enrolled"}
		}
		s.DefaultAcquisition = *req.DefaultAcquisition
	}
	if req.SVIDLifetimeHours != nil {
		if *req.SVIDLifetimeHours < 1 || *req.SVIDLifetimeHours > 24*90 {
			g.Store.Unlock()
			return &APIError{Status: 422, Msg: "svidLifetimeHours MUST be between 1 and 2160"}
		}
		s.SVIDLifetimeHours = *req.SVIDLifetimeHours
	}
	_ = g.Store.SaveLocked()
	g.Store.Unlock()
	g.Events.Add(Event{Channel: "gateway", Summary: "identity settings updated"})
	go g.kickAll()
	writeJSON(w, 200, map[string]interface{}{"ok": true})
	return nil
}

func (g *Gateway) apiEvents(w http.ResponseWriter, r *http.Request) error {
	since, _ := strconv.ParseUint(r.URL.Query().Get("since"), 10, 64)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit == 0 {
		limit = 300
	}
	writeJSON(w, 200, g.Events.Since(since, r.URL.Query().Get("channel"), limit))
	return nil
}

func (g *Gateway) apiMetrics(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	u := g.Cfg.PrometheusURL + "/api/v1/query?" + q.Encode()
	if q.Get("range") != "" {
		end := time.Now()
		start := end.Add(-30 * time.Minute)
		v := url.Values{"query": {q.Get("query")}, "start": {strconv.FormatInt(start.Unix(), 10)}, "end": {strconv.FormatInt(end.Unix(), 10)}, "step": {"30"}}
		u = g.Cfg.PrometheusURL + "/api/v1/query_range?" + v.Encode()
	}
	resp, err := http.Get(u)
	if err != nil {
		return &APIError{Status: 502, Msg: "metrics backend unavailable: " + err.Error()}
	}
	defer resp.Body.Close()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
	return nil
}

func (g *Gateway) apiAgentConfig(w http.ResponseWriter, r *http.Request) error {
	name := r.URL.Query().Get("name")
	if name == "" || !spiffe.ValidSegment(name) {
		return &APIError{Status: 400, Msg: "name is required"}
	}
	if g.Fctl == nil {
		return &APIError{Status: 409, Msg: "no fleet manager in standalone mode: use /wfm/v1/clients/{id}/bootstrap"}
	}
	cfg, err := g.Fctl.AgentConfig(name)
	if err != nil {
		return err
	}
	role := r.URL.Query().Get("role")
	if role != "" {
		cfg += "  margo.org/role: " + role + "\n"
	}
	if r.URL.Query().Get("k8s") == "true" {
		cfg += "  margo.org/k8s: \"true\"\n"
	}
	// zero-touch devices: the factory serial number (matched against claims) and site/line
	for _, k := range []string{"serial", "site", "line"} {
		v := strings.TrimSpace(r.URL.Query().Get(k))
		if v == "" {
			continue
		}
		key := k
		if k == "serial" {
			key = "margo.org/serial"
		}
		q, _ := json.Marshal(v) // a JSON string is a valid YAML scalar
		cfg += "  " + key + ": " + string(q) + "\n"
	}
	w.Header().Set("Content-Type", "application/yaml")
	_, _ = w.Write([]byte(cfg))
	return nil
}

var _ = oci.MediaManifest
