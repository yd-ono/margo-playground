package client

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/margo-demo/margo/internal/gateway"
	"github.com/margo-demo/margo/pkg/margo"
	"github.com/margo-demo/margo/pkg/oci"
)

const podmanSock = "/run/podman/podman.sock"

// PlacementErrorCode is reported when device-side placement evaluation fails.
const PlacementErrorCode = "PLACEMENT_CONSTRAINTS_NOT_SATISFIED"

// Runtime observes (and for see-thru gateway children, applies) workloads.
type Runtime struct {
	c      *Client
	podman *http.Client
	mu     sync.Mutex
	busy   map[string]bool
	errs   map[string]map[string]*margo.StatusError // install errors (standalone)
}

func NewRuntime(c *Client) *Runtime {
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", podmanSock)
	}}
	return &Runtime{c: c, podman: &http.Client{Transport: tr, Timeout: 15 * time.Second}, busy: map[string]bool{},
		errs: map[string]map[string]*margo.StatusError{}}
}

func (r *Runtime) PodmanAvailable() bool {
	resp, err := r.podman.Get("http://d/v4.0.0/libpod/_ping")
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == 200
}

type pContainer struct {
	Names    []string          `json:"Names"`
	State    string            `json:"State"`
	Status   string            `json:"Status"`
	ExitCode int               `json:"ExitCode"`
	Exited   bool              `json:"Exited"`
	Labels   map[string]string `json:"Labels"`
}

func (r *Runtime) containers(project string) ([]pContainer, error) {
	f, _ := json.Marshal(map[string][]string{"label": {"com.docker.compose.project=" + project}})
	resp, err := r.podman.Get("http://d/v4.0.0/libpod/containers/json?all=true&filters=" + url.QueryEscape(string(f)))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out []pContainer
	err = json.NewDecoder(resp.Body).Decode(&out)
	return out, err
}

// sanitize/flightctlProject reproduce the agent's compose project naming
// (SanitizePodmanLabel(name) + "-" + first 6 digits of crc32).
func sanitize(name string) string {
	var b strings.Builder
	for i := 0; i < len(name); i++ {
		ch := name[i]
		switch {
		case (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == '_':
			b.WriteByte(ch)
		case ch >= 'A' && ch <= 'Z':
			b.WriteByte(ch + 32)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

func flightctlProject(appName string) string {
	id := sanitize(appName)
	suffix := fmt.Sprintf("%06d", crc32.ChecksumIEEE([]byte(id)))
	if len(id) > 63-7 {
		id = id[:63-7]
	}
	return id + "-" + suffix[:6]
}

func childProject(child, depID, comp string) string {
	return sanitize(fmt.Sprintf("child-%s-%s-%s", child, depID[:8], comp))
}

var reTimeout = regexp.MustCompile(`^(\d+)m(\d+)s$`)

func timeoutOf(p margo.ComponentProperties) time.Duration {
	if m := reTimeout.FindStringSubmatch(p.Timeout); m != nil {
		var mi, s int
		fmt.Sscan(m[1], &mi)
		fmt.Sscan(m[2], &s)
		return time.Duration(mi)*time.Minute + time.Duration(s)*time.Second
	}
	return 10 * time.Minute
}

func isDelegated(st *DepState) bool { return strings.Contains(st.Doc.Metadata.WorkloadTargetID, "/") }

// componentState derives the Margo state of a compose component from containers.
func componentState(cs []pContainer, removing bool, since time.Duration, timeout time.Duration) (string, *margo.StatusError) {
	if removing {
		if len(cs) == 0 {
			return margo.StateRemoved, nil
		}
		return margo.StateRemoving, nil
	}
	if len(cs) == 0 {
		if since > timeout {
			return margo.StateFailed, &margo.StatusError{Code: "TIMEOUT", Message: fmt.Sprintf("component not running after %s", timeout)}
		}
		if since < 3*time.Second {
			return margo.StatePending, nil
		}
		return margo.StateInstalling, nil
	}
	running := 0
	for _, c := range cs {
		switch {
		case c.State == "exited" && c.ExitCode != 0:
			return margo.StateFailed, &margo.StatusError{Code: "CONTAINER_EXITED", Message: fmt.Sprintf("%s exited with code %d", strings.Join(c.Names, ","), c.ExitCode)}
		case strings.Contains(c.Status, "unhealthy"):
			return margo.StateFailed, &margo.StatusError{Code: "UNHEALTHY", Message: strings.Join(c.Names, ",") + " is unhealthy"}
		case c.State == "running" && !strings.Contains(c.Status, "starting"):
			running++
		}
	}
	if running == len(cs) {
		return margo.StateInstalled, nil
	}
	if since > timeout {
		return margo.StateFailed, &margo.StatusError{Code: "TIMEOUT", Message: "containers did not reach running state"}
	}
	return margo.StateInstalling, nil
}

type kPods struct {
	Items []struct {
		Metadata struct {
			Name   string            `json:"name"`
			Labels map[string]string `json:"labels"`
		} `json:"metadata"`
		Status struct {
			Phase             string `json:"phase"`
			ContainerStatuses []struct {
				Ready bool `json:"ready"`
				State struct {
					Waiting *struct {
						Reason  string `json:"reason"`
						Message string `json:"message"`
					} `json:"waiting"`
				} `json:"state"`
			} `json:"containerStatuses"`
		} `json:"status"`
	} `json:"items"`
}

func helmState(ns string, removing bool, since, timeout time.Duration) (string, *margo.StatusError) {
	out, err := exec.Command("kubectl", "get", "pods", "-n", ns, "-o", "json", "--request-timeout=5s").Output()
	if err != nil {
		if removing {
			return margo.StateRemoved, nil
		}
		return margo.StateInstalling, nil
	}
	var p kPods
	_ = json.Unmarshal(out, &p)
	if removing {
		if len(p.Items) == 0 {
			return margo.StateRemoved, nil
		}
		return margo.StateRemoving, nil
	}
	if len(p.Items) == 0 {
		if since > timeout {
			return margo.StateFailed, &margo.StatusError{Code: "TIMEOUT", Message: "no pods created"}
		}
		return margo.StateInstalling, nil
	}
	ready := 0
	for _, it := range p.Items {
		ok := it.Status.Phase == "Running" || it.Status.Phase == "Succeeded"
		for _, cs := range it.Status.ContainerStatuses {
			if cs.State.Waiting != nil && (cs.State.Waiting.Reason == "CrashLoopBackOff" || cs.State.Waiting.Reason == "ImagePullBackOff" || cs.State.Waiting.Reason == "ErrImagePull") {
				return margo.StateFailed, &margo.StatusError{Code: cs.State.Waiting.Reason, Message: it.Metadata.Name + ": " + cs.State.Waiting.Message}
			}
			if !cs.Ready {
				ok = false
			}
		}
		if ok {
			ready++
		}
	}
	if ready == len(p.Items) {
		return margo.StateInstalled, nil
	}
	return margo.StateInstalling, nil
}

// Observe builds the DeploymentStatusManifest of one deployment.
func (r *Runtime) Observe(st *DepState) margo.DeploymentStatusManifest {
	doc := st.Doc
	s := margo.DeploymentStatusManifest{DeploymentID: st.ID, AdoptedManifestVersion: st.AdoptedVersion}
	if isDelegated(st) {
		// on behalf of a child: the child's full hierarchy
		s.WorkloadTargetID = doc.Metadata.WorkloadTargetID
		if st.TargetDevice != "" {
			s.WorkloadTargetID = st.TargetDevice // autonomous placement outcome
		} else if strings.HasSuffix(s.WorkloadTargetID, "/*") {
			// "gw/*" with no child selected (yet, or the gateway failed to select
			// one): nothing hosts the deployment but the gateway reporting it
			s.WorkloadTargetID = r.c.cfg.WorkloadTargetID
		}
	} else {
		s.WorkloadTargetID = r.c.cfg.WorkloadTargetID
	}
	since := time.Since(st.AdoptedAt)
	var states []string
	for _, comp := range doc.Spec.DeploymentProfile.Components {
		var state string
		var cerr *margo.StatusError
		switch {
		case st.ChildError != nil:
			state = margo.StateFailed
			if st.Removing {
				state = margo.StateRemoved
			}
		case isDelegated(st):
			cs, err := r.containers(childProject(st.TargetDevice[strings.LastIndex(st.TargetDevice, "/")+1:], st.ID, comp.Name))
			if err != nil {
				state = margo.StatePending
			} else {
				state, cerr = componentState(cs, st.Removing, since, timeoutOf(comp.Properties))
			}
		case !st.Removing && r.getErr(st.ID, comp.Name) != nil:
			state, cerr = margo.StateFailed, r.getErr(st.ID, comp.Name)
		case doc.Spec.DeploymentProfile.Key == margo.DeploymentKeyHelm:
			state, cerr = helmState(gateway.HelmNamespace(st.ID), st.Removing, since, timeoutOf(comp.Properties))
		default:
			cs, err := r.containers(r.hostProject(st.ID, comp.Name))
			if err != nil {
				state = margo.StatePending
			} else {
				state, cerr = componentState(cs, st.Removing, since, timeoutOf(comp.Properties))
			}
		}
		if cerr != nil {
			cerr.Source = comp.Name // component errors: source = component name
		}
		s.Components = append(s.Components, margo.ComponentStatus{Name: comp.Name, State: state, Error: cerr})
		states = append(states, state)
	}
	s.Status.State = margo.AggregateState(states)
	if st.ChildError != nil {
		s.Status.Error = st.ChildError // gateway-generated: source = gateway id
	} else {
		for _, cs := range s.Components {
			if cs.Error != nil {
				s.Status.Error = &margo.StatusError{Code: cs.Error.Code, Source: doc.Metadata.Name, Message: cs.Name + ": " + cs.Error.Message}
				break
			}
		}
	}
	return s
}

// ---------------------------------------------------------------------------
// See-thru gateway: deploy workloads to child targets
// ---------------------------------------------------------------------------

// Adopt is called when a new revision of a deployment is taken up.
func (r *Runtime) Adopt(st *DepState) {
	st.ChildError = nil
	if !isDelegated(st) {
		// The device evaluates the placement constraints before deploying.
		prof := st.Doc.Spec.DeploymentProfile
		res := margo.EvaluatePlacement(r.c.hostCharacteristics(), prof.Key, prof.PlacementConstraints)
		if !res.Eligible {
			st.ChildError = &margo.StatusError{Code: PlacementErrorCode, Source: st.Doc.Metadata.Name, Message: "placement constraints not satisfied on this device: " + res.Summary}
			r.c.logf("deployment %s rejected by device-side placement evaluation: %s", st.ID[:8], res.Summary)
			return
		}
		if r.c.standalone() {
			// no fleet manager: this client installs the workload itself
			recreate := !st.Applied
			st.Applied = true
			go r.applyHost(st, recreate)
		}
		return // flightctl mode: the flightctl agent applies the workload on this device
	}
	if r.c.cfg.Role != "gateway" {
		st.ChildError = &margo.StatusError{Code: margo.ErrCodeUnknownChild, Source: r.c.cfg.WorkloadTargetID, Message: "Unknown child Workload Target ID"}
		return
	}
	want := st.Doc.Metadata.WorkloadTargetID
	parent := want[:strings.LastIndex(want, "/")]
	childID := want[strings.LastIndex(want, "/")+1:]
	if parent != r.c.cfg.WorkloadTargetID {
		st.ChildError = &margo.StatusError{Code: margo.ErrCodeUnknownChild, Source: r.c.cfg.WorkloadTargetID, Message: "Unknown child Workload Target ID"}
		return
	}
	var child *ChildTarget
	if childID == "*" {
		// autonomous placement: the gateway selects an eligible, reachable child
		for i := range r.c.cfg.Settings.Children {
			ch := &r.c.cfg.Settings.Children[i]
			res := margo.EvaluatePlacement(childCharacteristics(*ch), st.Doc.Spec.DeploymentProfile.Key, st.Doc.Spec.DeploymentProfile.PlacementConstraints)
			if res.Eligible && ch.Reachable {
				child = ch
				break
			}
		}
		if child == nil {
			st.ChildError = &margo.StatusError{Code: "NO_ELIGIBLE_CHILD", Source: r.c.cfg.WorkloadTargetID, Message: "no reachable child workload target satisfies the placement constraints"}
			return
		}
		r.c.logf("autonomous placement for %s selected child %s", st.ID[:8], child.ID)
	} else {
		for i := range r.c.cfg.Settings.Children {
			if r.c.cfg.Settings.Children[i].ID == childID {
				child = &r.c.cfg.Settings.Children[i]
			}
		}
		if child == nil {
			st.ChildError = &margo.StatusError{Code: margo.ErrCodeUnknownChild, Source: r.c.cfg.WorkloadTargetID, Message: "Unknown child Workload Target ID"}
			return
		}
		if !child.Reachable {
			st.ChildError = &margo.StatusError{Code: margo.ErrCodeChildUnreachable, Source: r.c.cfg.WorkloadTargetID, Message: "Child Workload Target unreachable"}
			return
		}
	}
	st.TargetDevice = r.c.cfg.WorkloadTargetID + "/" + child.ID
	if st.Doc.Spec.DeploymentProfile.Key != margo.DeploymentKeyCompose {
		st.ChildError = &margo.StatusError{Code: "UNSUPPORTED_TECHNOLOGY", Source: r.c.cfg.WorkloadTargetID, Message: "child targets support compose only"}
		return
	}
	go r.applyChild(st, child.ID)
}

func (r *Runtime) registry(host string) *oci.Client {
	pool, _ := x509.SystemCertPool()
	if pool == nil {
		pool = x509.NewCertPool()
	}
	if b, err := os.ReadFile(r.c.cfg.InitialTrust); err == nil {
		pool.AppendCertsFromPEM(b)
	}
	return oci.NewClient(host, pool)
}

func (r *Runtime) compose(dir, project string, args ...string) ([]byte, error) {
	cmd := exec.Command("podman-compose", append([]string{"-p", project}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CONTAINER_HOST=unix://"+podmanSock)
	return cmd.CombinedOutput()
}

func (r *Runtime) applyChild(st *DepState, child string) {
	r.mu.Lock()
	if r.busy[st.ID] {
		r.mu.Unlock()
		return
	}
	r.busy[st.ID] = true
	r.mu.Unlock()
	defer func() { r.mu.Lock(); delete(r.busy, st.ID); r.mu.Unlock() }()
	for _, comp := range st.Doc.Spec.DeploymentProfile.Components {
		host, repo, err := oci.ParseRef(comp.Properties.Repository)
		if err != nil {
			continue
		}
		reg := r.registry(host)
		m, _, _, err := reg.GetManifest(repo, comp.Properties.Revision)
		if err != nil || len(m.Layers) != 1 || m.ArtifactType != margo.ArtifactTypeCompose {
			r.c.logf("child %s: cannot pull component %s: %v", child, comp.Name, err)
			continue
		}
		blob, err := reg.GetBlob(repo, m.Layers[0].Digest) // OCI digest verified before extraction
		if err != nil {
			continue
		}
		ca, err := gateway.ValidateComposeArchive(blob)
		if err != nil {
			r.c.logf("child %s: compose archive rejected: %v", child, err)
			continue
		}
		dir := filepath.Join(r.c.cfg.StateDir, "children", child, st.ID, comp.Name)
		_ = os.RemoveAll(dir)
		for rel, data := range ca.Files {
			p := filepath.Join(dir, rel)
			_ = os.MkdirAll(filepath.Dir(p), 0o755)
			_ = os.WriteFile(p, data, 0o644)
		}
		var env []string
		for _, pv := range st.Doc.Spec.Parameters {
			for _, t := range pv.Targets {
				for _, tc := range t.Components {
					if tc == comp.Name {
						env = append(env, fmt.Sprintf("%s=%v", t.Pointer, pv.Value))
					}
				}
			}
		}
		env = append(env, "MARGO_DEPLOYMENT_ID="+st.ID, "MARGO_CHILD_DEVICE="+st.TargetDevice)
		_ = os.WriteFile(filepath.Join(dir, ".env"), []byte(strings.Join(env, "\n")+"\n"), 0o600)
		out, err := r.compose(dir, childProject(child, st.ID, comp.Name), "up", "-d")
		if err != nil {
			r.c.logf("child %s: compose up failed: %v %s", child, err, string(out))
			continue
		}
		wait := comp.Properties.Wait == nil || *comp.Properties.Wait
		if wait { // wait until running before the next component
			deadline := time.Now().Add(timeoutOf(comp.Properties))
			for time.Now().Before(deadline) {
				cs, _ := r.containers(childProject(child, st.ID, comp.Name))
				s, _ := componentState(cs, false, 0, time.Hour)
				if s == margo.StateInstalled || s == margo.StateFailed {
					break
				}
				time.Sleep(2 * time.Second)
			}
		}
	}
	st.Applied = true
	r.c.logf("child %s: deployment %s applied", child, st.ID[:8])
}

// Remove is called when a deployment disappears from the manifest.
func (r *Runtime) Remove(st *DepState) {
	if !isDelegated(st) {
		if r.c.standalone() && st.ChildError == nil {
			go r.removeHost(st)
		}
		return // flightctl mode: the flightctl agent removes workloads on this device
	}
	if st.TargetDevice == "" {
		return
	}
	child := st.TargetDevice[strings.LastIndex(st.TargetDevice, "/")+1:]
	go func() {
		for _, comp := range st.Doc.Spec.DeploymentProfile.Components {
			dir := filepath.Join(r.c.cfg.StateDir, "children", child, st.ID, comp.Name)
			_, _ = r.compose(dir, childProject(child, st.ID, comp.Name), "down")
			_ = os.RemoveAll(dir)
		}
	}()
}
