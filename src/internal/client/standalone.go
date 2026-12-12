package client

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/margo-demo/margo/internal/gateway"
	"github.com/margo-demo/margo/pkg/margo"
	"github.com/margo-demo/margo/pkg/oci"
)

// Standalone mode (flightctlManaged: false): no fleet manager on the device.
// The WFM client installs the workloads of its ApplicationDeployments itself
// (Compose through podman, Helm through helm) and takes the device settings the
// end user manages in the WFM from the WFM's vendor extension endpoint.

func (c *Client) standalone() bool { return !c.cfg.FlightctlManaged }

// ExtConfig mirrors gateway.ClientConfigExt.
type ExtConfig struct {
	Settings        json.RawMessage `json:"settings"`
	AcquisitionMode string          `json:"acquisitionMode"`
	Role            string          `json:"role,omitempty"`
	RenewAfter      time.Time       `json:"renewAfter"`
	SVIDChain       string          `json:"svidChain"`
	Observability   struct {
		Export          bool   `json:"export"`
		CollectorConfig string `json:"collectorConfig"`
		Kubernetes      *struct {
			Chart     string                 `json:"chart"`
			Namespace string                 `json:"namespace"`
			Values    map[string]interface{} `json:"values"`
		} `json:"kubernetes"`
	} `json:"observability"`
}

const extPath = "/api/v1/" + gateway.ExtensionKey + "/client-config"

// syncExt fetches the client-config extension document (ETag / 304).
func (c *Client) syncExt() error {
	hdr := map[string]string{"Accept": "application/json"}
	if c.state.ExtETag != "" {
		hdr["If-None-Match"] = c.state.ExtETag
	}
	resp, body, err := c.call("GET", extPath, nil, hdr)
	if err != nil {
		return err
	}
	if resp.StatusCode == 304 {
		return nil
	}
	var ext ExtConfig
	if err := json.Unmarshal(body, &ext); err != nil {
		return err
	}
	c.state.Ext = &ext
	c.state.ExtETag = resp.Header.Get("ETag")
	c.saveState()
	c.logf("device settings received from the WFM (client-config extension)")
	c.applyExt()
	return nil
}

// applyExt overlays the WFM-managed settings on the provisioned configuration.
func (c *Client) applyExt() {
	ext := c.state.Ext
	if ext == nil || !c.standalone() {
		return
	}
	var s Settings
	if len(ext.Settings) > 0 && json.Unmarshal(ext.Settings, &s) == nil {
		if s.PollingIntervalSeconds <= 0 {
			s.PollingIntervalSeconds = 15
		}
		c.cfg.Settings = s
	}
	if ext.AcquisitionMode != "" {
		c.cfg.AcquisitionMode = ext.AcquisitionMode
	}
	if ext.Role != "" { // zero-touch devices learn their role from the WFM
		c.cfg.Role = ext.Role
	}
	c.cfg.RenewAfter = ext.RenewAfter
	if ext.SVIDChain != "" && c.cfg.ImportChain != "" {
		cur, _ := os.ReadFile(c.cfg.ImportChain)
		if !bytes.Equal(bytes.TrimSpace(cur), bytes.TrimSpace([]byte(ext.SVIDChain))) {
			_ = os.MkdirAll(filepath.Dir(c.cfg.ImportChain), 0o755)
			_ = os.WriteFile(c.cfg.ImportChain, []byte(ext.SVIDChain), 0o644)
		}
	}
}

// applyPlatform keeps the device owner's observability services in line with
// the end user's export decision (collector config + in-cluster chart).
func (c *Client) applyPlatform() {
	ext := c.state.Ext
	if ext == nil || !c.standalone() {
		return
	}
	if cfg := ext.Observability.CollectorConfig; cfg != "" {
		p := filepath.Join(c.cfg.StateDir, "otel", "otel-collector.yaml")
		cur, _ := os.ReadFile(p)
		if string(cur) != cfg {
			_ = os.MkdirAll(filepath.Dir(p), 0o755)
			if err := os.WriteFile(p, []byte(cfg), 0o644); err == nil {
				if err := c.rt.restartContainer("margo-otel-collector"); err != nil {
					c.logf("collector configuration updated; restart failed: %v", err)
				} else {
					c.logf("collector configuration updated (export=%v); collector restarted", ext.Observability.Export)
				}
			}
		}
	}
	if k := ext.Observability.Kubernetes; k != nil && os.Getenv("KUBECONFIG") != "" {
		rev := fmt.Sprint(k.Values["revision"]) + "|" + k.Chart
		if rev == c.state.OtelK8sRevision {
			return
		}
		ref, version := splitChartRef(k.Chart)
		vals, _ := json.Marshal(k.Values)
		vf := filepath.Join(c.cfg.StateDir, "otel", "k8s-values.json")
		_ = os.WriteFile(vf, vals, 0o600)
		out, err := c.rt.helm("upgrade", "--install", "margo-otel-k8s", "oci://"+ref, "--version", version,
			"-n", k.Namespace, "--create-namespace", "-f", vf)
		if err != nil {
			c.logf("in-cluster collector chart: %v %s", err, lastLines(out, 3))
			return
		}
		c.state.OtelK8sRevision = rev
		c.saveState()
		c.logf("in-cluster collector chart applied (%s)", k.Chart)
	}
}

func splitChartRef(ref string) (string, string) {
	i := strings.LastIndex(ref, ":")
	if i < 0 || strings.Contains(ref[i:], "/") {
		return ref, ""
	}
	return ref[:i], ref[i+1:]
}

func lastLines(b []byte, n int) string {
	ls := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(ls) > n {
		ls = ls[len(ls)-n:]
	}
	return strings.Join(ls, " | ")
}

// hostExtension is reported in the device's own profile (vendor extension):
// information about the host for the WFM's UI (not used for placement).
func (c *Client) hostExtension() map[string]interface{} {
	h := map[string]interface{}{"architecture": arch(), "agent": "margo-wfm-client", "mode": "standalone"}
	if c.cfg.FlightctlManaged {
		h["mode"] = "flightctl"
	}
	for _, p := range []string{"/run/host/os-release", "/etc/os-release"} {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		kv := map[string]string{}
		for _, l := range strings.Split(string(b), "\n") {
			if k, v, ok := strings.Cut(l, "="); ok {
				kv[k] = strings.Trim(v, `"`)
			}
		}
		h["distroName"], h["distroVersion"], h["operatingSystem"] = kv["NAME"], kv["VERSION_ID"], kv["PRETTY_NAME"]
		break
	}
	if hn, err := os.Hostname(); err == nil {
		h["hostname"] = hn
	}
	if b, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		h["kernel"] = strings.TrimSpace(string(b))
	}
	h["cpus"] = runtime.NumCPU()
	if u, err := url.Parse(c.cfg.WFMURL); err == nil {
		if conn, err := net.DialTimeout("udp", net.JoinHostPort(u.Hostname(), "443"), time.Second); err == nil {
			h["address"] = conn.LocalAddr().(*net.UDPAddr).IP.String()
			conn.Close()
		}
	}
	return h
}

// ---------------------------------------------------------------------------
// Installing workloads on this device
// ---------------------------------------------------------------------------

// hostProject is the Compose project of one component on this device.
func (r *Runtime) hostProject(depID, comp string) string {
	name := gateway.AppName(depID, comp)
	if r.c.cfg.FlightctlManaged {
		return flightctlProject(name)
	}
	return sanitize(name)
}

func (r *Runtime) setErr(id, comp string, e *margo.StatusError) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.errs[id] == nil {
		r.errs[id] = map[string]*margo.StatusError{}
	}
	if e == nil {
		delete(r.errs[id], comp)
	} else {
		r.errs[id][comp] = e
	}
}

func (r *Runtime) getErr(id, comp string) *margo.StatusError {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.errs[id][comp]
}

func (r *Runtime) helm(args ...string) ([]byte, error) {
	args = append(args, "--ca-file", r.c.cfg.InitialTrust)
	cmd := exec.Command("helm", args...)
	return cmd.CombinedOutput()
}

func (r *Runtime) restartContainer(name string) error {
	resp, err := r.podman.Post("http://d/v4.0.0/libpod/containers/"+name+"/restart", "application/json", nil)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("podman: HTTP %d", resp.StatusCode)
	}
	return nil
}

// fetchCompose pulls and validates one Compose archive component.
func (r *Runtime) fetchCompose(comp margo.Component) (*gateway.ComposeArchive, error) {
	host, repo, err := oci.ParseRef(comp.Properties.Repository)
	if err != nil {
		return nil, err
	}
	reg := r.registry(host)
	m, _, _, err := reg.GetManifest(repo, comp.Properties.Revision)
	if err != nil {
		return nil, err
	}
	if len(m.Layers) != 1 || m.ArtifactType != margo.ArtifactTypeCompose {
		return nil, errors.New("not a Compose archive component")
	}
	blob, err := reg.GetBlob(repo, m.Layers[0].Digest) // OCI digest verified before extraction
	if err != nil {
		return nil, err
	}
	return gateway.ValidateComposeArchive(blob)
}

func paramsFor(doc *margo.ApplicationDeployment, comp string) []struct {
	Pointer string
	Value   interface{}
} {
	var out []struct {
		Pointer string
		Value   interface{}
	}
	for _, pv := range doc.Spec.Parameters {
		for _, t := range pv.Targets {
			for _, tc := range t.Components {
				if tc == comp {
					out = append(out, struct {
						Pointer string
						Value   interface{}
					}{t.Pointer, pv.Value})
				}
			}
		}
	}
	return out
}

func setPath(m map[string]interface{}, dotted string, v interface{}) {
	parts := strings.Split(dotted, ".")
	for _, p := range parts[:len(parts)-1] {
		next, ok := m[p].(map[string]interface{})
		if !ok {
			next = map[string]interface{}{}
			m[p] = next
		}
		m = next
	}
	m[parts[len(parts)-1]] = v
}

// applyHost installs (or updates) a deployment on this device, component by
// component in the declared order, honouring wait / timeout.
func (r *Runtime) applyHost(st *DepState, recreate bool) {
	r.mu.Lock()
	if r.busy[st.ID] {
		r.mu.Unlock()
		return
	}
	r.busy[st.ID] = true
	r.mu.Unlock()
	defer func() { r.mu.Lock(); delete(r.busy, st.ID); r.mu.Unlock() }()
	doc := st.Doc
	key := doc.Spec.DeploymentProfile.Key
	for _, comp := range doc.Spec.DeploymentProfile.Components {
		r.setErr(st.ID, comp.Name, nil)
		var err error
		var out []byte
		switch key {
		case margo.DeploymentKeyCompose:
			out, err = r.applyComposeComponent(st, comp, recreate)
		case margo.DeploymentKeyHelm:
			out, err = r.applyHelmComponent(st, comp)
		default:
			err = fmt.Errorf("deployment technology %s is not supported on this device", key)
		}
		if err != nil {
			msg := err.Error()
			if len(out) > 0 {
				msg += ": " + lastLines(out, 2)
			}
			r.setErr(st.ID, comp.Name, &margo.StatusError{Code: "INSTALL_FAILED", Message: msg})
			r.c.logf("deployment %s component %s: install failed: %s", st.ID[:8], comp.Name, msg)
			return // later components depend on the order: stop here
		}
		wait := comp.Properties.Wait == nil || *comp.Properties.Wait
		if wait && key == margo.DeploymentKeyCompose {
			deadline := time.Now().Add(timeoutOf(comp.Properties))
			for time.Now().Before(deadline) {
				cs, _ := r.containers(r.hostProject(st.ID, comp.Name))
				s, _ := componentState(cs, false, 0, time.Hour)
				if s == margo.StateInstalled || s == margo.StateFailed {
					break
				}
				time.Sleep(2 * time.Second)
			}
		}
	}
	r.c.logf("deployment %s applied on this device (%s)", st.ID[:8], key)
}

func (r *Runtime) composeDir(id, comp string) string {
	return filepath.Join(r.c.cfg.StateDir, "workloads", id, comp)
}

func (r *Runtime) applyComposeComponent(st *DepState, comp margo.Component, recreate bool) ([]byte, error) {
	ca, err := r.fetchCompose(comp)
	if err != nil {
		return nil, fmt.Errorf("pull component: %w", err)
	}
	dir := r.composeDir(st.ID, comp.Name)
	_ = os.RemoveAll(dir)
	for rel, data := range ca.Files {
		p := filepath.Join(dir, rel)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			return nil, err
		}
	}
	env := []string{"MARGO_DEPLOYMENT_ID=" + st.ID, "MARGO_COMPONENT=" + comp.Name, "MARGO_APPLICATION_ID=" + st.Doc.Spec.ApplicationID}
	for _, p := range paramsFor(st.Doc, comp.Name) {
		env = append(env, fmt.Sprintf("%s=%v", p.Pointer, p.Value))
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(strings.Join(env, "\n")+"\n"), 0o600); err != nil {
		return nil, err
	}
	args := []string{"up", "-d"}
	if recreate {
		args = append(args, "--force-recreate")
	}
	return r.compose(dir, r.hostProject(st.ID, comp.Name), args...)
}

func (r *Runtime) applyHelmComponent(st *DepState, comp margo.Component) ([]byte, error) {
	if os.Getenv("KUBECONFIG") == "" {
		return nil, errors.New("no Kubernetes cluster on this device")
	}
	values := map[string]interface{}{}
	for _, p := range paramsFor(st.Doc, comp.Name) {
		setPath(values, p.Pointer, p.Value)
	}
	vb, _ := json.Marshal(values)
	dir := r.composeDir(st.ID, comp.Name)
	_ = os.MkdirAll(dir, 0o700)
	vf := filepath.Join(dir, "values.json")
	if err := os.WriteFile(vf, vb, 0o600); err != nil {
		return nil, err
	}
	ref := strings.TrimPrefix(comp.Properties.Repository, "oci://")
	args := []string{"upgrade", "--install", gateway.AppName(st.ID, comp.Name), "oci://" + ref, "--version", comp.Properties.Revision,
		"-n", gateway.HelmNamespace(st.ID), "--create-namespace", "-f", vf}
	if comp.Properties.Wait == nil || *comp.Properties.Wait {
		args = append(args, "--wait", "--timeout", timeoutOf(comp.Properties).String())
	}
	return r.helm(args...)
}

// removeHost uninstalls a deployment from this device.
func (r *Runtime) removeHost(st *DepState) {
	doc := st.Doc
	comps := doc.Spec.DeploymentProfile.Components
	for i := len(comps) - 1; i >= 0; i-- { // reverse order
		r.removeComponent(st.ID, doc.Spec.DeploymentProfile.Key, comps[i].Name)
	}
	if doc.Spec.DeploymentProfile.Key == margo.DeploymentKeyHelm {
		_, _ = exec.Command("kubectl", "delete", "namespace", gateway.HelmNamespace(st.ID), "--wait=false").CombinedOutput()
	}
	_ = os.RemoveAll(filepath.Join(r.c.cfg.StateDir, "workloads", st.ID))
	r.c.logf("deployment %s removed from this device", st.ID[:8])
}

func (r *Runtime) removeComponent(id, key, comp string) {
	if key == margo.DeploymentKeyHelm {
		_, _ = r.helmNoCA("uninstall", gateway.AppName(id, comp), "-n", gateway.HelmNamespace(id))
		return
	}
	project := r.hostProject(id, comp)
	dir := r.composeDir(id, comp)
	if _, err := os.Stat(filepath.Join(dir, "compose.yaml")); err == nil {
		_, _ = r.compose(dir, project, "down")
	}
	// whatever is left (e.g. files lost): remove by the compose project label
	out, _ := exec.Command("podman", "ps", "-aq", "--filter", "label=com.docker.compose.project="+project).Output()
	for _, cid := range strings.Fields(string(out)) {
		_ = exec.Command("podman", "rm", "-f", cid).Run()
	}
}

func (r *Runtime) helmNoCA(args ...string) ([]byte, error) {
	return exec.Command("helm", args...).CombinedOutput()
}

// retireComponents removes components that a new revision no longer has.
func (r *Runtime) retireComponents(id string, prev, next *margo.ApplicationDeployment) {
	if prev == nil || next == nil {
		return
	}
	keep := map[string]bool{}
	if prev.Spec.DeploymentProfile.Key == next.Spec.DeploymentProfile.Key {
		for _, c := range next.Spec.DeploymentProfile.Components {
			keep[c.Name] = true
		}
	}
	for _, c := range prev.Spec.DeploymentProfile.Components {
		if !keep[c.Name] {
			r.removeComponent(id, prev.Spec.DeploymentProfile.Key, c.Name)
		}
	}
}
