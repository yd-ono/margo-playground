package gateway

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/margo-demo/margo/pkg/margo"
	"github.com/margo-demo/margo/pkg/spiffe"
	"gopkg.in/yaml.v3"
)

func x509Parse(der []byte) (*x509.Certificate, error) { return x509.ParseCertificate(der) }

// maintenanceLoop renews the WFM SVID before expiry.
func (g *Gateway) maintenanceLoop() {
	for range time.Tick(time.Hour) {
		_ = g.ensureWFMSVID(false)
	}
}

type CheckResult struct {
	ID       string   `json:"id"`
	Area     string   `json:"area"`
	Title    string   `json:"title"`
	Spec     string   `json:"spec"`
	Passed   bool     `json:"passed"`
	Detail   string   `json:"detail"`
	Exchange []string `json:"exchange,omitempty"`
}

type probe struct {
	g       *Gateway
	client  *http.Client
	base    string
	results []CheckResult
	cur     *CheckResult
}

func (p *probe) check(id, area, title, spec string, fn func() (bool, string)) {
	r := CheckResult{ID: id, Area: area, Title: title, Spec: spec}
	p.cur = &r
	func() {
		defer func() {
			if e := recover(); e != nil {
				r.Passed, r.Detail = false, fmt.Sprint(e)
			}
		}()
		r.Passed, r.Detail = fn()
	}()
	p.results = append(p.results, r)
}

type pr struct {
	status int
	hdr    http.Header
	body   []byte
}

func (p *probe) do(c *http.Client, method, path string, body []byte, hdr map[string]string) (*pr, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, _ := http.NewRequest(method, p.base+path, rd)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	if body != nil && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.Do(req)
	line := fmt.Sprintf("> %s %s", method, path)
	for k, v := range hdr {
		line += fmt.Sprintf("\n> %s: %s", k, v)
	}
	if body != nil {
		line += "\n" + trimBody(body, 400)
	}
	if err != nil {
		p.cur.Exchange = append(p.cur.Exchange, line, "< error: "+err.Error())
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	out := fmt.Sprintf("< %d", resp.StatusCode)
	for _, h := range []string{"Content-Type", "ETag", "Cache-Control", "Retry-After"} {
		if v := resp.Header.Get(h); v != "" {
			out += fmt.Sprintf("\n< %s: %s", h, v)
		}
	}
	if len(b) > 0 {
		if strings.Contains(resp.Header.Get("Content-Type"), "gzip") {
			out += fmt.Sprintf("\n<%d bytes>", len(b))
		} else {
			out += "\n" + trimBody(b, 600)
		}
	}
	p.cur.Exchange = append(p.cur.Exchange, line, out)
	return &pr{status: resp.StatusCode, hdr: resp.Header, body: b}, nil
}

func problemType(b []byte) string {
	var m map[string]interface{}
	_ = json.Unmarshal(b, &m)
	s, _ := m["type"].(string)
	return strings.TrimPrefix(s, margo.ProblemBase)
}

func (g *Gateway) mtlsClient(certPEM, keyPEM []byte) *http.Client {
	tc := &tls.Config{MinVersion: tls.VersionTLS13, InsecureSkipVerify: true, // server authenticated by SPIFFE ID below
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			id, _, err := spiffe.VerifySVID(raw, g.Anchors(), g.Cfg.TrustDomain)
			if err != nil {
				return err
			}
			if id != spiffe.WFMID(g.Cfg.TrustDomain, g.Cfg.WFMID) {
				return fmt.Errorf("unexpected WFM identity %s", id)
			}
			return nil
		}}
	if certPEM != nil {
		c, err := tls.X509KeyPair(certPEM, keyPEM)
		if err == nil {
			tc.Certificates = []tls.Certificate{c}
		}
	}
	return &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{TLSClientConfig: tc, DisableKeepAlives: true}}
}

func (g *Gateway) apiConformance(w http.ResponseWriter, r *http.Request) error {
	res := g.RunConformance()
	pass := 0
	for _, c := range res {
		if c.Passed {
			pass++
		}
	}
	writeJSON(w, 200, map[string]interface{}{"passed": pass, "total": len(res), "results": res, "at": time.Now()})
	return nil
}

// RunConformance exercises the Margo Management Interface and MIS endpoints
// over real mTLS with a dedicated probe client identity.
func (g *Gateway) RunConformance() []CheckResult {
	const cid = "conformance-probe"
	const enrollCID = "conformance-enroll"
	certPEM, keyPEM, _, _ := g.IssueClientSVID(cid, time.Hour)
	g.Store.Lock()
	saved := g.Store.S.Settings
	g.Store.S.Clients[cid] = &ClientRecord{ClientID: cid, SPIFFEID: spiffe.ClientID(g.Cfg.TrustDomain, g.Cfg.WFMID, cid),
		Status: "active", Role: "probe", CreatedAt: time.Now()}
	g.Store.S.Settings.MaintenanceMode = false
	g.Store.S.Settings.RateLimitPerMinute = 0
	g.Store.Unlock()
	defer func() {
		g.Store.Lock()
		delete(g.Store.S.Clients, cid)
		for k, t := range g.Store.S.Targets {
			if t.ClientID == cid {
				delete(g.Store.S.Targets, k)
			}
		}
		for k, d := range g.Store.S.Deployments {
			if d.ClientID == cid {
				delete(g.Store.S.Deployments, k)
			}
		}
		delete(g.Store.S.Clients, enrollCID)
		g.Store.S.Settings = saved
		_ = g.Store.SaveLocked()
		g.Store.Unlock()
	}()
	p := &probe{g: g, base: "https://127.0.0.1:8443"}
	cl := g.mtlsClient(certPEM, keyPEM)
	ok := func(c bool, d string, a ...interface{}) (bool, string) { return c, fmt.Sprintf(d, a...) }

	// ---- Identity & transport -----------------------------------------------------
	p.check("tls-1", "Identity & TLS", "A request without a client X.509-SVID is rejected", "api-requirements-and-security §Identity; tls-requirements", func() (bool, string) {
		_, err := p.do(g.mtlsClient(nil, nil), "GET", "/api/v1/deployments", nil, nil)
		return ok(err != nil, "handshake failed as required: %v", err)
	})
	p.check("tls-2", "Identity & TLS", "TLS 1.2 is not negotiated (TLS 1.3 default, fallback disabled)", "tls-requirements §Protocol version", func() (bool, string) {
		c := g.mtlsClient(certPEM, keyPEM)
		c.Transport.(*http.Transport).TLSClientConfig.MinVersion = tls.VersionTLS12
		c.Transport.(*http.Transport).TLSClientConfig.MaxVersion = tls.VersionTLS12
		_, err := p.do(c, "GET", "/api/v1/deployments", nil, nil)
		return ok(err != nil, "TLS 1.2-only client refused: %v", err)
	})
	p.check("tls-3", "Identity & TLS", "An SVID outside this WFM's namespace is rejected (recognition by the WFM)", "wfm-identity-profile §Recognition by the WFM", func() (bool, string) {
		k, _ := spiffe.NewKey()
		chain, _ := g.IssuerCA().IssueSVID(spiffe.ClientID(g.Cfg.TrustDomain, "another-wfm", "x"), &k.PublicKey, time.Hour)
		_, err := p.do(g.mtlsClient(spiffe.CertsPEM(chain...), spiffe.KeyPEM(k)), "GET", "/api/v1/deployments", nil, nil)
		return ok(err != nil, "connection rejected: %v", err)
	})
	p.check("tls-4", "Identity & TLS", "A certificate not chaining to the Trust Bundle is rejected", "svids §Verifying", func() (bool, string) {
		rogue, _ := spiffe.NewRootCA("rogue", g.Cfg.TrustDomain, time.Hour)
		k, _ := spiffe.NewKey()
		chain, _ := rogue.IssueSVID(spiffe.ClientID(g.Cfg.TrustDomain, g.Cfg.WFMID, cid), &k.PublicKey, time.Hour)
		_, err := p.do(g.mtlsClient(spiffe.CertsPEM(chain...), spiffe.KeyPEM(k)), "GET", "/api/v1/deployments", nil, nil)
		return ok(err != nil, "connection rejected: %v", err)
	})
	p.check("tls-5", "Identity & TLS", "The client authenticates the WFM by its SPIFFE ID spiffe://<td>/margo/wfm/<wfm-id>", "wfm-identity-profile §Recognition by the WFM Client", func() (bool, string) {
		r, err := p.do(cl, "GET", "/api/v1/deployments", nil, nil)
		return ok(err == nil && r.status == 200, "WFM SVID validated against the trust bundle, status %v", statusOf(r))
	})
	p.check("authz-1", "Identity & TLS", "A valid SVID not in the accepted-client policy gets 403 not-authorized", "wfm-identity-profile §Authorization; problem-types#not-authorized", func() (bool, string) {
		c2, k2, _, _ := g.IssueClientSVID("not-enrolled", time.Hour)
		r, err := p.do(g.mtlsClient(c2, k2), "GET", "/api/v1/deployments", nil, nil)
		return ok(err == nil && r.status == 403 && problemType(r.body) == "not-authorized" && strings.HasPrefix(r.hdr.Get("Content-Type"), margo.MediaProblem),
			"status %v, type %s", statusOf(r), problemTypeOf(r))
	})

	// ---- Profiles --------------------------------------------------------------------
	profile := `{"characteristics":[{"key":"margo.org/deployment/compose","properties":{}},` +
		`{"key":"margo.org/resource/cpu","properties":{"cpus":[{"cores":4,"architecture":"amd64"}]}},` +
		`{"key":"margo.org/resource/memory","properties":{"available":8}},{"key":"margo.org/resource/storage","properties":{"available":32}},` +
		`{"key":"margo.org/interfaces","properties":{"interfaces":[{"type":"ethernet"}]}}]}`
	p.check("prof-1", "Profile", "PUT profile creates the workload target (201 Created)", "profiles §Response Codes", func() (bool, string) {
		r, _ := p.do(cl, "PUT", "/api/v1/profile/probe-gw", []byte(profile), nil)
		return ok(r != nil && r.status == 201, "status %v", statusOf(r))
	})
	p.check("prof-2", "Profile", "PUT again replaces the profile atomically (200 OK)", "profiles; API 'Profile updates MUST be applied atomically'", func() (bool, string) {
		r, _ := p.do(cl, "PUT", "/api/v1/profile/probe-gw", []byte(profile), nil)
		return ok(r != nil && r.status == 200, "status %v", statusOf(r))
	})
	p.check("prof-3", "Profile", "Malformed body is answered 400 invalid-request (RFC 9457)", "problem-types#invalid-request", func() (bool, string) {
		r, _ := p.do(cl, "PUT", "/api/v1/profile/probe-gw", []byte(`{"characteristics": [`), nil)
		return ok(r != nil && r.status == 400 && problemType(r.body) == "invalid-request", "status %v type %s", statusOf(r), problemTypeOf(r))
	})
	p.check("prof-4", "Profile", "Duplicate characteristic keys are a semantic error (422 with errors[])", "profiles 'Each key MUST occur at most once'; problem-types#semantic-error", func() (bool, string) {
		body := `{"characteristics":[{"key":"margo.org/resource/memory","properties":{"available":1}},{"key":"margo.org/resource/memory","properties":{"available":2}}]}`
		r, _ := p.do(cl, "PUT", "/api/v1/profile/probe-gw", []byte(body), nil)
		return ok(r != nil && r.status == 422 && problemType(r.body) == "semantic-error" && strings.Contains(string(r.body), `"errors"`), "status %v", statusOf(r))
	})
	p.check("prof-5", "Profile", "Unknown specification extensions are ignored and do not fail the import", "specification-extensions; profiles §Specification Extensions", func() (bool, string) {
		body := strings.TrimSuffix(profile, "}") + `,"x-acme-extensions":{"anything":[1,2,3]}}`
		r, _ := p.do(cl, "PUT", "/api/v1/profile/probe-gw", []byte(body), nil)
		return ok(r != nil && r.status == 200, "status %v", statusOf(r))
	})
	p.check("prof-6", "Profile", "A child profile without a registered parent gets 404 gateway-not-found", "profiles §See-thru gateways", func() (bool, string) {
		r, _ := p.do(cl, "PUT", "/api/v1/profile/unknown-gw%2Fchild-1", []byte(profile), nil)
		return ok(r != nil && r.status == 404 && problemType(r.body) == "gateway-not-found", "status %v type %s", statusOf(r), problemTypeOf(r))
	})
	p.check("prof-7", "Profile", "See-thru gateway: parent first, then child sent as gw%2Fchild (201) and percent-decoded to gw/child", "profiles §Route Parameters; §How a see-thru gateway reports profiles", func() (bool, string) {
		r, _ := p.do(cl, "PUT", "/api/v1/profile/probe-gw%2Fprobe-child", []byte(profile), nil)
		g.Store.RLock()
		t, decoded := g.Store.S.Targets[TargetKey(cid, "probe-gw/probe-child")]
		decoded = decoded && t.WorkloadTargetID == "probe-gw/probe-child" && t.Parent == "probe-gw"
		g.Store.RUnlock()
		return ok(r != nil && r.status == 201 && decoded, "status %v, registered as probe-gw/probe-child: %v", statusOf(r), decoded)
	})
	p.check("prof-8", "Profile", "Invalid workloadTargetId characters are rejected", "profiles 'MUST include only unreserved characters'", func() (bool, string) {
		r, _ := p.do(cl, "PUT", "/api/v1/profile/bad%20id", []byte(profile), nil)
		return ok(r != nil && r.status == 400, "status %v", statusOf(r))
	})
	p.check("map-1", "Profile", "Profile mapping PUT/DELETE (informative intent)", "profile-mapping", func() (bool, string) {
		body := `{"memory":{"key":"margo.org/resource/memory","property":"$.available","type":"number"},"cpuCores":{"key":"margo.org/resource/cpu","property":"$.cpus[*].cores"}}`
		r1, _ := p.do(cl, "PUT", "/api/v1/profile/mapping/probe-gw", []byte(body), nil)
		r2, _ := p.do(cl, "DELETE", "/api/v1/profile/mapping/probe-gw", nil, nil)
		r3, _ := p.do(cl, "PUT", "/api/v1/profile/mapping/nope", []byte(body), nil)
		return ok(statusOf(r1) == 201 && statusOf(r2) == 204 && statusOf(r3) == 404, "PUT %v, DELETE %v, unknown %v", statusOf(r1), statusOf(r2), statusOf(r3))
	})

	// ---- Desired state ------------------------------------------------------------------
	var etag string
	var mv1 uint64
	p.check("ds-1", "Desired state", "First manifest: manifestVersion 1, bundle null, empty deployments", "desired-state §Response Body Attributes", func() (bool, string) {
		r, _ := p.do(cl, "GET", "/api/v1/deployments", nil, map[string]string{"Accept": margo.MediaManifestV1})
		var m map[string]interface{}
		_ = json.Unmarshal(r.body, &m)
		etag = r.hdr.Get("ETag")
		b, present := m["bundle"]
		mv, _ := m["manifestVersion"].(float64)
		mv1 = uint64(mv)
		return ok(r.status == 200 && mv == 1 && present && b == nil, "manifestVersion=%v bundle present=%v value=%v", mv, present, b)
	})
	p.check("ds-2", "Desired state", "Manifest headers: Content-Type, strong ETag = digest of body, Cache-Control private", "desired-state §Protocol: ETag and Caching", func() (bool, string) {
		r, _ := p.do(cl, "GET", "/api/v1/deployments", nil, nil)
		want := `"` + margo.Digest(r.body) + `"`
		return ok(r.hdr.Get("Content-Type") == margo.MediaManifestV1 && r.hdr.Get("ETag") == want && r.hdr.Get("Cache-Control") == "private",
			"ETag %s (computed %s)", r.hdr.Get("ETag"), want)
	})
	p.check("ds-3", "Desired state", "Manifest is serialized deterministically (RFC 8785 JCS)", "desired-state 'SHOULD serialize JSON deterministically'", func() (bool, string) {
		r, _ := p.do(cl, "GET", "/api/v1/deployments", nil, nil)
		var v interface{}
		_ = json.Unmarshal(r.body, &v)
		c, _ := margo.CanonicalJSON(v)
		return ok(bytes.Equal(c, r.body), "canonical=%v", bytes.Equal(c, r.body))
	})
	p.check("ds-4", "Desired state", "If-None-Match with the current ETag returns 304 Not Modified", "desired-state §Response Codes", func() (bool, string) {
		r, _ := p.do(cl, "GET", "/api/v1/deployments", nil, map[string]string{"If-None-Match": etag})
		return ok(r.status == 304 && len(r.body) == 0, "status %v", r.status)
	})
	p.check("ds-5", "Desired state", "Unsupported Accept returns 406 server-cannot-generate-response", "desired-state §Request Headers", func() (bool, string) {
		r, _ := p.do(cl, "GET", "/api/v1/deployments", nil, map[string]string{"Accept": "text/html"})
		return ok(r.status == 406 && problemType(r.body) == "server-cannot-generate-response", "status %v", r.status)
	})

	// synthetic deployment to the probe target
	depID := newUUID()
	doc := &margo.ApplicationDeployment{ID: depID, Metadata: margo.DeploymentMetadata{Name: "probe-app", Namespace: "margo", WorkloadTargetID: "probe-gw"},
		Spec: margo.ApplicationDeploymentSpec{ApplicationID: "probe-app", DeploymentProfile: margo.DeploymentProfileRef{Key: margo.DeploymentKeyCompose,
			Components: []margo.Component{{Name: "web", Properties: margo.ComponentProperties{Repository: "oci://example/probe", Revision: "1.0.0"}},
				{Name: "db", Properties: margo.ComponentProperties{Repository: "oci://example/probe-db", Revision: "1.0.0"}}}}}}
	y, d, _ := renderDoc(doc)
	g.blobs.Put(d, []byte(y))
	g.Store.Lock()
	g.Store.S.Deployments[depID] = &DeploymentRecord{ID: depID, ClientID: cid, WorkloadTargetID: "probe-gw", AppID: "probe-app", Doc: doc, YAML: y, Digest: d,
		Digests: []string{d}, Phase: "active", CreatedAt: time.Now(), UpdatedAt: time.Now(), Revision: 1}
	g.recomputeManifestLocked(cid)
	g.Store.Unlock()
	var man margo.StateManifest
	p.check("ds-6", "Desired state", "Adding a deployment publishes a strictly greater manifestVersion with bundle and deployment refs", "desired-state 'strictly greater value'", func() (bool, string) {
		r, _ := p.do(cl, "GET", "/api/v1/deployments", nil, map[string]string{"If-None-Match": etag})
		_ = json.Unmarshal(r.body, &man)
		return ok(r.status == 200 && man.ManifestVersion > mv1 && man.Bundle != nil && len(man.Deployments) == 1 &&
			man.Bundle.URL == "/api/v1/bundles/"+man.Bundle.Digest && man.Deployments[0].URL == "/api/v1/deployments/"+depID+"/"+man.Deployments[0].Digest,
			"manifestVersion %d -> %d", mv1, man.ManifestVersion)
	})
	p.check("ds-7", "Desired state", "Individual YAML: digest of body equals URL digest; ETag, immutable caching", "desired-state §Individual Deployment YAML", func() (bool, string) {
		if len(man.Deployments) == 0 {
			return false, "no deployment"
		}
		r, _ := p.do(cl, "GET", man.Deployments[0].URL, nil, nil)
		return ok(r.status == 200 && margo.Digest(r.body) == man.Deployments[0].Digest && r.hdr.Get("ETag") == `"`+man.Deployments[0].Digest+`"` &&
			r.hdr.Get("Cache-Control") == "private, max-age=31536000, immutable" && r.hdr.Get("Content-Type") == "application/yaml", "digest verified")
	})
	p.check("ds-12", "Desired state", "ApplicationDeployment names its Workload Target in metadata.workloadTargetId, exactly as the profile route (percent-decoded)", "desired-state §Metadata Attributes; profiles §Route Parameters", func() (bool, string) {
		if len(man.Deployments) == 0 {
			return false, "no deployment"
		}
		r, _ := p.do(cl, "GET", man.Deployments[0].URL, nil, nil)
		var ad margo.ApplicationDeployment
		_ = yaml.Unmarshal(r.body, &ad)
		return ok(r.status == 200 && ad.Metadata.WorkloadTargetID == "probe-gw" && !strings.Contains(string(r.body), "deviceId"),
			"metadata.workloadTargetId = %q", ad.Metadata.WorkloadTargetID)
	})
	p.check("ds-8", "Desired state", "Unknown digest returns 404 deployment-not-found", "problem-types#deployment-not-found", func() (bool, string) {
		r, _ := p.do(cl, "GET", "/api/v1/deployments/"+depID+"/sha256:"+strings.Repeat("0", 64), nil, nil)
		return ok(r.status == 404 && problemType(r.body) == "deployment-not-found", "status %v", r.status)
	})
	p.check("ds-9", "Desired state", "Bundle: gzip tar containing exactly the referenced YAMLs, digest verified", "desired-state §Deployment Bundle", func() (bool, string) {
		if man.Bundle == nil {
			return false, "no bundle"
		}
		r, _ := p.do(cl, "GET", man.Bundle.URL, nil, nil)
		if r.status != 200 || margo.Digest(r.body) != man.Bundle.Digest || r.hdr.Get("Content-Type") != margo.MediaBundleV1 {
			return false, "bad bundle response"
		}
		gz, err := gzip.NewReader(bytes.NewReader(r.body))
		if err != nil {
			return false, err.Error()
		}
		tr := tar.NewReader(gz)
		n := 0
		for {
			h, err := tr.Next()
			if err != nil {
				break
			}
			b, _ := io.ReadAll(tr)
			if margo.Digest(b) != man.Deployments[0].Digest {
				return false, "bundle content digest mismatch for " + h.Name
			}
			n++
		}
		return ok(n == 1, "%d YAML file(s) in bundle", n)
	})
	p.check("ds-10", "Desired state", "Unknown bundle digest returns 404 invalid-bundle", "problem-types#invalid-bundle", func() (bool, string) {
		r, _ := p.do(cl, "GET", "/api/v1/bundles/sha256:"+strings.Repeat("a", 64), nil, nil)
		return ok(r.status == 404 && problemType(r.body) == "invalid-bundle", "status %v", r.status)
	})

	// ---- Status ------------------------------------------------------------------------
	st := func(state string, comps ...string) []byte {
		s := margo.DeploymentStatusManifest{DeploymentID: depID, WorkloadTargetID: "probe-gw", AdoptedManifestVersion: man.ManifestVersion,
			Status: margo.OverallStatus{State: state}}
		for _, c := range comps {
			s.Components = append(s.Components, margo.ComponentStatus{Name: c, State: state})
		}
		b, _ := json.Marshal(s)
		return b
	}
	p.check("st-1", "Deployment status", "First status report is 201 Created, subsequent 200 OK", "deployment-status §Response Codes", func() (bool, string) {
		r1, _ := p.do(cl, "POST", "/api/v1/deployments/"+depID+"/status", st("installing", "web", "db"), nil)
		r2, _ := p.do(cl, "POST", "/api/v1/deployments/"+depID+"/status", st("installed", "web", "db"), nil)
		return ok(statusOf(r1) == 201 && statusOf(r2) == 200, "%v then %v", statusOf(r1), statusOf(r2))
	})
	p.check("st-2", "Deployment status", "components MUST contain one entry per component (422 otherwise)", "deployment-status §Component Attributes", func() (bool, string) {
		r, _ := p.do(cl, "POST", "/api/v1/deployments/"+depID+"/status", st("installed", "web"), nil)
		return ok(statusOf(r) == 422 && problemType(r.body) == "semantic-error", "status %v", statusOf(r))
	})
	p.check("st-3", "Deployment status", "Invalid state value is a semantic error (422)", "deployment-status §Status Attributes", func() (bool, string) {
		r, _ := p.do(cl, "POST", "/api/v1/deployments/"+depID+"/status", st("running", "web", "db"), nil)
		return ok(statusOf(r) == 422, "status %v", statusOf(r))
	})
	p.check("st-4", "Deployment status", "Malformed body is 400 invalid-request", "deployment-status §Response Codes", func() (bool, string) {
		r, _ := p.do(cl, "POST", "/api/v1/deployments/"+depID+"/status", []byte("{oops"), nil)
		return ok(statusOf(r) == 400, "status %v", statusOf(r))
	})
	p.check("st-5", "Deployment status", "adoptedManifestVersion beyond the published sequence is rejected (422)", "deployment-status §Adopted Manifest Version", func() (bool, string) {
		var s margo.DeploymentStatusManifest
		_ = json.Unmarshal(st("installed", "web", "db"), &s)
		s.AdoptedManifestVersion = man.ManifestVersion + 100
		b, _ := json.Marshal(s)
		r, _ := p.do(cl, "POST", "/api/v1/deployments/"+depID+"/status", b, nil)
		return ok(statusOf(r) == 422, "status %v", statusOf(r))
	})
	p.check("st-7", "Deployment status", "workloadTargetId is required in a status report (422 when missing)", "deployment-status §Request Body Attributes", func() (bool, string) {
		var m map[string]interface{}
		_ = json.Unmarshal(st("installed", "web", "db"), &m)
		delete(m, "workloadTargetId")
		b, _ := json.Marshal(m)
		r, _ := p.do(cl, "POST", "/api/v1/deployments/"+depID+"/status", b, nil)
		return ok(statusOf(r) == 422 && problemType(r.body) == "semantic-error", "status %v", statusOf(r))
	})
	p.check("st-6", "Deployment status", "Overall state reflects the most severe component state", "deployment-status precedence failed>removing>installing>pending>removed>installed", func() (bool, string) {
		a := margo.AggregateState([]string{"installed", "installing", "pending"})
		b := margo.AggregateState([]string{"installed", "failed", "removing"})
		return ok(a == "installing" && b == "failed", "aggregate(installed,installing,pending)=%s aggregate(installed,failed,removing)=%s", a, b)
	})

	// ---- Removal ------------------------------------------------------------------------
	p.check("ds-11", "Desired state", "Deletion is signalled solely by absence from a newer manifest", "desired-state §Endpoints / 404 is not a deletion signal", func() (bool, string) {
		_ = g.DeleteDeployment(depID)
		r, _ := p.do(cl, "GET", "/api/v1/deployments", nil, nil)
		var m margo.StateManifest
		_ = json.Unmarshal(r.body, &m)
		return ok(m.ManifestVersion > man.ManifestVersion && len(m.Deployments) == 0 && m.Bundle == nil,
			"manifestVersion %d, deployments %d, bundle null", m.ManifestVersion, len(m.Deployments))
	})
	p.check("prof-9", "Profile", "DELETE child profile (gw%2Fchild) 204; unknown target 404 workload-target-not-found", "profiles §Response Codes; problem-types#workload-target-not-found", func() (bool, string) {
		r1, _ := p.do(cl, "DELETE", "/api/v1/profile/probe-gw%2Fprobe-child", nil, nil)
		r2, _ := p.do(cl, "DELETE", "/api/v1/profile/does-not-exist", nil, nil)
		return ok(statusOf(r1) == 204 && statusOf(r2) == 404 && problemType(r2.body) == "workload-target-not-found", "%v / %v (%s)", statusOf(r1), statusOf(r2), problemTypeOf(r2))
	})

	// ---- Retry semantics & authorization lifecycle ----------------------------------------------
	p.check("retry-1", "Retry semantics", "503 carries Retry-After, retryable=true, backoffStrategy=exponential", "api-requirements-and-security §Retry Semantics", func() (bool, string) {
		g.Store.Lock()
		g.Store.S.Settings.MaintenanceMode = true
		g.Store.Unlock()
		r, _ := p.do(cl, "GET", "/api/v1/deployments", nil, nil)
		g.Store.Lock()
		g.Store.S.Settings.MaintenanceMode = false
		g.Store.Unlock()
		return ok(statusOf(r) == 503 && r.hdr.Get("Retry-After") != "" && strings.Contains(string(r.body), `"retryable":true`) && strings.Contains(string(r.body), `"exponential"`), "status %v", statusOf(r))
	})
	p.check("retry-2", "Retry semantics", "429 carries Retry-After, retryable=true, backoffStrategy=exponential", "api-requirements-and-security §Retry Semantics", func() (bool, string) {
		g.Store.Lock()
		g.Store.S.Settings.RateLimitPerMinute = 1
		g.Store.Unlock()
		var r *pr
		for i := 0; i < 3; i++ {
			r, _ = p.do(cl, "GET", "/api/v1/deployments", nil, map[string]string{"If-None-Match": "*"})
		}
		g.Store.Lock()
		g.Store.S.Settings.RateLimitPerMinute = 0
		g.Store.Unlock()
		return ok(statusOf(r) == 429 && r.hdr.Get("Retry-After") != "" && strings.Contains(string(r.body), `"retryable":true`), "status %v", statusOf(r))
	})
	p.check("authz-2", "Identity & TLS", "Retiring a client relationship denies a still-valid credential (403)", "wfm-identity-profile §Lifecycle Revocation", func() (bool, string) {
		g.Store.Lock()
		g.Store.S.Clients[cid].Status = "retired"
		g.Store.Unlock()
		r, _ := p.do(cl, "GET", "/api/v1/deployments", nil, nil)
		g.Store.Lock()
		g.Store.S.Clients[cid].Status = "active"
		g.Store.Unlock()
		return ok(statusOf(r) == 403 && strings.Contains(string(r.body), "retired"), "status %v", statusOf(r))
	})

	// ---- MIS -----------------------------------------------------------------------------
	pool := x509.NewCertPool()
	pool.AddCert(g.Infra.Cert)
	hc := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: g.Cfg.ExternalHost}}}
	mis := &probe{g: g, base: "https://127.0.0.1:9443"}
	p.check("mis-1", "Trust bundle & discovery", "Discovery document over HTTPS (initial-trust anchor) with trustDomain and https trustBundleUri", "trust-bundle-and-discovery §Discovery Document", func() (bool, string) {
		mis.cur = p.cur
		r, err := mis.do(hc, "GET", "/.well-known/margo", nil, nil)
		if err != nil {
			return false, err.Error()
		}
		var d map[string]string
		_ = json.Unmarshal(r.body, &d)
		return ok(r.status == 200 && d["trustDomain"] == g.Cfg.TrustDomain && strings.HasPrefix(d["trustBundleUri"], "https://"), "%v", d)
	})
	p.check("mis-2", "Trust bundle & discovery", "SPIFFE bundle carries x509-svid CA anchors, spiffe_sequence and refresh hint; 304 on If-None-Match", "trust-bundle-and-discovery §Bundle Contents", func() (bool, string) {
		mis.cur = p.cur
		r, err := mis.do(hc, "GET", "/.well-known/spiffe/bundle.json", nil, nil)
		if err != nil {
			return false, err.Error()
		}
		b, anchors, err := spiffe.AnchorsFromBundle(r.body)
		r2, _ := mis.do(hc, "GET", "/.well-known/spiffe/bundle.json", nil, map[string]string{"If-None-Match": r.hdr.Get("ETag")})
		return ok(err == nil && len(anchors) > 0 && b.Sequence > 0 && b.RefreshHint > 0 && statusOf(r2) == 304, "%d anchor(s), sequence %d", len(anchors), b.Sequence)
	})

	// ---- Enrolled acquisition mode (PKCS#10 round-trip) ----------------------------------
	g.Store.Lock()
	ecl := &ClientRecord{ClientID: enrollCID, SPIFFEID: spiffe.ClientID(g.Cfg.TrustDomain, g.Cfg.WFMID, enrollCID),
		Status: "active", Role: "probe", CreatedAt: time.Now(), AcquisitionMode: ModeEnrolled}
	newEnrollTokenLocked(ecl)
	token := ecl.EnrollToken
	g.Store.S.Clients[enrollCID] = ecl
	g.Store.Unlock()
	devKey, _ := spiffe.NewKey()
	csr, _ := spiffe.NewCSR(devKey, "spiffe://"+g.Cfg.TrustDomain+"/margo/wfm/"+g.Cfg.WFMID+"/client/requested-name")
	pkcs10 := func(tok string) map[string]string {
		h := map[string]string{"Content-Type": "application/pkcs10"}
		if tok != "" {
			h["Authorization"] = "Bearer " + tok
		}
		return h
	}
	var issued []*x509.Certificate
	p.check("enr-1", "Credential acquisition", "Enrolled mode: CSR + one-time enrollment authorization yields a chain certifying the device key; the issuer (not the CSR) decides the SPIFFE ID",
		"credential-provisioning §Issuance by CSR / §Chain Ingestion", func() (bool, string) {
			mis.cur = p.cur
			r, err := mis.do(hc, "POST", "/enroll/v1/svid", csr, pkcs10(token))
			if err != nil {
				return false, err.Error()
			}
			issued, err = spiffe.ParseCertsPEM(r.body)
			if err != nil || r.status != 201 {
				return false, fmt.Sprintf("status %d", r.status)
			}
			raw := make([][]byte, len(issued))
			for i, c := range issued {
				raw[i] = c.Raw
			}
			id, _, verr := spiffe.VerifySVID(raw, g.Anchors(), g.Cfg.TrustDomain)
			return ok(verr == nil && spiffe.SamePublicKey(issued[0].PublicKey, &devKey.PublicKey) && id == ecl.SPIFFEID,
				"leaf %s (CSR asked for .../requested-name), chain validates: %v", id, verr == nil)
		})
	p.check("enr-2", "Credential acquisition", "The enrollment authorization is one-time: replay is rejected", "credential-provisioning §Initial-Trust Anchors and Pins (enrollment authorization)", func() (bool, string) {
		mis.cur = p.cur
		r, _ := mis.do(hc, "POST", "/enroll/v1/svid", csr, pkcs10(token))
		return ok(statusOf(r) == 401, "status %d %s", statusOf(r), problemTypeOf(r))
	})
	p.check("enr-3", "Credential acquisition", "CSRs without valid proof of possession or with non-MIAF key parameters are rejected", "svids §Cryptographic Requirements", func() (bool, string) {
		mis.cur = p.cur
		g.Store.Lock()
		newEnrollTokenLocked(ecl)
		tok2 := ecl.EnrollToken
		g.Store.Unlock()
		blk, _ := pem.Decode(csr)
		bad := append([]byte{}, blk.Bytes...)
		bad[len(bad)-5] ^= 0xff
		r1, _ := mis.do(hc, "POST", "/enroll/v1/svid", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: bad}), pkcs10(tok2))
		weak, _ := ecdsa.GenerateKey(elliptic.P224(), rand.Reader)
		wd, _ := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{}, weak)
		r2, _ := mis.do(hc, "POST", "/enroll/v1/svid", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: wd}), pkcs10(tok2))
		return ok(statusOf(r1) == 400 && statusOf(r2) == 400 && problemTypeOf(r2) == "invalid-csr", "tampered: %d, P-224: %d", statusOf(r1), statusOf(r2))
	})
	p.check("enr-4", "Credential acquisition", "No authorization at all is rejected", "credential-provisioning §Precondition", func() (bool, string) {
		mis.cur = p.cur
		r, _ := mis.do(hc, "POST", "/enroll/v1/svid", csr, pkcs10(""))
		return ok(statusOf(r) == 401, "status %d", statusOf(r))
	})
	p.check("enr-5", "Credential acquisition", "Renewal: a new CSR authenticated with the current SVID is signed; the renewed SVID is accepted by the WM API",
		"identity-lifecycle §Operator Provisioning Playbook (renewal)", func() (bool, string) {
			mis.cur = p.cur
			if len(issued) == 0 {
				return false, "no SVID from enr-1"
			}
			tc := tls.Certificate{PrivateKey: devKey}
			for _, c := range issued {
				tc.Certificate = append(tc.Certificate, c.Raw)
			}
			rc := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: g.Cfg.ExternalHost, Certificates: []tls.Certificate{tc}}}}
			newKey, _ := spiffe.NewKey()
			csr2, _ := spiffe.NewCSR(newKey, ecl.SPIFFEID)
			r, err := mis.do(rc, "POST", "/enroll/v1/svid", csr2, pkcs10(""))
			if err != nil || r.status != 201 {
				return false, fmt.Sprintf("renewal status %d", statusOf(r))
			}
			ch, _ := spiffe.ParseCertsPEM(r.body)
			kp, _ := tls.X509KeyPair(r.body, spiffe.KeyPEM(newKey))
			wc := g.mtlsClient(nil, nil)
			wc.Transport.(*http.Transport).TLSClientConfig.Certificates = []tls.Certificate{kp}
			r2, _ := p.do(wc, "GET", "/api/v1/deployments", nil, map[string]string{"Accept": margo.MediaManifestV1})
			return ok(ch[0].SerialNumber.Cmp(issued[0].SerialNumber) != 0 && statusOf(r2) == 200, "renewed serial %s, WM API status %d", ch[0].SerialNumber.Text(16), statusOf(r2))
		})
	return p.results
}

func statusOf(r *pr) int {
	if r == nil {
		return 0
	}
	return r.status
}

func problemTypeOf(r *pr) string {
	if r == nil {
		return ""
	}
	return problemType(r.body)
}
