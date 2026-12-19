package gateway

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/margo-demo/margo/pkg/margo"
	"github.com/margo-demo/margo/pkg/oci"
	"gopkg.in/yaml.v3"
)

// ComposeArchive is a validated, extracted Margo Compose Archive.
type ComposeArchive struct {
	TopDir string
	Files  map[string][]byte // relative to the top-level directory
	Mode   map[string]int64
}

// ValidateComposeArchive applies the Compose Archive structural and security
// rules before anything is extracted or deployed.
func ValidateComposeArchive(blob []byte) (*ComposeArchive, error) {
	gz, err := gzip.NewReader(bytes.NewReader(blob))
	if err != nil {
		return nil, fmt.Errorf("not a gzip archive: %w", err)
	}
	tr := tar.NewReader(gz)
	ca := &ComposeArchive{Files: map[string][]byte{}, Mode: map[string]int64{}}
	tops := map[string]bool{}
	total := 0
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		name := h.Name
		if strings.HasPrefix(name, "/") {
			return nil, fmt.Errorf("absolute path %q is not allowed", name)
		}
		for _, seg := range strings.Split(name, "/") {
			if seg == ".." {
				return nil, fmt.Errorf("path traversal in %q", name)
			}
		}
		clean := path.Clean(strings.TrimPrefix(name, "./"))
		if clean == "." {
			continue
		}
		top := strings.SplitN(clean, "/", 2)[0]
		tops[top] = true
		switch h.Typeflag {
		case tar.TypeSymlink, tar.TypeLink:
			target := h.Linkname
			if strings.HasPrefix(target, "/") {
				return nil, fmt.Errorf("link %q targets an absolute path", name)
			}
			resolved := path.Clean(path.Join(path.Dir(clean), target))
			if h.Typeflag == tar.TypeLink {
				resolved = path.Clean(target)
			}
			if !strings.HasPrefix(resolved+"/", top+"/") {
				return nil, fmt.Errorf("link %q points outside the top-level directory", name)
			}
		case tar.TypeReg:
			rel := strings.TrimPrefix(clean, top+"/")
			if rel == clean { // file at archive root
				return nil, fmt.Errorf("file %q is outside the single top-level directory", name)
			}
			b, err := io.ReadAll(io.LimitReader(tr, 32<<20))
			if err != nil {
				return nil, err
			}
			total += len(b)
			if total > 64<<20 {
				return nil, fmt.Errorf("archive too large")
			}
			ca.Files[rel] = b
			ca.Mode[rel] = h.Mode & 0o777 // setuid/setgid/sticky are never preserved
		}
	}
	if len(tops) != 1 {
		return nil, fmt.Errorf("archive MUST contain exactly one top-level directory (found %d)", len(tops))
	}
	for t := range tops {
		ca.TopDir = t
	}
	if _, ok := ca.Files["compose.yaml"]; !ok {
		return nil, fmt.Errorf("top-level directory MUST contain compose.yaml")
	}
	return ca, nil
}

// componentCache caches validated compose archives by repository@revision.
type componentCache struct {
	mu sync.Mutex
	m  map[string]*ComposeArchive
}

var compCache = &componentCache{m: map[string]*ComposeArchive{}}

func (g *Gateway) registryFor(host string) *oci.Client {
	if host == g.Cfg.RegistryHost || host == g.Cfg.RegistryAPI {
		return g.Registry
	}
	pool, _ := x509.SystemCertPool()
	if pool == nil {
		pool = x509.NewCertPool()
	}
	pool.AddCert(g.Infra.Cert)
	c := oci.NewClient(host, pool)
	c.Trace = g.Registry.Trace
	return c
}

// FetchComposeComponent pulls a Margo Compose component from the component
// registry, checks artifactType / layer media type / annotations, verifies the
// OCI digest and validates the archive.
func (g *Gateway) FetchComposeComponent(p margo.ComponentProperties) (*ComposeArchive, string, error) {
	key := p.Repository + "@" + p.Revision
	compCache.mu.Lock()
	if ca, ok := compCache.m[key]; ok {
		compCache.mu.Unlock()
		return ca, "", nil
	}
	compCache.mu.Unlock()
	host, repo, err := oci.ParseRef(p.Repository)
	if err != nil {
		return nil, "", err
	}
	c := g.registryFor(host)
	m, _, _, err := c.GetManifest(repo, p.Revision)
	if err != nil {
		return nil, "", err
	}
	if m.ArtifactType != margo.ArtifactTypeCompose {
		return nil, "", fmt.Errorf("artifactType MUST be %s", margo.ArtifactTypeCompose)
	}
	if len(m.Layers) != 1 || m.Layers[0].MediaType != margo.MediaComposeArchive {
		return nil, "", fmt.Errorf("a compose component MUST have a single %s layer", margo.MediaComposeArchive)
	}
	l := m.Layers[0]
	if l.Annotations["org.margo.component.type"] != "compose" || l.Annotations["org.margo.component.version"] != p.Revision {
		return nil, "", fmt.Errorf("layer annotations org.margo.component.type/version are missing or do not match revision %s", p.Revision)
	}
	blob, err := c.GetBlob(repo, l.Digest) // digest verified before extraction
	if err != nil {
		return nil, "", err
	}
	ca, err := ValidateComposeArchive(blob)
	if err != nil {
		return nil, "", err
	}
	compCache.mu.Lock()
	compCache.m[key] = ca
	compCache.mu.Unlock()
	return ca, l.Digest, nil
}

// AppName returns the flightctl application name used for one component.
func AppName(deploymentID, component string) string {
	n := strings.ToLower(fmt.Sprintf("m-%s-%s", deploymentID[:8], component))
	return strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '.' || r == '_' {
			return r
		}
		return '-'
	}, n)
}

func HelmNamespace(deploymentID string) string { return "margo-" + deploymentID[:8] }

func scalarString(v interface{}) string {
	switch t := v.(type) {
	case []interface{}:
		parts := make([]string, len(t))
		for i, e := range t {
			parts[i] = fmt.Sprint(e)
		}
		return strings.Join(parts, ",")
	case float64:
		return strings.TrimSuffix(strings.TrimSuffix(fmt.Sprintf("%f", t), "0000"), ".00")
	}
	return fmt.Sprint(v)
}

// setPath sets a dotted Helm value path (a.b.c) in a nested map.
func setPath(m map[string]interface{}, dotted string, v interface{}) {
	parts := strings.Split(dotted, ".")
	cur := m
	for _, p := range parts[:len(parts)-1] {
		next, ok := cur[p].(map[string]interface{})
		if !ok {
			next = map[string]interface{}{}
			cur[p] = next
		}
		cur = next
	}
	cur[parts[len(parts)-1]] = v
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

// workloadApps translates one ApplicationDeployment into flightctl applications.
func (g *Gateway) workloadApps(rec *DeploymentRecord) ([]map[string]interface{}, []map[string]interface{}, error) {
	doc := rec.Doc
	var apps, files []map[string]interface{}
	for _, c := range doc.Spec.DeploymentProfile.Components {
		name := AppName(doc.ID, c.Name)
		switch doc.Spec.DeploymentProfile.Key {
		case margo.DeploymentKeyCompose:
			ca, _, err := g.FetchComposeComponent(c.Properties)
			if err != nil {
				return nil, nil, fmt.Errorf("component %s: %w", c.Name, err)
			}
			env := map[string]string{"MARGO_DEPLOYMENT_ID": doc.ID, "MARGO_COMPONENT": c.Name, "MARGO_APPLICATION_ID": doc.Spec.ApplicationID}
			for pn, pv := range doc.Spec.Parameters {
				_ = pn
				for _, t := range pv.Targets {
					for _, tc := range t.Components {
						if tc == c.Name {
							env[t.Pointer] = scalarString(pv.Value)
						}
					}
				}
			}
			// flightctl accepts only compose files inline in a compose application:
			// other archive files are delivered through the device config provider
			// and the compose file's references are rewritten to their absolute path.
			base := "/var/lib/margo/components/" + name
			rewrite := map[string]string{}
			for _, rel := range sortedFiles(ca.Files) {
				if rel == "compose.yaml" {
					continue
				}
				abs := base + "/" + rel
				rewrite[rel], rewrite["./"+rel] = abs, abs
				files = append(files, map[string]interface{}{"path": abs, "content": b64(ca.Files[rel]), "contentEncoding": "base64", "mode": 0o644})
			}
			composeYAML, err := rewriteRefs(ca.Files["compose.yaml"], rewrite)
			if err != nil {
				return nil, nil, fmt.Errorf("component %s: compose.yaml: %w", c.Name, err)
			}
			inline := []map[string]interface{}{{"path": "podman-compose.yaml", "content": b64(composeYAML), "contentEncoding": "base64"}}
			apps = append(apps, map[string]interface{}{"name": name, "appType": "compose", "inline": inline, "envVars": env})
		case margo.DeploymentKeyHelm:
			_, repo, err := oci.ParseRef(c.Properties.Repository)
			if err != nil {
				return nil, nil, err
			}
			host, _, _ := oci.ParseRef(c.Properties.Repository)
			values := map[string]interface{}{}
			for _, pv := range doc.Spec.Parameters {
				for _, t := range pv.Targets {
					for _, tc := range t.Components {
						if tc == c.Name {
							setPath(values, t.Pointer, pv.Value)
						}
					}
				}
			}
			app := map[string]interface{}{"name": name, "appType": "helm", "image": host + "/" + repo + ":" + c.Properties.Revision,
				"namespace": HelmNamespace(doc.ID)}
			if len(values) > 0 {
				app["values"] = values
			}
			apps = append(apps, app)
		default:
			return nil, nil, fmt.Errorf("deployment technology %q is not supported by this WFM back-end", doc.Spec.DeploymentProfile.Key)
		}
	}
	return apps, files, nil
}

// rewriteRefs replaces scalar values that reference archive files.
func rewriteRefs(src []byte, m map[string]string) ([]byte, error) {
	if len(m) == 0 {
		return src, nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(src, &doc); err != nil {
		return nil, err
	}
	var walk func(n *yaml.Node)
	walk = func(n *yaml.Node) {
		if n.Kind == yaml.ScalarNode {
			if v, ok := m[n.Value]; ok {
				n.Value = v
			} else if i := strings.IndexByte(n.Value, ':'); i > 0 { // volume "src:dst[:opts]"
				if v, ok := m[n.Value[:i]]; ok {
					n.Value = v + n.Value[i:]
				}
			}
		}
		for _, c := range n.Content {
			walk(c)
		}
	}
	walk(&doc)
	return yaml.Marshal(&doc)
}

func sortedFiles(m map[string][]byte) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// ---------------------------------------------------------------------------
// Device platform (Margo WFM client, OTEL collector, identity material)
// ---------------------------------------------------------------------------

// ClientFileConfig is /etc/margo/client.yaml on a device.
type ClientFileConfig struct {
	ClientID         string         `yaml:"clientId"`
	WorkloadTargetID string         `yaml:"workloadTargetId"`
	Role             string         `yaml:"role"`
	WFMURL           string         `yaml:"wfmUrl"`
	DiscoveryURL     string         `yaml:"discoveryUrl"`
	TrustDomain      string         `yaml:"trustDomain"`
	SVIDCert         string         `yaml:"svidCert"`
	SVIDKey          string         `yaml:"svidKey"`
	InitialTrust     string         `yaml:"initialTrust"`
	StateDir         string         `yaml:"stateDir"`
	RegistryHost     string         `yaml:"registryHost"`
	Settings         ClientSettings `yaml:"settings"`
	FlightctlManaged bool           `yaml:"flightctlManaged"`
	OTLPEndpoint     string         `yaml:"otlpEndpoint"`

	// MIAF provisioning inputs (credential-provisioning §Provisioning Input Contract)
	AcquisitionMode     string    `yaml:"acquisitionMode"`             // installed | enrolled
	EnrollmentURL       string    `yaml:"enrollmentUrl,omitempty"`     // automated PKCS#10 round-trip
	EnrollmentToken     string    `yaml:"enrollmentToken,omitempty"`   // path of the one-time enrollment authorization
	CSRPath             string    `yaml:"csrPath,omitempty"`           // exported PKCS#10 CSR (manual round-trip)
	ImportChain         string    `yaml:"importChain,omitempty"`       // operator-supplied chain to ingest
	TrustBundle         string    `yaml:"trustBundle"`                 // statically supplied Trust Bundle (SPIFFE bundle)
	RenewAfter          time.Time `yaml:"renewAfter,omitempty"`        // operator-requested renewal
	BundleMaxRefreshSec int       `yaml:"bundleMaxRefreshSeconds"`     // operator maximum refresh interval
	BundleStaleSec      int       `yaml:"bundleStaleThresholdSeconds"` // staleness signal threshold
	IDevIDCert          string    `yaml:"idevidCert,omitempty"`        // zero-touch: factory-installed manufacturer credential
	IDevIDKey           string    `yaml:"idevidKey,omitempty"`
}

func otelConfig(export bool, endpoint, device string) string {
	exporters := "  nop: {}\n"
	pipelineExp := "[nop]"
	if export {
		exporters = fmt.Sprintf("  otlphttp/wfm:\n    endpoint: %s\n    tls:\n      insecure: true\n", endpoint)
		pipelineExp = "[otlphttp/wfm]"
	}
	return fmt.Sprintf(`# Managed by the Margo WFM (delivered through flightctl). Exporters are not
# pre-configured: data leaves the device only when the end user enables export.
receivers:
  otlp:
    protocols:
      grpc: {endpoint: 0.0.0.0:4317}
      http: {endpoint: 0.0.0.0:4318}
  hostmetrics:
    collection_interval: 30s
    root_path: /hostfs
    scrapers: {cpu: {}, memory: {}, load: {}, filesystem: {}, network: {}}
  podman_stats:
    endpoint: unix:///run/podman/podman.sock
    collection_interval: 30s
processors:
  batch: {}
  resource:
    attributes:
      - {key: margo.device.id, value: %q, action: upsert}
exporters:
%sservice:
  pipelines:
    metrics:
      receivers: [otlp, hostmetrics, podman_stats]
      processors: [resource, batch]
      exporters: %s
    logs:
      receivers: [otlp]
      processors: [resource, batch]
      exporters: %s
    traces:
      receivers: [otlp]
      processors: [resource, batch]
      exporters: %s
`, device, exporters, pipelineExp, pipelineExp, pipelineExp)
}

// otelK8sConfig is the configuration of the in-cluster collector on
// Kubernetes devices. Receivers/processors use their default configuration as
// recommended by collecting-workload-observability-data §Kubernetes; the
// kubelet endpoint is the node the collector runs on.
func otelK8sConfig(export bool, endpoint, device string) string {
	exporters := "  nop: {}\n"
	pipelineExp := "[nop]"
	if export {
		exporters = fmt.Sprintf("  otlphttp/wfm:\n    endpoint: %s\n    tls:\n      insecure: true\n", endpoint)
		pipelineExp = "[otlphttp/wfm]"
	}
	return fmt.Sprintf(`# Managed by the Margo WFM (delivered through flightctl as a Helm application).
# Exporters are not pre-configured: data leaves the device only on opt-in.
receivers:
  otlp:
    protocols:
      grpc: {endpoint: 0.0.0.0:4317}
      http: {endpoint: 0.0.0.0:4318}
  k8s_cluster: {}
  k8s_events: {}
  kubeletstats:
    auth_type: serviceAccount
    endpoint: https://${env:K8S_NODE_IP}:10250
    insecure_skip_verify: true
processors:
  k8sattributes: {}
  batch: {}
  resource:
    attributes:
      - {key: margo.device.id, value: %q, action: upsert}
exporters:
%sservice:
  pipelines:
    metrics:
      receivers: [otlp, k8s_cluster, kubeletstats]
      processors: [k8sattributes, resource, batch]
      exporters: %s
    logs:
      receivers: [otlp, k8s_events]
      processors: [k8sattributes, resource, batch]
      exporters: %s
    traces:
      receivers: [otlp]
      processors: [k8sattributes, resource, batch]
      exporters: %s
`, device, exporters, pipelineExp, pipelineExp, pipelineExp)
}

// pinned returns host/repo:tag@digest for an image in the demo registry so that
// a newly pushed platform image changes the device spec (and is rolled out).
func (g *Gateway) pinned(ref string) string {
	host, rest, ok := strings.Cut(ref, "/")
	if !ok || host != g.Cfg.RegistryHost {
		return ref
	}
	repo, tag, ok := strings.Cut(rest, ":")
	if !ok {
		return ref
	}
	if d, err := g.Registry.ResolveDigest(repo, tag); err == nil && d != "" {
		return ref + "@" + d
	}
	return ref
}

// platformSpec is the device-owner platform that flightctl delivers to a
// device in flightctl mode: the OpenTelemetry collector(s) and the OTLP
// connection settings for workloads. There is no Margo WFM client on the
// device: the gateway plays that role (adapter.go).
func (g *Gateway) platformSpec(cl *ClientRecord, kube bool) (map[string]interface{}, []map[string]interface{}, error) {
	otelCfg := otelConfig(cl.ObservabilityExport, g.Cfg.CentralOTLP, cl.ClientID)
	otelRev := sha256.Sum256([]byte(otelCfg))
	files := []map[string]interface{}{
		{"path": "/etc/margo/otel-collector.yaml", "content": otelCfg, "mode": 0o644},
		// Device owner injects the OTEL connection variables into every container
		{"path": "/etc/containers/containers.conf.d/50-margo-otel.conf", "mode": 0o644, "content": "[containers]\nenv = [\n" +
			"  \"HTTP_OTEL_EXPORTER_OTLP_ENDPOINT=http://host.containers.internal:4318\",\n" +
			"  \"GRPC_OTEL_EXPORTER_OTLP_ENDPOINT=http://host.containers.internal:4317\",\n" +
			"  \"OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf\",\n]\n"},
	}
	config := map[string]interface{}{"name": "margo-platform", "inline": files}
	otelCompose := fmt.Sprintf(`services:
  otel-collector:
    image: %s
    network_mode: host
    user: "0"
    privileged: true
    restart: always
    security_opt: ["label=disable"]
    command: ["--config=/etc/margo/otel-collector.yaml"]
    environment:
      MARGO_CONFIG_REVISION: "%s"
    volumes:
      - /etc/margo/otel-collector.yaml:/etc/margo/otel-collector.yaml:ro
      - /run/podman/podman.sock:/run/podman/podman.sock
      - /:/hostfs:ro
`, g.pinned(g.Cfg.OtelImage), hex.EncodeToString(otelRev[:8]))
	apps := []map[string]interface{}{
		{"name": "margo-otel-collector", "appType": "compose", "inline": []map[string]interface{}{{"path": "podman-compose.yaml", "content": otelCompose}}},
	}
	if kube {
		kc := otelK8sConfig(cl.ObservabilityExport, g.Cfg.CentralOTLP, cl.ClientID)
		krev := sha256.Sum256([]byte(kc))
		apps = append(apps, map[string]interface{}{"name": "margo-otel-k8s", "appType": "helm", "image": g.Cfg.OtelK8sChart,
			"namespace": "margo-observability", "values": map[string]interface{}{
				"image": g.pinned(g.Cfg.OtelImage), "config": kc, "revision": hex.EncodeToString(krev[:8]), "deviceId": cl.ClientID}})
	}
	return config, apps, nil
}

var lastSpecHash sync.Map

// SyncClient reconciles the flightctl device spec of a client.
func (g *Gateway) SyncClient(clientID string) error {
	if g.Fctl == nil {
		return nil // standalone: the WFM clients install workloads themselves
	}
	g.Store.Lock()
	cl := g.Store.S.Clients[clientID]
	if cl == nil || cl.FlightctlDevice == "" || cl.Status != "active" {
		// retired: stop managing the device (its workloads keep running)
		g.Store.Unlock()
		return nil
	}
	clCopy := *cl
	kube := cl.Labels["margo.org/k8s"] == "true"
	var deps []*DeploymentRecord
	for _, d := range g.Store.S.Deployments {
		if d.ClientID == clientID && d.Phase == "active" {
			deps = append(deps, d)
		}
	}
	sort.Slice(deps, func(i, j int) bool { return deps[i].CreatedAt.Before(deps[j].CreatedAt) })
	config, apps, err := g.platformSpec(cl, kube)
	_ = g.Store.SaveLocked()
	g.Store.Unlock()
	if err != nil {
		return err
	}
	type res struct {
		id       string
		apps     []string
		err      error
		mode     string
		appsSpec []map[string]interface{}
		files    []map[string]interface{}
	}
	var results []res
	for _, d := range deps {
		if strings.Contains(d.WorkloadTargetID, "/") {
			// see-thru gateway children need a Margo WFM client on the gateway device
			results = append(results, res{id: d.ID, mode: "flightctl", err: fmt.Errorf("child workload targets need a see-thru gateway WFM client (standalone mode)")})
			continue
		}
		if d.Placement != nil && !d.Placement.Eligible {
			// forced past the WFM's placement check: the adapter (acting as the
			// device's WFM client) evaluates the constraints and withholds it
			results = append(results, res{id: d.ID, mode: "flightctl", err: fmt.Errorf("withheld: the placement constraints are not satisfied by %s", d.WorkloadTargetID)})
			continue
		}
		wa, wf, err := g.workloadApps(d)
		r := res{id: d.ID, err: err, mode: "flightctl", appsSpec: wa, files: wf}
		for _, a := range wa {
			r.apps = append(r.apps, a["name"].(string))
		}
		results = append(results, r)
	}
	build := func(exclude map[string]bool) map[string]interface{} {
		as := append([]map[string]interface{}{}, apps...)
		var fs []map[string]interface{}
		for _, r := range results {
			if r.err != nil || exclude[r.id] {
				continue
			}
			as = append(as, r.appsSpec...)
			fs = append(fs, r.files...)
		}
		cfgs := []interface{}{config}
		if len(fs) > 0 {
			cfgs = append(cfgs, map[string]interface{}{"name": "margo-components", "inline": fs})
		}
		return map[string]interface{}{"config": cfgs, "applications": as}
	}
	push := func(spec map[string]interface{}) error {
		sj, _ := json.Marshal(spec)
		h := sha256.Sum256(sj)
		hs := hex.EncodeToString(h[:])
		if prev, ok := lastSpecHash.Load(clCopy.FlightctlDevice); ok && prev.(string) == hs {
			return nil
		}
		if err := g.Fctl.ReplaceDeviceSpec(clCopy.FlightctlDevice, spec); err != nil {
			return err
		}
		lastSpecHash.Store(clCopy.FlightctlDevice, hs)
		n, _ := spec["applications"].([]map[string]interface{})
		g.Events.Add(Event{Channel: "gateway", Client: clientID, Summary: fmt.Sprintf("flightctl device %s spec updated (%d applications)", clCopy.FlightctlDevice, len(n))})
		return nil
	}
	exclude := map[string]bool{}
	pushErr := push(build(exclude))
	var fe *FctlError
	if errors.As(pushErr, &fe) && fe.Status == 400 {
		// isolate the deployment(s) flightctl rejects so the others still converge
		exclude = map[string]bool{}
		for _, r := range results {
			if r.err != nil || r.mode != "flightctl" {
				continue
			}
			exclude[r.id] = true
		}
		for i := range results {
			r := &results[i]
			if !exclude[r.id] {
				continue
			}
			delete(exclude, r.id)
			if err := push(build(exclude)); err != nil {
				exclude[r.id] = true
				r.err = fmt.Errorf("rejected by flightctl: %w", err)
			}
		}
		pushErr = push(build(exclude))
	}
	g.Store.Lock()
	for _, r := range results {
		d := g.Store.S.Deployments[r.id]
		if d == nil {
			continue
		}
		prevMV, prevDigest := d.Southbound.ManifestVersion, d.Southbound.Digest
		d.Southbound = SouthboundState{Mode: r.mode, Device: clCopy.FlightctlDevice, Apps: r.apps, SyncedAt: time.Now(),
			ManifestVersion: prevMV, Digest: prevDigest}
		switch {
		case r.err != nil:
			d.Southbound.Error = r.err.Error()
		case pushErr != nil && r.mode == "flightctl" && !exclude[r.id]:
			d.Southbound.Error = pushErr.Error()
		default:
			d.Southbound.Synced = true
		}
		if d.Southbound.Digest != d.Digest {
			// this revision was evaluated (and, unless withheld, handed to
			// flightctl) under the current manifestVersion: the adopted version
			d.Southbound.Digest = d.Digest
			if c := g.Store.S.Clients[clientID]; c != nil {
				d.Southbound.ManifestVersion = c.ManifestVersion
			}
		}
	}
	_ = g.Store.SaveLocked()
	g.Store.Unlock()
	return pushErr
}

func (g *Gateway) syncLoop() {
	t := time.NewTicker(30 * time.Second)
	for {
		select {
		case id := <-g.syncCh:
			if err := g.SyncClient(id); err != nil {
				g.Events.Add(Event{Channel: "gateway", Client: id, Summary: "south-bound sync failed: " + err.Error()})
			}
		case <-t.C:
			g.Store.RLock()
			ids := make([]string, 0)
			for id := range g.Store.S.Clients {
				ids = append(ids, id)
			}
			g.Store.RUnlock()
			for _, id := range ids {
				_ = g.SyncClient(id)
			}
		}
	}
}
