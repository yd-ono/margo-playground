package gateway

import (
	"crypto/rand"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/margo-demo/margo/pkg/margo"
	"gopkg.in/yaml.v3"
)

// DeploymentRequest is the north-bound request to instantiate an
// ApplicationDeployment from an Application Description.
type DeploymentRequest struct {
	Repository       string                 `json:"repository"`
	Version          string                 `json:"version"`
	ProfileID        string                 `json:"profileId"`        // deployment profile id (or index "#0")
	WorkloadTargetID string                 `json:"workloadTargetId"` // workloadTargetId, gw/child or gw/*
	ClientID         string                 `json:"clientId"`         // optional disambiguation
	Name             string                 `json:"name"`             // metadata.name (optional)
	Namespace        string                 `json:"namespace"`        // metadata.namespace (optional)
	Values           map[string]interface{} `json:"values"`           // user parameter values
	Force            bool                   `json:"force"`            // deploy even if placement is not satisfied
	DryRun           bool                   `json:"dryRun"`           // render the ApplicationDeployment without creating it
}

type APIError struct {
	Status int
	Msg    string
	Fields margo.FieldErrors
}

func (e *APIError) Error() string { return e.Msg }

func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func (g *Gateway) findVersion(repo, version string) (*AppPackage, *AppVersion, error) {
	pkg, ok := g.Store.S.Packages[repo]
	if !ok {
		return nil, nil, &APIError{Status: 404, Msg: "unknown application package " + repo}
	}
	if version == "" {
		version = pkg.Latest
	}
	v, ok := pkg.Versions[version]
	if !ok {
		return nil, nil, &APIError{Status: 404, Msg: "unknown version " + version}
	}
	return pkg, v, nil
}

func findProfile(ad *margo.ApplicationDescription, id string) (*margo.DeploymentProfile, error) {
	for i := range ad.DeploymentProfiles {
		dp := &ad.DeploymentProfiles[i]
		if dp.ID == id || fmt.Sprintf("#%d", i) == id {
			return dp, nil
		}
	}
	return nil, &APIError{Status: 422, Msg: "unknown deployment profile " + id}
}

// resolveTarget finds the client owning the workload target. For "gw/*" the
// parent gateway target is returned.
func (g *Gateway) resolveTarget(targetID, clientID string) (*TargetRecord, error) {
	look := targetID
	if strings.HasSuffix(look, "/*") {
		look = strings.TrimSuffix(look, "/*")
	}
	var found []*TargetRecord
	for _, t := range g.Store.S.Targets {
		if t.WorkloadTargetID == look && (clientID == "" || t.ClientID == clientID) {
			found = append(found, t)
		}
	}
	if len(found) == 0 {
		return nil, &APIError{Status: 404, Msg: fmt.Sprintf("workload target %q has not reported a profile", look)}
	}
	if len(found) > 1 {
		return nil, &APIError{Status: 409, Msg: fmt.Sprintf("workload target %q is ambiguous across clients; specify clientId", look)}
	}
	return found[0], nil
}

// buildParameters merges description defaults and user values, validating each
// value against its configuration schema. Parameters without a value are
// omitted (never serialized as null/empty).
func buildParameters(ad *margo.ApplicationDescription, dp *margo.DeploymentProfile, user map[string]interface{}, prev map[string]interface{}) (map[string]margo.ParameterValue, map[string]interface{}, margo.FieldErrors) {
	comp := map[string]bool{}
	for _, c := range dp.Components {
		comp[c.Name] = true
	}
	var errs margo.FieldErrors
	out := map[string]margo.ParameterValue{}
	effective := map[string]interface{}{}
	for _, name := range margo.SortedKeys(ad.Parameters) {
		prm := ad.Parameters[name]
		setting, schema := ad.SchemaFor(name)
		var val interface{} = prm.Value
		if uv, ok := user[name]; ok && setting != nil {
			val = uv
		}
		if setting != nil && setting.Immutable && prev != nil {
			if pv, had := prev[name]; had && !reflect.DeepEqual(fmt.Sprint(pv), fmt.Sprint(val)) {
				errs = append(errs, margo.FieldError{Field: "values." + name, Message: "immutable: the value MUST NOT be changed once used to install the application"})
				continue
			}
		}
		cv, present, err := margo.CoerceAndValidate(schema, val)
		if err != nil {
			errs = append(errs, margo.FieldError{Field: "values." + name, Message: err.Error()})
			continue
		}
		if !present {
			continue
		}
		var targets []margo.Target
		for _, t := range prm.Targets {
			var cs []string
			for _, c := range t.Components {
				if comp[c] {
					cs = append(cs, c)
				}
			}
			if len(cs) > 0 {
				targets = append(targets, margo.Target{Pointer: t.Pointer, Components: cs})
			}
		}
		if len(targets) == 0 {
			continue // parameter does not apply to the selected deployment profile
		}
		out[name] = margo.ParameterValue{Value: cv, Targets: targets}
		effective[name] = cv
	}
	if len(out) == 0 {
		out = nil
	}
	return out, effective, errs
}

// EvaluateFor returns the placement result of a profile against a target.
func (g *Gateway) EvaluateFor(t *TargetRecord, dp *margo.DeploymentProfile) margo.PlacementResult {
	return margo.EvaluatePlacement(t.Profile.Characteristics, dp.Key, dp.PlacementConstraints)
}

// childTargets returns the reported children of a gateway target.
func (g *Gateway) childTargets(client, parent string) []*TargetRecord {
	var out []*TargetRecord
	for _, t := range g.Store.S.Targets {
		if t.ClientID == client && t.Parent == parent {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].WorkloadTargetID < out[j].WorkloadTargetID })
	return out
}

func renderDoc(doc *margo.ApplicationDeployment) (string, string, error) {
	b, err := yaml.Marshal(doc)
	if err != nil {
		return "", "", err
	}
	return string(b), margo.Digest(b), nil
}

// rerenderLegacyDeployments re-renders ApplicationDeployment YAMLs that were
// stored before the Playground followed Preview Release 4 (metadata.deviceId).
// The document gets a new digest, so each affected client is served a newer
// State Manifest and adopts the re-rendered document.
func (g *Gateway) rerenderLegacyDeployments() {
	g.Store.Lock()
	defer g.Store.Unlock()
	clients := map[string]bool{}
	for _, rec := range g.Store.S.Deployments {
		if rec.Doc == nil || !strings.Contains(rec.YAML, "\n    deviceId:") {
			continue
		}
		if rec.Doc.Metadata.WorkloadTargetID == "" {
			rec.Doc.Metadata.WorkloadTargetID = rec.WorkloadTargetID
		}
		y, d, err := renderDoc(rec.Doc)
		if err != nil {
			continue
		}
		g.blobs.Put(d, []byte(y))
		rec.YAML, rec.Digest = y, d
		rec.Digests = append(rec.Digests, d)
		clients[rec.ClientID] = true
	}
	if len(clients) == 0 {
		return
	}
	for id := range clients {
		g.recomputeManifestLocked(id)
		g.kick(id)
	}
	_ = g.Store.SaveLocked()
}

// CreateDeployment instantiates an ApplicationDeployment.
func (g *Gateway) CreateDeployment(req DeploymentRequest) (*DeploymentRecord, error) {
	g.Store.Lock()
	defer g.Store.Unlock()
	pkg, ver, err := g.findVersion(req.Repository, req.Version)
	if err != nil {
		return nil, err
	}
	ad := ver.Description
	dp, err := findProfile(ad, req.ProfileID)
	if err != nil {
		return nil, err
	}
	if !margo.ValidDeploymentWorkloadTargetID(req.WorkloadTargetID) {
		return nil, &APIError{Status: 422, Msg: "invalid workloadTargetId"}
	}
	t, err := g.resolveTarget(req.WorkloadTargetID, req.ClientID)
	if err != nil {
		return nil, err
	}
	cl := g.Store.S.Clients[t.ClientID]
	if cl == nil || cl.Status != "active" {
		return nil, &APIError{Status: 409, Msg: "the WFM client relationship for this target is not active"}
	}
	if m := g.registeredInOtherMode(cl); m != "" {
		return nil, &APIError{Status: 409, Msg: fmt.Sprintf("device %s is registered in %s mode and is not managed in the running mode", cl.ClientID, m)}
	}
	var placement margo.PlacementResult
	if strings.HasSuffix(req.WorkloadTargetID, "/*") {
		kids := g.childTargets(t.ClientID, t.WorkloadTargetID)
		if len(kids) == 0 {
			return nil, &APIError{Status: 422, Msg: "autonomous placement requires a see-thru gateway with child workload targets"}
		}
		placement = margo.PlacementResult{Key: dp.Key, Summary: "autonomous placement: the see-thru gateway selects the child workload target"}
		for _, k := range kids {
			r := g.EvaluateFor(k, dp)
			if r.Eligible {
				placement.Eligible = true
				placement.KeySupported = true
			}
			placement.RuleSets = append(placement.RuleSets, margo.RuleSetResult{Matched: r.Eligible,
				Expressions: []margo.ExpressionResult{{Expression: k.WorkloadTargetID, Matched: r.Eligible, Reason: r.Summary}}})
		}
	} else {
		placement = g.EvaluateFor(t, dp)
	}
	if !placement.Eligible && !req.Force && !req.DryRun {
		return nil, &APIError{Status: 422, Msg: "placement not satisfied: " + placement.Summary}
	}
	params, eff, ferrs := buildParameters(ad, dp, req.Values, nil)
	if len(ferrs) > 0 {
		return nil, &APIError{Status: 422, Msg: "parameter validation failed", Fields: ferrs}
	}
	id := newUUID()
	if req.DryRun {
		id = "00000000-0000-4000-8000-000000000000" // assigned by the WFM on creation
	}
	name := req.Name
	if name == "" {
		name = fmt.Sprintf("%s-%s", ad.ID, id[:8])
	}
	ns := req.Namespace
	if ns == "" {
		ns = "margo"
	}
	doc := &margo.ApplicationDeployment{
		ID: id,
		Metadata: margo.DeploymentMetadata{Name: name, Namespace: ns, WorkloadTargetID: req.WorkloadTargetID,
			Labels: map[string]string{"margo.org/application-version": ad.Metadata.Version}},
		Spec: margo.ApplicationDeploymentSpec{ApplicationID: ad.ID, Parameters: params,
			DeploymentProfile: margo.DeploymentProfileRef{Key: dp.Key, Components: dp.Components,
				PlacementConstraints: dp.PlacementConstraints, Extensions: dp.Extensions}},
	}
	y, d, err := renderDoc(doc)
	if err != nil {
		return nil, err
	}
	conflicts := g.portConflictsLocked(doc, t.ClientID, "")
	if len(conflicts) > 0 && !req.Force && !req.DryRun {
		return nil, &APIError{Status: 409, Msg: "host port already in use on the device", Fields: conflictFields(conflicts)}
	}
	now := time.Now()
	rec := &DeploymentRecord{ID: id, ClientID: t.ClientID, WorkloadTargetID: req.WorkloadTargetID, AppID: ad.ID, Repository: pkg.Repository,
		Version: ad.Metadata.Version, ProfileID: req.ProfileID, ProfileKey: dp.Key, UserValues: eff, Doc: doc, YAML: y,
		Digest: d, Digests: []string{d}, Phase: "active", CreatedAt: now, UpdatedAt: now, Revision: 1, Placement: &placement}
	if req.DryRun {
		rec.Phase = "preview"
		rec.Conflicts = conflicts
		return rec, nil
	}
	g.blobs.Put(d, []byte(y))
	g.Store.S.Deployments[id] = rec
	g.recomputeManifestLocked(t.ClientID)
	_ = g.Store.SaveLocked()
	g.Events.Add(Event{Channel: "gateway", Client: t.ClientID, Summary: fmt.Sprintf("ApplicationDeployment %s created for %s (%s %s)", id, req.WorkloadTargetID, ad.ID, ad.Metadata.Version)})
	g.kick(t.ClientID)
	return rec, nil
}

// UpdateDeployment changes parameter values and/or the application version.
func (g *Gateway) UpdateDeployment(id string, version string, values map[string]interface{}) (*DeploymentRecord, error) {
	return g.updateDeployment(id, version, values, false)
}

func (g *Gateway) updateDeployment(id string, version string, values map[string]interface{}, dryRun bool) (*DeploymentRecord, error) {
	g.Store.Lock()
	defer g.Store.Unlock()
	rec, ok := g.Store.S.Deployments[id]
	if !ok || rec.Phase != "active" {
		return nil, &APIError{Status: 404, Msg: "deployment not found"}
	}
	if version == "" {
		version = rec.Version
	}
	_, ver, err := g.findVersion(rec.Repository, version)
	if err != nil {
		return nil, err
	}
	ad := ver.Description
	dp, err := findProfile(ad, rec.ProfileID)
	if err != nil {
		return nil, err
	}
	merged := map[string]interface{}{}
	for k, v := range rec.UserValues {
		merged[k] = v
	}
	for k, v := range values {
		merged[k] = v
	}
	params, eff, ferrs := buildParameters(ad, dp, merged, rec.UserValues)
	if len(ferrs) > 0 {
		return nil, &APIError{Status: 422, Msg: "parameter validation failed", Fields: ferrs}
	}
	doc := *rec.Doc
	doc.Metadata.Labels = map[string]string{"margo.org/application-version": ad.Metadata.Version}
	doc.Spec.Parameters = params
	doc.Spec.DeploymentProfile = margo.DeploymentProfileRef{Key: dp.Key, Components: dp.Components,
		PlacementConstraints: dp.PlacementConstraints, Extensions: dp.Extensions}
	y, d, err := renderDoc(&doc)
	if err != nil {
		return nil, err
	}
	if d == rec.Digest {
		return rec, nil
	}
	conflicts := g.portConflictsLocked(&doc, rec.ClientID, rec.ID)
	if len(conflicts) > 0 && !dryRun {
		return nil, &APIError{Status: 409, Msg: "host port already in use on the device", Fields: conflictFields(conflicts)}
	}
	if dryRun {
		cp := *rec
		cp.Conflicts = conflicts
		cp.Doc, cp.YAML, cp.Digest, cp.UserValues, cp.Version, cp.Revision = &doc, y, d, eff, ad.Metadata.Version, rec.Revision+1
		return &cp, nil
	}
	rec.Doc, rec.YAML, rec.Digest, rec.UserValues, rec.Version = &doc, y, d, eff, ad.Metadata.Version
	rec.Digests = append(rec.Digests, d)
	rec.Revision++
	rec.UpdatedAt = time.Now()
	g.blobs.Put(d, []byte(y))
	g.recomputeManifestLocked(rec.ClientID)
	_ = g.Store.SaveLocked()
	g.Events.Add(Event{Channel: "gateway", Client: rec.ClientID, Summary: fmt.Sprintf("ApplicationDeployment %s updated (revision %d)", id, rec.Revision)})
	g.kick(rec.ClientID)
	return rec, nil
}

// DeleteDeployment removes the deployment from the desired state. Removal is
// signalled to the client solely by absence from the state manifest.
func (g *Gateway) DeleteDeployment(id string) error {
	g.Store.Lock()
	defer g.Store.Unlock()
	rec, ok := g.Store.S.Deployments[id]
	if !ok {
		return &APIError{Status: 404, Msg: "deployment not found"}
	}
	if rec.Phase == "active" {
		rec.Phase = "deleting"
		rec.UpdatedAt = time.Now()
		rec.DeletedAt, rec.RemovalSeenAt = rec.UpdatedAt, time.Time{}
		g.recomputeManifestLocked(rec.ClientID)
	} else {
		delete(g.Store.S.Deployments, id) // purge a finished record
	}
	_ = g.Store.SaveLocked()
	g.kick(rec.ClientID)
	return nil
}

// recomputeManifestLocked rebuilds the client's state manifest when the set of
// deployments (or any deployment digest) changed. manifestVersion is a single
// strictly increasing sequence per client starting at 1.
func (g *Gateway) recomputeManifestLocked(clientID string) {
	cl := g.Store.S.Clients[clientID]
	if cl == nil {
		return
	}
	var deps []*DeploymentRecord
	for _, d := range g.Store.S.Deployments {
		if d.ClientID == clientID && d.Phase == "active" {
			deps = append(deps, d)
		}
	}
	sort.Slice(deps, func(i, j int) bool { return deps[i].ID < deps[j].ID })
	var keyParts []string
	for _, d := range deps {
		keyParts = append(keyParts, d.ID+"@"+d.Digest)
	}
	key := strings.Join(keyParts, ",")
	if cl.ManifestJSON != "" && key == cl.ManifestKey {
		return
	}
	cl.ManifestVersion++
	m := margo.StateManifest{ManifestVersion: cl.ManifestVersion, Deployments: []margo.DeploymentManifestRef{}}
	var files []margo.BundleFile
	for _, d := range deps {
		m.Deployments = append(m.Deployments, margo.DeploymentManifestRef{DeploymentID: d.ID, Digest: d.Digest,
			SizeBytes: int64(len(d.YAML)), URL: "/api/v1/deployments/" + d.ID + "/" + d.Digest})
		files = append(files, margo.BundleFile{Name: d.ID + ".yaml", Content: []byte(d.YAML)})
	}
	if len(files) > 0 {
		bundle, err := margo.BuildBundle(files)
		if err == nil {
			bd := margo.Digest(bundle)
			g.blobs.Put(bd, bundle)
			m.Bundle = &margo.DeploymentBundleRef{MediaType: margo.MediaBundleV1, Digest: bd, SizeBytes: int64(len(bundle)), URL: "/api/v1/bundles/" + bd}
			cl.Bundles = append(cl.Bundles, bd)
			if len(cl.Bundles) > 50 {
				cl.Bundles = cl.Bundles[len(cl.Bundles)-50:]
			}
		}
	}
	body, _ := margo.CanonicalJSON(m)
	cl.ManifestJSON = string(body)
	cl.ManifestETag = `"` + margo.Digest(body) + `"`
	cl.ManifestKey = key
	cl.ManifestHistory = append(cl.ManifestHistory, ManifestEvent{Version: cl.ManifestVersion, ETag: cl.ManifestETag, Deployments: len(deps), At: time.Now()})
	if len(cl.ManifestHistory) > 100 {
		cl.ManifestHistory = cl.ManifestHistory[len(cl.ManifestHistory)-100:]
	}
	g.Events.Add(Event{Channel: "gateway", Client: clientID, Summary: fmt.Sprintf("state manifest v%d published (%d deployments) ETag %s", cl.ManifestVersion, len(deps), cl.ManifestETag)})
}

// kick schedules south-bound reconciliation for a client.
func (g *Gateway) kick(clientID string) {
	select {
	case g.syncCh <- clientID:
	default:
	}
}

// ParseDeploymentYAML maps a user-authored ApplicationDeployment document to a
// deployment request. The WFM stays authoritative: components, parameter
// targets and placement constraints are always re-derived from the
// Application Description; only metadata, the selected deployment profile and
// the parameter values are taken from the document.
func (g *Gateway) ParseDeploymentYAML(src string) (*DeploymentRequest, []string, error) {
	var doc margo.ApplicationDeployment
	dec := yaml.NewDecoder(strings.NewReader(src))
	if err := dec.Decode(&doc); err != nil {
		return nil, nil, &APIError{Status: 400, Msg: "YAML: " + err.Error()}
	}
	var fe margo.FieldErrors
	if doc.Spec.ApplicationID == "" {
		fe = append(fe, margo.FieldError{Field: "spec.applicationId", Message: "required"})
	}
	if doc.Metadata.WorkloadTargetID == "" {
		fe = append(fe, margo.FieldError{Field: "metadata.workloadTargetId", Message: "required"})
	} else if !margo.ValidDeploymentWorkloadTargetID(doc.Metadata.WorkloadTargetID) {
		fe = append(fe, margo.FieldError{Field: "metadata.workloadTargetId", Message: "invalid workload target id"})
	}
	if doc.Spec.DeploymentProfile.Key == "" {
		fe = append(fe, margo.FieldError{Field: "spec.deploymentProfile.key", Message: "required"})
	}
	if len(fe) > 0 {
		return nil, nil, &APIError{Status: 422, Msg: "the ApplicationDeployment is incomplete", Fields: fe}
	}
	var warn []string
	g.Store.RLock()
	defer g.Store.RUnlock()
	var pkg *AppPackage
	for _, p := range g.Store.S.Packages {
		for _, v := range p.Versions {
			if v.Description != nil && v.Description.ID == doc.Spec.ApplicationID {
				pkg = p
			}
		}
	}
	if pkg == nil {
		return nil, nil, &APIError{Status: 422, Msg: "no registered Application Package has id " + doc.Spec.ApplicationID,
			Fields: margo.FieldErrors{{Field: "spec.applicationId", Message: "unknown application"}}}
	}
	version := doc.Metadata.Labels["margo.org/application-version"]
	if _, ok := pkg.Versions[version]; !ok {
		if version != "" {
			warn = append(warn, "version "+version+" is not in the registry; using "+pkg.Latest)
		}
		version = pkg.Latest
	}
	ad := pkg.Versions[version].Description
	profileID := ""
	for i, dp := range ad.DeploymentProfiles {
		if dp.Key != doc.Spec.DeploymentProfile.Key {
			continue
		}
		id := dp.ID
		if id == "" {
			id = fmt.Sprintf("#%d", i)
		}
		if profileID == "" {
			profileID = id
		}
		if len(doc.Spec.DeploymentProfile.Components) > 0 && len(dp.Components) == len(doc.Spec.DeploymentProfile.Components) &&
			dp.Components[0].Name == doc.Spec.DeploymentProfile.Components[0].Name {
			profileID = id
		}
	}
	if profileID == "" {
		return nil, nil, &APIError{Status: 422, Msg: "the application has no deployment profile with key " + doc.Spec.DeploymentProfile.Key,
			Fields: margo.FieldErrors{{Field: "spec.deploymentProfile.key", Message: "not offered by " + ad.ID}}}
	}
	values := map[string]interface{}{}
	for name, pv := range doc.Spec.Parameters {
		if _, ok := ad.Parameters[name]; !ok {
			warn = append(warn, "parameter "+name+" is not defined by the application and is ignored")
			continue
		}
		if setting, _ := ad.SchemaFor(name); setting == nil {
			warn = append(warn, "parameter "+name+" is not user-configurable; the description's value is used")
			continue
		}
		values[name] = pv.Value
	}
	if doc.ID != "" && doc.ID != "00000000-0000-4000-8000-000000000000" {
		warn = append(warn, "id is assigned by the WFM; the given id is ignored")
	}
	ns := doc.Metadata.Namespace
	name := doc.Metadata.Name
	if name == ad.ID+"-00000000" || strings.HasSuffix(name, "-xxxxxxxx") {
		name = "" // preview placeholder: the WFM generates the name
	}
	return &DeploymentRequest{Repository: pkg.Repository, Version: version, ProfileID: profileID, WorkloadTargetID: doc.Metadata.WorkloadTargetID,
		Name: name, Namespace: ns, Values: values}, warn, nil
}
