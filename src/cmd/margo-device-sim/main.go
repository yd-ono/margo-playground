// margo-device-sim simulates a fleet of Margo devices for the plant
// operator's "hundreds of devices across plants" story. Every simulated device
// is a real Margo WFM client on the wire: it onboards zero-touch with its own
// factory IDevID (POST /enroll/v1/svid), authenticates with its X.509-SVID
// (mTLS), reports its Profile, polls its State Manifest (ETag/304, digest
// verification) and reports Deployment Status. It keeps its Trust Bundle fresh
// (spiffe_refresh_hint) and renews its SVID when the operator asks, so a
// rotation of the trust anchor carries the simulated fleet along. It does not
// run containers: installation is simulated (installing → installed after a
// few seconds).
//
// Control API (used by the WFM gateway, http :8099):
//
//	GET    /ca        the simulated manufacturer's CA certificate (PEM)
//	GET    /devices   simulated devices and their state
//	POST   /devices   {"serials": [...], "model": "..."} start devices
//	DELETE /devices   stop and forget every simulated device
package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/margo-demo/margo/pkg/factory"
	"github.com/margo-demo/margo/pkg/margo"
	"github.com/margo-demo/margo/pkg/spiffe"
)

var (
	misURL   = env("MIS_URL", "https://margo-gateway:9443")
	wfmURL   = env("WFM_URL", "https://margo-gateway:8443")
	trust    = env("INITIAL_TRUST", "/pki/margo-infra-ca.crt")
	stateDir = env("STATE_DIR", "/state")
	mfrName  = env("MANUFACTURER", "Kestrel Edge Systems (simulated)")
	poll     = durEnv("POLL_SECONDS", 20)
)

// the Playground's vendor extension endpoint (the gateway's ExtensionKey)
const clientConfigPath = "x-margo-demo-extensions/client-config"

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func durEnv(k string, d int) time.Duration {
	n, err := strconv.Atoi(os.Getenv(k))
	if err != nil || n <= 0 {
		n = d
	}
	return time.Duration(n) * time.Second
}

type depState struct {
	Digest  string `json:"digest"`
	State   string `json:"state"`
	Adopted uint64 `json:"adopted"`
	Comps   []string
	since   time.Time
}

type device struct {
	Serial   string    `json:"serial"`
	Model    string    `json:"model"`
	ClientID string    `json:"clientId,omitempty"`
	Phase    string    `json:"phase"` // waiting-for-claim | onboarded | error
	Error    string    `json:"error,omitempty"`
	Manifest uint64    `json:"manifestVersion"`
	Deps     int       `json:"deployments"`
	LastPoll time.Time `json:"lastPoll"`

	dir    string
	mu     sync.Mutex
	cancel context.CancelFunc
	etag   string
	deps   map[string]*depState
	anch   []*x509.Certificate
	hc     *http.Client

	bundleNext time.Time // next Trust Bundle refresh
	configNext time.Time // next look at the operator's renewal request
	renewAfter time.Time // the operator asked for an SVID issued after this time
}

type sim struct {
	mu      sync.Mutex
	ca      *factory.CA
	devices map[string]*device
	roots   *x509.CertPool
}

func main() {
	ca, err := factory.Init(filepath.Join(stateDir, "manufacturer"), mfrName)
	if err != nil {
		log.Fatal(err)
	}
	s := &sim{ca: ca, devices: map[string]*device{}}
	if b, err := os.ReadFile(trust); err == nil {
		s.roots = x509.NewCertPool()
		s.roots.AppendCertsFromPEM(b)
	} else {
		log.Fatalf("initial trust: %v", err)
	}
	// resume devices that were started before a restart
	entries, _ := os.ReadDir(filepath.Join(stateDir, "devices"))
	for _, e := range entries {
		if b, err := os.ReadFile(filepath.Join(stateDir, "devices", e.Name(), "device.json")); err == nil {
			var d device
			if json.Unmarshal(b, &d) == nil {
				s.start(&d)
			}
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ca", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-pem-file")
		_, _ = w.Write(spiffe.CertsPEM(ca.Cert))
	})
	mux.HandleFunc("GET /devices", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		out := []*device{}
		for _, d := range s.devices {
			d.mu.Lock()
			cp := device{Serial: d.Serial, Model: d.Model, ClientID: d.ClientID, Phase: d.Phase, Error: d.Error, Manifest: d.Manifest, Deps: len(d.deps), LastPoll: d.LastPoll}
			d.mu.Unlock()
			out = append(out, &cp)
		}
		s.mu.Unlock()
		sort.Slice(out, func(i, j int) bool { return out[i].Serial < out[j].Serial })
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"manufacturer": mfrName, "devices": out})
	})
	mux.HandleFunc("POST /devices", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Serials []string `json:"serials"`
			Model   string   `json:"model"`
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Serials) == 0 || len(req.Serials) > 1000 {
			http.Error(w, "serials (1..1000) required", 422)
			return
		}
		if req.Model == "" {
			req.Model = "KE-100 Edge Node"
		}
		started := 0
		for _, sn := range req.Serials {
			s.mu.Lock()
			_, exists := s.devices[sn]
			s.mu.Unlock()
			if exists {
				continue
			}
			s.start(&device{Serial: sn, Model: req.Model})
			started++
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]int{"started": started})
	})
	mux.HandleFunc("DELETE /devices", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		for k, d := range s.devices {
			d.cancel()
			delete(s.devices, k)
		}
		s.mu.Unlock()
		_ = os.RemoveAll(filepath.Join(stateDir, "devices"))
		w.WriteHeader(204)
	})
	log.Printf("margo-device-sim: manufacturer %q, MIS %s, WM API %s, control :8099", mfrName, misURL, wfmURL)
	log.Fatal(http.ListenAndServe(":8099", mux))
}

func (s *sim) start(d *device) {
	d.dir = filepath.Join(stateDir, "devices", d.Serial)
	_ = os.MkdirAll(d.dir, 0o700)
	if _, err := os.Stat(filepath.Join(d.dir, "idevid.crt")); err != nil {
		// "factory": the manufacturer installs the IDevID
		c, k, err := s.ca.IDevID(d.Serial, d.Model)
		if err != nil {
			log.Printf("%s: %v", d.Serial, err)
			return
		}
		_ = os.WriteFile(filepath.Join(d.dir, "idevid.crt"), c, 0o644)
		_ = os.WriteFile(filepath.Join(d.dir, "idevid.key"), k, 0o600)
	}
	d.deps = map[string]*depState{}
	d.Phase = "booting"
	b, _ := json.Marshal(d)
	_ = os.WriteFile(filepath.Join(d.dir, "device.json"), b, 0o644)
	ctx, cancel := context.WithCancel(context.Background())
	d.cancel = cancel
	s.mu.Lock()
	s.devices[d.Serial] = d
	s.mu.Unlock()
	go s.run(ctx, d)
}

func sleepCtx(ctx context.Context, dur time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(dur):
		return true
	}
}

func (d *device) set(phase, err string) {
	d.mu.Lock()
	d.Phase, d.Error = phase, err
	d.mu.Unlock()
}

func (s *sim) run(ctx context.Context, d *device) {
	// stagger the boot so a batch does not hit the WFM at once
	if !sleepCtx(ctx, time.Duration(rand.Intn(8000))*time.Millisecond) {
		return
	}
	lastProfile := time.Time{}
	for {
		if err := s.ensureSVID(d); err != nil {
			d.set("waiting-for-claim", err.Error())
			if !sleepCtx(ctx, 15*time.Second) {
				return
			}
			continue
		}
		if err := s.ensureClient(d); err != nil {
			d.set("error", err.Error())
			if !sleepCtx(ctx, 15*time.Second) {
				return
			}
			continue
		}
		s.refreshTrust(d)
		if d.hc == nil { // the request failed (for example the WFM changed its certificate): rebuild
			continue
		}
		if time.Since(lastProfile) > 10*time.Minute {
			if err := s.putProfile(d); err == nil {
				lastProfile = time.Now()
			} else {
				d.set("error", err.Error())
			}
		}
		if err := s.pollOnce(d); err != nil {
			d.set("error", err.Error())
		} else {
			d.set("onboarded", "")
		}
		s.advance(d)
		if !sleepCtx(ctx, poll+time.Duration(rand.Intn(4000))*time.Millisecond) {
			return
		}
	}
}

// ensureSVID onboards zero-touch (IDevID) or renews at half-life (SVID).
func (s *sim) ensureSVID(d *device) error {
	svid := filepath.Join(d.dir, "svid.crt")
	if b, err := os.ReadFile(svid); err == nil {
		d.mu.Lock()
		ra := d.renewAfter
		d.mu.Unlock()
		// same rule as the WFM client: renew at half-life, or when the operator asked for it
		// (rotation step 3); the certificate's notBefore is backdated by five minutes
		asked := func(c *x509.Certificate) bool {
			return !ra.IsZero() && c.NotBefore.Add(5*time.Minute+time.Second).Before(ra)
		}
		if cs, err := spiffe.ParseCertsPEM(b); err == nil && time.Until(cs[0].NotAfter) > cs[0].NotAfter.Sub(cs[0].NotBefore)/2 && !asked(cs[0]) {
			if d.ClientID == "" {
				_, _, id, _ := spiffe.ParseClientID(cs[0].URIs[0].String())
				d.mu.Lock()
				d.ClientID = id
				d.mu.Unlock()
			}
			return nil
		}
	}
	key, err := spiffe.NewKey()
	if err != nil {
		return err
	}
	csr, err := spiffe.NewCSR(key, "")
	if err != nil {
		return err
	}
	cert, err := tls.LoadX509KeyPair(svid, filepath.Join(d.dir, "svid.key"))
	if err != nil { // first onboarding: the factory credential
		cert, err = tls.LoadX509KeyPair(filepath.Join(d.dir, "idevid.crt"), filepath.Join(d.dir, "idevid.key"))
		if err != nil {
			return err
		}
	}
	hc := &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: s.roots,
		MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}}}}
	resp, err := hc.Post(misURL+"/enroll/v1/svid", "application/pkcs10", bytes.NewReader(csr))
	if err != nil {
		return err
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	resp.Body.Close()
	if resp.StatusCode != 201 && resp.StatusCode != 200 {
		var p struct {
			Title  string `json:"title"`
			Detail string `json:"detail"`
		}
		_ = json.Unmarshal(body, &p)
		return fmt.Errorf("onboarding: HTTP %d %s", resp.StatusCode, p.Title)
	}
	chain, err := spiffe.ParseCertsPEM(body)
	if err != nil || len(chain[0].URIs) != 1 || !spiffe.SamePublicKey(chain[0].PublicKey, &key.PublicKey) {
		return errors.New("onboarding: unusable certificate chain")
	}
	_, _, id, err := spiffe.ParseClientID(chain[0].URIs[0].String())
	if err != nil {
		return err
	}
	_ = os.WriteFile(filepath.Join(d.dir, "svid.key"), spiffe.KeyPEM(key), 0o600)
	_ = os.WriteFile(svid, body, 0o644)
	d.mu.Lock()
	d.ClientID, d.hc = id, nil
	d.mu.Unlock()
	log.Printf("%s: onboarded zero-touch as %s", d.Serial, id)
	return nil
}

// fetchBundle retrieves the Trust Bundle from the MIS (the initial-trust anchor
// authenticates the MIS). The device presents its SVID, which lets the MIS see
// which bundle sequence the device holds (rotation step 2, propagation).
func (s *sim) fetchBundle(cert tls.Certificate) ([]*x509.Certificate, time.Duration, error) {
	hc := &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{DisableKeepAlives: true,
		TLSClientConfig: &tls.Config{RootCAs: s.roots, MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}}}}
	resp, err := hc.Get(misURL + "/.well-known/spiffe/bundle.json")
	if err != nil {
		return nil, 0, err
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, 0, fmt.Errorf("trust bundle: HTTP %d", resp.StatusCode)
	}
	b, anchors, err := spiffe.AnchorsFromBundle(raw)
	if err != nil {
		return nil, 0, err
	}
	hint := 5 * time.Minute
	if b.RefreshHint > 0 && time.Duration(b.RefreshHint)*time.Second < hint {
		hint = time.Duration(b.RefreshHint) * time.Second
	}
	return anchors, hint, nil
}

func (s *sim) ensureClient(d *device) error {
	if d.hc != nil {
		return nil
	}
	cert, err := tls.LoadX509KeyPair(filepath.Join(d.dir, "svid.crt"), filepath.Join(d.dir, "svid.key"))
	if err != nil {
		return err
	}
	anchors, hint, err := s.fetchBundle(cert)
	if err != nil {
		return err
	}
	leaf, _ := x509.ParseCertificate(cert.Certificate[0])
	td, wfmID, _, err := spiffe.ParseClientID(leaf.URIs[0].String())
	if err != nil {
		return err
	}
	expected := spiffe.WFMID(td, wfmID)
	tc := &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert}, InsecureSkipVerify: true,
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			d.mu.Lock()
			anch := d.anch // the bundle as last refreshed
			d.mu.Unlock()
			id, _, err := spiffe.VerifySVID(raw, anch, td)
			if err != nil {
				return err
			}
			if id != expected {
				return fmt.Errorf("WFM SPIFFE ID %s is not %s", id, expected)
			}
			return nil
		}}
	d.mu.Lock()
	d.anch = anchors
	d.bundleNext = time.Now().Add(hint*9/10 + time.Duration(rand.Int63n(int64(hint/10)+1)))
	d.hc = &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{TLSClientConfig: tc, MaxIdleConns: 2, IdleConnTimeout: time.Minute}}
	d.mu.Unlock()
	return nil
}

// refreshTrust keeps the device's view of the trust domain current: it
// refreshes the Trust Bundle when the refresh hint has passed, and reads the
// operator's renewal request (renewAfter) from the client-config extension.
// Nothing else of that extension is used (no polling windows, no downtime).
func (s *sim) refreshTrust(d *device) {
	now := time.Now()
	d.mu.Lock()
	dueBundle, dueConfig := now.After(d.bundleNext), now.After(d.configNext)
	d.mu.Unlock()
	if dueBundle {
		next := 30 * time.Second // retry soon after a failure
		if cert, err := tls.LoadX509KeyPair(filepath.Join(d.dir, "svid.crt"), filepath.Join(d.dir, "svid.key")); err == nil {
			if anchors, hint, err := s.fetchBundle(cert); err == nil {
				next = hint*9/10 + time.Duration(rand.Int63n(int64(hint/10)+1))
				d.mu.Lock()
				d.anch = anchors
				d.mu.Unlock()
			}
		}
		d.mu.Lock()
		d.bundleNext = now.Add(next)
		d.mu.Unlock()
	}
	if dueConfig {
		d.mu.Lock()
		d.configNext = now.Add(time.Minute + time.Duration(rand.Intn(15000))*time.Millisecond)
		d.mu.Unlock()
		resp, body, err := s.call(d, "GET", "/api/v1/"+clientConfigPath, nil, nil)
		if err != nil || resp.StatusCode != 200 {
			return
		}
		var cfg struct {
			RenewAfter time.Time `json:"renewAfter"`
		}
		if json.Unmarshal(body, &cfg) == nil {
			d.mu.Lock()
			d.renewAfter = cfg.RenewAfter
			d.mu.Unlock()
		}
	}
}

func (s *sim) call(d *device, method, path string, body []byte, hdr map[string]string) (*http.Response, []byte, error) {
	req, _ := http.NewRequest(method, wfmURL+path, bytes.NewReader(body))
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	hc := d.hc
	if hc == nil { // an earlier request of this round failed: the client is rebuilt next round
		return nil, nil, errors.New("no connection to the WFM")
	}
	resp, err := hc.Do(req)
	if err != nil {
		d.hc = nil // e.g. renewed SVID / rotated anchors: rebuild
		return nil, nil, err
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return resp, b, fmt.Errorf("%s %s: HTTP %d", method, path, resp.StatusCode)
	}
	return resp, b, nil
}

func (s *sim) putProfile(d *device) error {
	h := d.Serial
	chars := []margo.Characteristic{
		{Key: margo.CharNameplate, Properties: map[string]interface{}{"vendor": strings.TrimSuffix(mfrName, " (simulated)"), "modelNumber": d.Model, "serialNumber": d.Serial}},
		{Key: "margo.org/resource/cpu", Properties: map[string]interface{}{"cpus": []interface{}{map[string]interface{}{"cores": 4, "architecture": "amd64"}}}},
		{Key: "margo.org/resource/memory", Properties: map[string]interface{}{"available": 6}},
		{Key: "margo.org/resource/storage", Properties: map[string]interface{}{"available": 48}},
		{Key: "margo.org/peripherals", Properties: map[string]interface{}{"peripherals": []interface{}{}}},
		{Key: "margo.org/interfaces", Properties: map[string]interface{}{"interfaces": []interface{}{map[string]interface{}{"type": "ethernet"}}}},
		{Key: margo.CharServices, Properties: map[string]interface{}{"otelCollector": true}},
		{Key: margo.DeploymentKeyCompose, Properties: map[string]interface{}{}},
	}
	doc := map[string]interface{}{"characteristics": chars,
		"x-margo-demo-extensions": map[string]interface{}{"host": map[string]interface{}{"agent": "margo-device-sim", "mode": "standalone",
			"operatingSystem": "Simulated device", "hostname": h, "architecture": "amd64", "cpus": 4}}}
	b, _ := json.Marshal(doc)
	resp, _, err := s.call(d, "PUT", "/api/v1/profile/"+d.ClientID, b, map[string]string{"Content-Type": "application/json"})
	if err != nil {
		return err
	}
	if resp.StatusCode != 200 && resp.StatusCode != 201 {
		return fmt.Errorf("profile: HTTP %d", resp.StatusCode)
	}
	return nil
}

func (s *sim) pollOnce(d *device) error {
	hdr := map[string]string{"Accept": margo.MediaManifestV1}
	if d.etag != "" {
		hdr["If-None-Match"] = d.etag
	}
	resp, body, err := s.call(d, "GET", "/api/v1/deployments", nil, hdr)
	d.mu.Lock()
	d.LastPoll = time.Now()
	d.mu.Unlock()
	if err != nil {
		return err
	}
	if resp.StatusCode == 304 {
		return nil
	}
	if resp.StatusCode == 429 || resp.StatusCode == 503 {
		return fmt.Errorf("WFM asked to retry later (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode != 200 || resp.Header.Get("ETag") != `"`+margo.Digest(body)+`"` {
		return fmt.Errorf("manifest: HTTP %d or ETag mismatch", resp.StatusCode)
	}
	var m margo.StateManifest
	if err := json.Unmarshal(body, &m); err != nil {
		return err
	}
	if m.ManifestVersion <= d.Manifest {
		return fmt.Errorf("manifestVersion %d is not greater than %d", m.ManifestVersion, d.Manifest)
	}
	seen := map[string]bool{}
	for _, ref := range m.Deployments {
		seen[ref.DeploymentID] = true
		cur := d.deps[ref.DeploymentID]
		if cur != nil && cur.Digest == ref.Digest {
			continue
		}
		_, y, err := s.call(d, "GET", ref.URL, nil, map[string]string{"Accept": "application/yaml"})
		if err != nil {
			return err
		}
		if margo.Digest(y) != ref.Digest {
			return fmt.Errorf("deployment %s: digest mismatch", ref.DeploymentID)
		}
		var doc margo.ApplicationDeployment
		if err := yaml.Unmarshal(y, &doc); err != nil {
			return err
		}
		var comps []string
		for _, c := range doc.Spec.DeploymentProfile.Components {
			comps = append(comps, c.Name)
		}
		d.deps[ref.DeploymentID] = &depState{Digest: ref.Digest, State: margo.StateInstalling, Adopted: m.ManifestVersion, Comps: comps, since: time.Now()}
		s.report(d, ref.DeploymentID)
	}
	for id, st := range d.deps {
		if !seen[id] && st.State != margo.StateRemoving && st.State != margo.StateRemoved {
			st.State, st.Adopted, st.since = margo.StateRemoving, m.ManifestVersion, time.Now()
			s.report(d, id)
		}
	}
	d.etag = resp.Header.Get("ETag")
	d.mu.Lock()
	d.Manifest = m.ManifestVersion
	d.mu.Unlock()
	return nil
}

// advance moves simulated installations forward.
func (s *sim) advance(d *device) {
	for id, st := range d.deps {
		if time.Since(st.since) < 4*time.Second {
			continue
		}
		switch st.State {
		case margo.StateInstalling:
			st.State = margo.StateInstalled
			s.report(d, id)
		case margo.StateRemoving:
			st.State = margo.StateRemoved
			s.report(d, id)
			delete(d.deps, id)
		}
	}
}

func (s *sim) report(d *device, id string) {
	st := d.deps[id]
	if st == nil {
		return
	}
	rep := margo.DeploymentStatusManifest{DeploymentID: id, WorkloadTargetID: d.ClientID, AdoptedManifestVersion: st.Adopted,
		Status: margo.OverallStatus{State: st.State}}
	for _, c := range st.Comps {
		rep.Components = append(rep.Components, margo.ComponentStatus{Name: c, State: st.State})
	}
	b, _ := json.Marshal(rep)
	_, _, _ = s.call(d, "POST", "/api/v1/deployments/"+id+"/status", b, map[string]string{"Content-Type": "application/json"})
}
