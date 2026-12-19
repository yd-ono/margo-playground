// Package client implements the device-side Margo Workload Fleet Management
// Client: MIAF trust bootstrap, X.509-SVID mTLS, profile reporting, desired
// state polling and reconciliation bookkeeping, and deployment status reporting.
// On flightctl-managed devices the workloads are applied by the flightctl
// agent; this client observes them in the container runtime. When acting as a
// see-thru gateway it deploys workloads for its child targets itself.
package client

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/margo-demo/margo/pkg/margo"
	"github.com/margo-demo/margo/pkg/spiffe"
	"gopkg.in/yaml.v3"
)

type ChildTarget struct {
	ID          string           `yaml:"id" json:"id"`
	Vendor      string           `yaml:"vendor" json:"vendor"`
	Model       string           `yaml:"model" json:"model"`
	Serial      string           `yaml:"serial" json:"serial"`
	Cores       float64          `yaml:"cores" json:"cores"`
	MemoryGiB   float64          `yaml:"memoryGiB" json:"memoryGiB"`
	StorageGiB  float64          `yaml:"storageGiB" json:"storageGiB"`
	Peripherals []map[string]any `yaml:"peripherals" json:"peripherals"`
	Reachable   bool             `yaml:"reachable" json:"reachable"`
}

type Settings struct {
	PollingIntervalSeconds int `yaml:"pollingIntervalSeconds"`
	PollingWindows         []struct {
		Start string `yaml:"start"`
		End   string `yaml:"end"`
	} `yaml:"pollingWindows"`
	Downtime []struct {
		Start  time.Time `yaml:"start"`
		End    time.Time `yaml:"end"`
		Reason string    `yaml:"reason"`
	} `yaml:"downtime"`
	DeclaredPeripherals   []map[string]any `yaml:"declaredPeripherals"`
	DeclaredInterfaces    []string         `yaml:"declaredInterfaces"`
	Children              []ChildTarget    `yaml:"children"`
	GatewayHostsWorkloads bool             `yaml:"gatewayHostsWorkloads"`
}

type Config struct {
	ClientID         string   `yaml:"clientId"`
	WorkloadTargetID string   `yaml:"workloadTargetId"`
	Role             string   `yaml:"role"`
	WFMURL           string   `yaml:"wfmUrl"`
	DiscoveryURL     string   `yaml:"discoveryUrl"`
	TrustDomain      string   `yaml:"trustDomain"`
	SVIDCert         string   `yaml:"svidCert"`
	SVIDKey          string   `yaml:"svidKey"`
	InitialTrust     string   `yaml:"initialTrust"`
	StateDir         string   `yaml:"stateDir"`
	RegistryHost     string   `yaml:"registryHost"`
	Settings         Settings `yaml:"settings"`
	FlightctlManaged bool     `yaml:"flightctlManaged"`
	OTLPEndpoint     string   `yaml:"otlpEndpoint"`

	// MIAF provisioning inputs (documented provisioning interface: this file)
	AcquisitionMode string `yaml:"acquisitionMode"`
	EnrollmentURL   string `yaml:"enrollmentUrl"`
	EnrollmentToken string `yaml:"enrollmentToken"`
	// Zero-touch onboarding (vendor extension, see gateway ztp.go): the device
	// manufacturer's credential (IDevID) installed at the factory. With it the
	// device needs no per-device provisioning: clientId may be empty and is
	// taken from the SPIFFE ID the WFM issues.
	IDevIDCert          string    `yaml:"idevidCert,omitempty"`
	IDevIDKey           string    `yaml:"idevidKey,omitempty"`
	CSRPath             string    `yaml:"csrPath"`
	ImportChain         string    `yaml:"importChain"`
	TrustBundle         string    `yaml:"trustBundle"`
	TrustBundleURI      string    `yaml:"trustBundleUri"`
	RenewAfter          time.Time `yaml:"renewAfter"`
	BundleMaxRefreshSec int       `yaml:"bundleMaxRefreshSeconds"`
	BundleStaleSec      int       `yaml:"bundleStaleThresholdSeconds"`
}

// DepState is the client's local record of one deployment it has adopted.
type DepState struct {
	ID             string                       `json:"id"`
	Digest         string                       `json:"digest"`
	AdoptedVersion uint64                       `json:"adoptedVersion"`
	Doc            *margo.ApplicationDeployment `json:"doc"`
	Removing       bool                         `json:"removing"`
	AdoptedAt      time.Time                    `json:"adoptedAt"`
	LastReported   string                       `json:"lastReported"`
	TargetDevice   string                       `json:"targetDevice"` // resolved child for gateway deployments
	ChildError     *margo.StatusError           `json:"childError,omitempty"`
	Applied        bool                         `json:"applied"`
}

// Persisted is the durable client state (manifestVersion + ETag survive restarts).
type Persisted struct {
	ManifestVersion uint64               `json:"manifestVersion"`
	ETag            string               `json:"etag"`
	Deployments     map[string]*DepState `json:"deployments"`
	BundleSequence  uint64               `json:"bundleSequence"`
	ProfileHash     map[string]string    `json:"profileHash"`
	ProfileSig      map[string]string    `json:"profileSig,omitempty"` // hash without free memory/storage
	// standalone mode
	Ext             *ExtConfig `json:"ext,omitempty"` // last client-config extension document
	ExtETag         string     `json:"extEtag,omitempty"`
	OtelK8sRevision string     `json:"otelK8sRevision,omitempty"`
}

type Client struct {
	cfgPath        string
	cfg            Config
	cfgMtime       time.Time
	state          Persisted
	mu             sync.Mutex
	anchors        []*x509.Certificate
	bundleAt       time.Time
	refresh        time.Duration
	nextBundle     time.Time
	bundleFails    int
	staleSignalled bool
	lastEnroll     time.Time
	http           *http.Client
	svidMod        time.Time
	backoff        time.Duration
	notBefore      time.Time
	metrics        map[string]float64
	rt             *Runtime
}

func New(cfgPath string) *Client {
	return &Client{cfgPath: cfgPath, metrics: map[string]float64{}, backoff: 0}
}

func (c *Client) logf(format string, a ...interface{}) {
	log.Printf("[margo-wfm-client] "+format, a...)
}

// security logs a MIAF security event.
func (c *Client) security(event string, a ...interface{}) {
	log.Printf("[SECURITY] client=%s event=%s", c.cfg.ClientID, fmt.Sprintf(event, a...))
}

func (c *Client) loadConfig() error {
	st, err := os.Stat(c.cfgPath)
	if err != nil {
		return err
	}
	if !st.ModTime().After(c.cfgMtime) {
		return nil
	}
	b, err := os.ReadFile(c.cfgPath)
	if err != nil {
		return err
	}
	var cfg Config
	if err := yaml.Unmarshal(b, &cfg); err != nil {
		return err
	}
	if cfg.Settings.PollingIntervalSeconds <= 0 {
		cfg.Settings.PollingIntervalSeconds = 15
	}
	adoptIdentity(&cfg)
	if cfg.WorkloadTargetID == "" {
		// the client's own Workload Target is named after the client unless configured
		cfg.WorkloadTargetID = cfg.ClientID
	}
	c.cfg = cfg
	c.cfgMtime = st.ModTime()
	c.logf("configuration loaded: client=%s role=%s wfm=%s poll=%ds windows=%d downtime=%d", cfg.ClientID, cfg.Role, cfg.WFMURL,
		cfg.Settings.PollingIntervalSeconds, len(cfg.Settings.PollingWindows), len(cfg.Settings.Downtime))
	return nil
}

func (c *Client) statePath() string { return filepath.Join(c.cfg.StateDir, "client-state.json") }

func (c *Client) loadState() {
	c.state = Persisted{Deployments: map[string]*DepState{}, ProfileHash: map[string]string{}}
	if b, err := os.ReadFile(c.statePath()); err == nil {
		_ = json.Unmarshal(margo.UpgradeStoredJSON(b), &c.state)
	}
	if c.state.Deployments == nil {
		c.state.Deployments = map[string]*DepState{}
	}
	if c.state.ProfileHash == nil {
		c.state.ProfileHash = map[string]string{}
	}
}

func (c *Client) saveState() {
	b, _ := json.MarshalIndent(&c.state, "", " ")
	_ = os.MkdirAll(c.cfg.StateDir, 0o700)
	tmp := c.statePath() + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, c.statePath())
	}
}

// ---------------------------------------------------------------------------
// Trust bootstrap: discovery document + SPIFFE bundle (MIAF)
// ---------------------------------------------------------------------------

func (c *Client) initialTrustClient() (*http.Client, error) {
	b, err := os.ReadFile(c.cfg.InitialTrust)
	if err != nil {
		return nil, fmt.Errorf("no initial-trust anchor: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(b) {
		return nil, errors.New("initial-trust anchor is not a PEM certificate")
	}
	tc := &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12,
		GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
			if cert, err := tls.LoadX509KeyPair(c.cfg.SVIDCert, c.cfg.SVIDKey); err == nil {
				if leaf, err := x509.ParseCertificate(cert.Certificate[0]); err == nil && time.Now().Before(leaf.NotAfter) {
					return &cert, nil
				}
			}
			if c.cfg.IDevIDCert != "" { // zero-touch onboarding: the manufacturer credential
				if cert, err := tls.LoadX509KeyPair(c.cfg.IDevIDCert, c.cfg.IDevIDKey); err == nil {
					return &cert, nil
				}
			}
			return &tls.Certificate{}, nil
		}}
	return &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{TLSClientConfig: tc},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Host != via[0].URL.Host {
				return errors.New("redirect to another origin rejected")
			}
			return nil
		}}, nil
}

func (c *Client) refreshBundle(force bool) error {
	if len(c.anchors) == 0 {
		c.loadStaticBundle()
	}
	c.checkBundleAge()
	if !force && len(c.anchors) > 0 && time.Now().Before(c.nextBundle) {
		return nil
	}
	err := c.fetchBundle()
	if err != nil {
		// retry after a random delay growing exponentially up to the refresh interval
		c.bundleFails++
		max := c.refreshInterval()
		d := 10 * time.Second << min(c.bundleFails, 10)
		if d > max {
			d = max
		}
		c.nextBundle = time.Now().Add(time.Duration(rand.Int63n(int64(d)) + int64(time.Second)))
		return err
	}
	c.bundleFails = 0
	// next refresh at a random point between 90% and 100% of the interval
	iv := c.refreshInterval()
	c.nextBundle = time.Now().Add(iv*9/10 + time.Duration(rand.Int63n(int64(iv/10)+1)))
	return nil
}

// refreshInterval = min(spiffe_refresh_hint, operator maximum).
func (c *Client) refreshInterval() time.Duration {
	max := time.Duration(c.cfg.BundleMaxRefreshSec) * time.Second
	if max <= 0 {
		max = time.Hour
	}
	if c.refresh > 0 && c.refresh < max {
		return c.refresh
	}
	return max
}

// loadStaticBundle accepts the statically supplied Trust Bundle (provisioning
// input), or the locally cached one, until a retrieval succeeds.
func (c *Client) loadStaticBundle() {
	for _, p := range []string{filepath.Join(c.cfg.StateDir, "trust-bundle.json"), c.cfg.TrustBundle} {
		if p == "" {
			continue
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if err := c.acceptBundle(raw, "static:"+p); err == nil {
			return
		}
	}
}

func (c *Client) checkBundleAge() {
	if c.bundleAt.IsZero() || c.cfg.BundleStaleSec <= 0 {
		return
	}
	age := time.Since(c.bundleAt)
	c.metrics["trust_bundle_age_seconds"] = age.Seconds()
	stale := age > time.Duration(c.cfg.BundleStaleSec)*time.Second
	if stale {
		c.metrics["trust_bundle_stale"] = 1
		if !c.staleSignalled {
			c.security("trust-bundle-stale age=%s threshold=%ds (still validating against the cached bundle)", age.Round(time.Second), c.cfg.BundleStaleSec)
			c.staleSignalled = true
		}
	} else {
		c.metrics["trust_bundle_stale"] = 0
		c.staleSignalled = false
	}
}

func (c *Client) fetchBundle() error {
	hc, err := c.initialTrustClient()
	if err != nil {
		return err
	}
	bundleURI := c.cfg.TrustBundleURI
	if c.cfg.DiscoveryURL != "" {
		resp, err := hc.Get(c.cfg.DiscoveryURL)
		if err != nil {
			return fmt.Errorf("discovery: %w", err)
		}
		var doc struct {
			TrustDomain    string `json:"trustDomain"`
			TrustBundleURI string `json:"trustBundleUri"`
		}
		err = json.NewDecoder(resp.Body).Decode(&doc)
		resp.Body.Close()
		if err != nil {
			return fmt.Errorf("discovery document: %w", err)
		}
		if doc.TrustDomain != c.cfg.TrustDomain {
			return fmt.Errorf("discovery trustDomain %q does not match own SPIFFE ID trust domain %q", doc.TrustDomain, c.cfg.TrustDomain)
		}
		bu, err := url.Parse(doc.TrustBundleURI)
		if err != nil || bu.Scheme != "https" {
			return fmt.Errorf("trustBundleUri MUST be an absolute https URL")
		}
		du, _ := url.Parse(c.cfg.DiscoveryURL)
		if bu.Host != du.Host {
			return fmt.Errorf("trustBundleUri origin differs from the discovery document origin")
		}
		bundleURI = doc.TrustBundleURI
	}
	if bundleURI == "" {
		return errors.New("neither a discovery document URL nor trustBundleUri is configured")
	}
	resp, err := hc.Get(bundleURI)
	if err != nil {
		return fmt.Errorf("bundle: %w", err)
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("bundle: HTTP %d", resp.StatusCode)
	}
	return c.acceptBundle(raw, bundleURI)
}

func (c *Client) acceptBundle(raw []byte, src string) error {
	b, anchors, err := spiffe.AnchorsFromBundle(raw)
	if err != nil {
		c.security("trust-bundle-rejected source=%s reason=%q", src, err.Error())
		return err // keep validating against the current bundle
	}
	static := strings.HasPrefix(src, "static:")
	if c.state.BundleSequence > 0 && !static {
		if b.Sequence == 0 {
			c.security("trust-bundle-sequence-missing previous=%d", c.state.BundleSequence)
		} else if b.Sequence < c.state.BundleSequence {
			c.security("trust-bundle-sequence-regression previous=%d received=%d", c.state.BundleSequence, b.Sequence)
		}
	}
	changed := len(anchors) != len(c.anchors) || b.Sequence != c.state.BundleSequence
	c.anchors = anchors // replace, never merge
	c.state.BundleSequence = b.Sequence
	c.bundleAt = time.Now()
	c.refresh = time.Duration(b.RefreshHint) * time.Second
	c.metrics["trust_bundle_sequence"] = float64(b.Sequence)
	c.metrics["trust_bundle_anchors"] = float64(len(anchors))
	if !static {
		_ = os.MkdirAll(c.cfg.StateDir, 0o700)
		_ = os.WriteFile(filepath.Join(c.cfg.StateDir, "trust-bundle.json"), raw, 0o600)
	}
	if changed {
		names := make([]string, 0, len(anchors))
		for _, a := range anchors {
			names = append(names, a.Subject.CommonName)
		}
		c.logf("trust bundle accepted from %s: %d anchor(s) %q, spiffe_sequence=%d, refresh=%s", src, len(anchors), names, b.Sequence, c.refreshInterval())
	}
	return nil
}

// wfmClient builds the mTLS client (reloaded when the SVID file changes).
func (c *Client) wfmClient() (*http.Client, error) {
	st, err := os.Stat(c.cfg.SVIDCert)
	if err != nil {
		return nil, err
	}
	if c.http != nil && !st.ModTime().After(c.svidMod) {
		return c.http, nil
	}
	cert, err := tls.LoadX509KeyPair(c.cfg.SVIDCert, c.cfg.SVIDKey)
	if err != nil {
		return nil, err
	}
	leaf, _ := x509.ParseCertificate(cert.Certificate[0])
	if leaf == nil || len(leaf.URIs) != 1 {
		return nil, errors.New("own SVID has no SPIFFE ID")
	}
	td, wfmID, _, err := spiffe.ParseClientID(leaf.URIs[0].String())
	if err != nil {
		return nil, err
	}
	expected := spiffe.WFMID(td, wfmID) // the WFM a client may talk to is fixed by its own SVID
	if time.Now().After(leaf.NotAfter) {
		return nil, fmt.Errorf("own SVID expired at %s", leaf.NotAfter)
	}
	tc := &tls.Config{
		MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert}, NextProtos: []string{"http/1.1"},
		InsecureSkipVerify: true, // DNS name matching does not apply; the SPIFFE ID is verified below
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			id, _, err := spiffe.VerifySVID(raw, c.anchors, td)
			if err != nil {
				return err
			}
			if id != expected {
				return fmt.Errorf("WFM SPIFFE ID %s is not the expected %s", id, expected)
			}
			return nil
		},
	}
	c.http = &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{TLSClientConfig: tc, ForceAttemptHTTP2: false,
		MaxIdleConns: 4, IdleConnTimeout: 5 * time.Minute}}
	c.svidMod = st.ModTime()
	c.logf("mTLS client ready: %s -> %s (SVID expires %s)", leaf.URIs[0], expected, leaf.NotAfter.Format(time.RFC3339))
	return c.http, nil
}

// ---------------------------------------------------------------------------
// HTTP with Margo retry semantics
// ---------------------------------------------------------------------------

type apiErr struct {
	status  int
	problem margo.Problem
	retry   time.Duration
}

func (e *apiErr) Error() string {
	return fmt.Sprintf("HTTP %d %s: %s", e.status, e.problem.Type, e.problem.Detail)
}

func (c *Client) call(method, path string, body []byte, hdr map[string]string) (*http.Response, []byte, error) {
	hc, err := c.wfmClient()
	if err != nil {
		return nil, nil, err
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, _ := http.NewRequest(method, strings.TrimSuffix(c.cfg.WFMURL, "/")+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if resp.Header.Get("Content-Encoding") == "gzip" { // digests are computed over the decoded body
		if zr, err := gzip.NewReader(bytes.NewReader(b)); err == nil {
			if d, err := io.ReadAll(zr); err == nil {
				b = d
			}
		}
	}
	if resp.StatusCode >= 400 {
		e := &apiErr{status: resp.StatusCode}
		_ = json.Unmarshal(b, &e.problem)
		if ra := resp.Header.Get("Retry-After"); ra != "" {
			if s, err := strconv.Atoi(ra); err == nil {
				e.retry = time.Duration(s) * time.Second
			}
		}
		return resp, b, e
	}
	return resp, b, nil
}

// decommission: a zero-touch device whose WFM client record was removed (for
// example by the demo reset) goes back to its factory state: its applications are
// removed, its Margo identity (SVID) is discarded, and it onboards again with the
// manufacturer credential (IDevID), appearing as an unclaimed device at the WFM.
func (c *Client) decommission() {
	c.logf("this device was removed from the WFM: removing its applications and returning to zero-touch onboarding")
	for id, st := range c.state.Deployments {
		if !st.Removing && st.Doc != nil {
			st.Removing = true
			c.rt.Remove(st)
		}
		delete(c.state.Deployments, id)
	}
	c.state.ManifestVersion, c.state.ETag = 0, ""
	c.state.Ext = nil // WFM-managed settings (and any SVID chain they carry) belonged to the old identity
	c.state.ProfileHash, c.state.ProfileSig = map[string]string{}, map[string]string{}
	c.saveState()
	_ = os.Remove(c.cfg.SVIDCert)
	if c.cfg.ImportChain != "" { // an imported chain would bring the old identity back
		_ = os.Remove(c.cfg.ImportChain)
	}
	c.cfg.ClientID = ""
	c.lastEnroll = time.Time{}
	c.metrics["manifest_version"] = 0
}

// handleFailure applies Retry-After / retryable / backoffStrategy.
func (c *Client) handleFailure(err error) {
	c.metrics["errors_total"]++
	if c.inDowntime() {
		return // communication errors are ignored during a known downtime
	}
	var ae *apiErr
	if errors.As(err, &ae) {
		retryable := ae.problem.Retryable != nil && *ae.problem.Retryable
		if !retryable {
			if ae.status == 403 {
				if c.cfg.IDevIDCert != "" && strings.Contains(ae.problem.Detail, "not in the accepted-client policy") {
					c.decommission()
					return
				}
				c.logf("not authorized by the WFM (%s); deployed workloads are kept running", ae.problem.Detail)
				c.notBefore = time.Now().Add(60 * time.Second)
			}
			return
		}
		wait := ae.retry
		if ae.problem.BackoffStrategy == "exponential" {
			if c.backoff == 0 {
				c.backoff = wait
			} else {
				c.backoff *= 2
			}
			if c.backoff > 10*time.Minute {
				c.backoff = 10 * time.Minute
			}
			if c.backoff > wait {
				wait = c.backoff
			}
		}
		c.notBefore = time.Now().Add(wait)
		c.logf("WFM answered %d (retryable, %s); not retrying before %s", ae.status, ae.problem.BackoffStrategy, c.notBefore.Format(time.TimeOnly))
		return
	}
	c.logf("communication error: %v (workloads keep running with the last applied desired state)", err)
}

// ---------------------------------------------------------------------------
// Extended downtime / polling schedule
// ---------------------------------------------------------------------------

func (c *Client) inDowntime() bool {
	now := time.Now()
	for _, d := range c.cfg.Settings.Downtime {
		if now.After(d.Start) && now.Before(d.End) {
			return true
		}
	}
	return false
}

func (c *Client) inPollingWindow() bool {
	if len(c.cfg.Settings.PollingWindows) == 0 {
		return true
	}
	now := time.Now().Format("15:04")
	for _, w := range c.cfg.Settings.PollingWindows {
		if w.Start <= w.End && now >= w.Start && now < w.End {
			return true
		}
		if w.Start > w.End && (now >= w.Start || now < w.End) {
			return true
		}
	}
	return false
}

// Run is the main loop.
func (c *Client) Run() {
	for {
		if err := c.loadConfig(); err == nil {
			break
		} else {
			c.logf("waiting for configuration %s: %v", c.cfgPath, err)
		}
		time.Sleep(5 * time.Second)
	}
	c.loadState()
	c.metrics["manifest_version"] = float64(c.state.ManifestVersion)
	c.rt = NewRuntime(c)
	c.applyExt()
	if c.standalone() {
		// make sure what was adopted before a restart is (still) installed
		for _, st := range c.state.Deployments {
			if st.Doc == nil || isDelegated(st) {
				continue
			}
			if st.Removing {
				go c.rt.removeHost(st)
			} else {
				c.rt.Adopt(st)
			}
		}
	}
	go c.metricsLoop()
	lastProfile := time.Time{}
	for {
		if c.loadConfig() == nil {
			c.applyExt() // WFM-managed settings stay on top of the provisioned file
		}
		interval := time.Duration(c.cfg.Settings.PollingIntervalSeconds) * time.Second
		if c.inDowntime() {
			c.metrics["downtime"] = 1
			c.logf("in configured downtime window: not communicating with the WFM")
			c.reportStatuses(false) // local bookkeeping only
			time.Sleep(interval)
			continue
		}
		if c.metrics["downtime"] == 1 {
			// back from an offline period: refresh the bundle promptly (randomized)
			c.nextBundle = time.Now().Add(time.Duration(rand.Int63n(int64(c.refreshInterval()/10) + 1)))
		}
		c.metrics["downtime"] = 0
		if err := c.refreshBundle(false); err != nil {
			c.logf("trust bundle unavailable: %v", err)
			if len(c.anchors) == 0 {
				time.Sleep(10 * time.Second)
				continue
			}
		}
		if err := c.ensureIdentity(); err != nil {
			c.logf("identity: %v", err)
			if _, statErr := os.Stat(c.cfg.SVIDCert); statErr != nil {
				time.Sleep(10 * time.Second)
				continue
			}
		}
		if c.cfg.ClientID == "" { // zero-touch: not onboarded yet
			time.Sleep(10 * time.Second)
			continue
		}
		if time.Now().Before(c.notBefore) {
			time.Sleep(time.Until(c.notBefore))
			continue
		}
		if c.standalone() {
			if err := c.syncExt(); err != nil {
				c.logf("client-config extension: %v", err)
			}
			c.applyPlatform()
		}
		if time.Since(lastProfile) > 5*time.Minute || c.profileChanged() {
			if err := c.reportProfiles(); err != nil {
				c.handleFailure(err)
			} else {
				lastProfile = time.Now()
			}
		}
		if c.inPollingWindow() {
			if err := c.poll(); err != nil {
				c.handleFailure(err)
			} else {
				c.backoff = 0
			}
		}
		c.reportStatuses(true)
		time.Sleep(interval)
	}
}

// ---------------------------------------------------------------------------
// Desired state
// ---------------------------------------------------------------------------

func (c *Client) poll() error {
	c.metrics["polls_total"]++
	hdr := map[string]string{"Accept": margo.MediaManifestV1}
	if c.state.ETag != "" {
		hdr["If-None-Match"] = c.state.ETag
	}
	resp, body, err := c.call("GET", "/api/v1/deployments", nil, hdr)
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusNotModified {
		return nil
	}
	etag := resp.Header.Get("ETag")
	if etag != `"`+margo.Digest(body)+`"` {
		c.security("manifest-etag-mismatch etag=%s", etag)
		return fmt.Errorf("manifest ETag does not match the body digest")
	}
	var m margo.StateManifest
	if err := json.Unmarshal(body, &m); err != nil {
		return err
	}
	if m.ManifestVersion <= c.state.ManifestVersion {
		c.security("manifest-rollback-rejected stored=%d received=%d", c.state.ManifestVersion, m.ManifestVersion)
		return fmt.Errorf("manifestVersion %d is not greater than %d", m.ManifestVersion, c.state.ManifestVersion)
	}
	for _, d := range m.Deployments {
		if !margo.ValidDigest(d.Digest) {
			c.security("unsupported-digest deployment=%s digest=%s", d.DeploymentID, d.Digest)
			return fmt.Errorf("unsupported digest algorithm")
		}
	}
	docs, err := c.fetchDeployments(&m)
	if err != nil {
		c.security("digest-verification-failed error=%q", err.Error())
		return err // abort, retain previous state
	}
	c.reconcile(&m, docs)
	c.state.ManifestVersion = m.ManifestVersion
	c.state.ETag = etag
	c.saveState()
	c.metrics["manifest_version"] = float64(m.ManifestVersion)
	c.logf("adopted state manifest v%d (%d deployments)", m.ManifestVersion, len(m.Deployments))
	return nil
}

// fetchDeployments retrieves ApplicationDeployment YAMLs, choosing the bundle
// for initial/major syncs and individual YAMLs for incremental updates.
func (c *Client) fetchDeployments(m *margo.StateManifest) (map[string][]byte, error) {
	out := map[string][]byte{}
	var changed []margo.DeploymentManifestRef
	for _, d := range m.Deployments {
		if cur, ok := c.state.Deployments[d.DeploymentID]; ok && cur.Digest == d.Digest && !cur.Removing {
			continue
		}
		changed = append(changed, d)
	}
	if len(changed) == 0 {
		return out, nil
	}
	useBundle := m.Bundle != nil && (len(c.state.Deployments) == 0 || len(changed)*2 > len(m.Deployments))
	if useBundle {
		_, body, err := c.call("GET", m.Bundle.URL, nil, nil)
		if err != nil {
			return nil, err
		}
		if margo.Digest(body) != m.Bundle.Digest {
			return nil, fmt.Errorf("bundle digest mismatch")
		}
		files, err := untar(body)
		if err != nil {
			return nil, err
		}
		if len(files) != len(m.Deployments) {
			return nil, fmt.Errorf("bundle MUST contain exactly the referenced deployments")
		}
		byDigest := map[string][]byte{}
		for _, f := range files {
			byDigest[margo.Digest(f)] = f
		}
		for _, d := range changed {
			b, ok := byDigest[d.Digest]
			if !ok {
				return nil, fmt.Errorf("bundle lacks deployment %s with digest %s", d.DeploymentID, d.Digest)
			}
			out[d.DeploymentID] = b
		}
		c.logf("retrieved %d deployment(s) via bundle %s", len(changed), m.Bundle.Digest[:19])
		return out, nil
	}
	for _, d := range changed {
		_, body, err := c.call("GET", d.URL, nil, map[string]string{"Accept-Encoding": "gzip"})
		if err != nil {
			return nil, err
		}
		if margo.Digest(body) != d.Digest {
			return nil, fmt.Errorf("deployment %s digest mismatch", d.DeploymentID)
		}
		out[d.DeploymentID] = body
	}
	c.logf("retrieved %d deployment(s) individually", len(changed))
	return out, nil
}

func untar(b []byte) ([][]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gz)
	var out [][]byte
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		data, _ := io.ReadAll(tr)
		out = append(out, data)
	}
	return out, nil
}

func (c *Client) reconcile(m *margo.StateManifest, docs map[string][]byte) {
	present := map[string]bool{}
	for _, d := range m.Deployments {
		present[d.DeploymentID] = true
		raw, changed := docs[d.DeploymentID]
		if !changed {
			continue
		}
		var prev *margo.ApplicationDeployment
		if cur := c.state.Deployments[d.DeploymentID]; cur != nil {
			prev = cur.Doc
		}
		var doc margo.ApplicationDeployment
		if err := yaml.Unmarshal(raw, &doc); err != nil || doc.ID != d.DeploymentID {
			c.logf("deployment %s: invalid ApplicationDeployment document", d.DeploymentID)
			continue
		}
		st := c.state.Deployments[d.DeploymentID]
		if st == nil {
			st = &DepState{ID: d.DeploymentID}
			c.state.Deployments[d.DeploymentID] = st
		}
		st.Doc, st.Digest, st.AdoptedVersion, st.Removing, st.AdoptedAt, st.Applied = &doc, d.Digest, m.ManifestVersion, false, time.Now(), false
		st.LastReported = ""
		if c.standalone() && prev != nil && !strings.Contains(prev.Metadata.WorkloadTargetID, "/") {
			go c.rt.retireComponents(st.ID, prev, &doc)
		}
		c.rt.Adopt(st)
	}
	for id, st := range c.state.Deployments {
		if !present[id] && !st.Removing {
			st.Removing = true
			st.LastReported = ""
			c.rt.Remove(st)
		}
	}
}

// ---------------------------------------------------------------------------
// Status
// ---------------------------------------------------------------------------

func (c *Client) reportStatuses(send bool) {
	ids := make([]string, 0, len(c.state.Deployments))
	for id := range c.state.Deployments {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	counts := map[string]float64{}
	for _, id := range ids {
		st := c.state.Deployments[id]
		s := c.rt.Observe(st)
		counts[s.Status.State]++
		key := s.Status.State
		for _, cs := range s.Components {
			key += "|" + cs.Name + "=" + cs.State
		}
		if s.Status.Error != nil {
			key += "|" + s.Status.Error.Code
		}
		if !send || key == st.LastReported {
			continue
		}
		body, _ := json.Marshal(s)
		_, _, err := c.call("POST", "/api/v1/deployments/"+id+"/status", body, nil)
		if err != nil {
			var ae *apiErr
			if errors.As(err, &ae) && ae.status >= 400 && ae.status < 500 && (ae.problem.Retryable == nil || !*ae.problem.Retryable) && ae.status != 403 && ae.status != 429 {
				// Non-retryable rejection of this one report (RFC 9457 retryable: false):
				// do not resend it and do not let it block the other deployments.
				c.metrics["errors_total"]++
				c.logf("status for %s rejected by the WFM (%d, not retryable): %s", id[:8], ae.status, ae.problem.Detail)
				st.LastReported = key
				if st.Removing && (s.Status.State == margo.StateRemoved || ae.status == 404 || ae.status == 422) {
					delete(c.state.Deployments, id) // the WFM no longer knows it: forget it
				}
				c.saveState()
				continue
			}
			c.handleFailure(err)
			return
		}
		c.logf("status reported: %s %s (adoptedManifestVersion=%d)", id[:8], key, s.AdoptedManifestVersion)
		st.LastReported = key
		if st.Removing && s.Status.State == margo.StateRemoved {
			delete(c.state.Deployments, id)
		}
		c.saveState()
	}
	for _, s := range []string{"pending", "installing", "installed", "failed", "removing", "removed"} {
		c.metrics["deployments_"+s] = counts[s]
	}
}
