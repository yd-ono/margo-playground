package gateway

// Zero-touch device onboarding (vendor extension, standalone mode)
//
// MIAF (credential-provisioning §Identity Layers) defines the consumption
// layer (installed / enrolled acquisition) and leaves the bootstrap layer to
// "direct placement: operator-delivered or pre-installed when the device or
// its software image is built"; protocols that onboard a device from a
// manufacturer-installed credential (FDO, BRSKI, ...) are "not specified yet".
//
// This file implements that missing layer for the demo, on top of the
// specified enrolled mode (PKCS#10 round-trip at POST /enroll/v1/svid):
//
//   - device manufacturer: installs an IDevID (X.509 device certificate, the
//     serial number in the subject) at the factory, issued by its own CA;
//   - plant operator: trusts the manufacturer's CA and claims the devices it
//     bought by serial number (with name, role and labels such as site/line) —
//     or lets devices of a trusted manufacturer be claimed automatically;
//   - device: ships with a generic software image (the WFM's public endpoints
//     and initial-trust anchor, nothing device-specific). On first boot the
//     Margo WFM client presents its IDevID as TLS client certificate together
//     with its CSR; the MIS verifies the IDevID, finds the claim, creates the
//     accepted-client policy entry and returns the X.509-SVID. The client
//     learns its name from the SPIFFE ID. Nobody touches the device.

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/margo-demo/margo/pkg/margo"
	"github.com/margo-demo/margo/pkg/spiffe"
)

// Manufacturer is a device manufacturer CA the operator trusts for onboarding.
type Manufacturer struct {
	ID            string            `json:"id"` // fingerprint prefix of the CA certificate
	Name          string            `json:"name"`
	CertPEM       string            `json:"certPem"`
	AutoClaim     bool              `json:"autoClaim"`               // accept every device of this manufacturer
	ClientPrefix  string            `json:"clientPrefix,omitempty"`  // name for auto-claimed devices: <prefix><serial>
	DefaultLabels map[string]string `json:"defaultLabels,omitempty"` // labels of auto-claimed devices
	AddedAt       time.Time         `json:"addedAt"`
}

// DeviceClaim is a device the operator expects (bought), by manufacturer + serial.
type DeviceClaim struct {
	Key          string            `json:"key"` // manufacturer|serial
	Manufacturer string            `json:"manufacturer"`
	Serial       string            `json:"serial"`
	ClientID     string            `json:"clientId"`
	Role         string            `json:"role"`
	Labels       map[string]string `json:"labels,omitempty"`
	Source       string            `json:"source"` // operator | auto
	Status       string            `json:"status"` // claimed | onboarded
	ClaimedAt    time.Time         `json:"claimedAt"`
	OnboardedAt  time.Time         `json:"onboardedAt,omitempty"`
}

// OnboardAttempt records a device with a valid IDevID that is not claimed yet.
type OnboardAttempt struct {
	Key          string    `json:"key"`
	Manufacturer string    `json:"manufacturer"`
	Serial       string    `json:"serial"`
	Subject      string    `json:"subject"`
	From         string    `json:"from,omitempty"`
	First        time.Time `json:"first"`
	Last         time.Time `json:"last"`
	Count        int       `json:"count"`
}

// ZTPIdentity is recorded on a client that onboarded zero-touch.
type ZTPIdentity struct {
	Manufacturer string    `json:"manufacturer"`
	Serial       string    `json:"serial"`
	OnboardedAt  time.Time `json:"onboardedAt"`
}

func claimKey(mfr, serial string) string { return mfr + "|" + serial }

var nonName = regexp.MustCompile(`[^a-z0-9._-]+`)

func clientNameFor(prefix, serial string) string {
	n := nonName.ReplaceAllString(strings.ToLower(prefix+serial), "-")
	return strings.Trim(n, "-.")
}

// verifyIDevID checks a presented certificate chain against the trusted
// manufacturer CAs and returns the manufacturer and the device serial number.
func (g *Gateway) verifyIDevIDLocked(peer []*x509.Certificate) (*Manufacturer, string, error) {
	leaf := peer[0]
	inter := x509.NewCertPool()
	for _, c := range peer[1:] {
		inter.AddCert(c)
	}
	for _, m := range g.Store.S.Manufacturers {
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM([]byte(m.CertPEM)) {
			continue
		}
		if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, Intermediates: inter, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
			continue
		}
		serial := leaf.Subject.SerialNumber
		if serial == "" {
			return nil, "", fmt.Errorf("the device certificate carries no serial number")
		}
		return m, serial, nil
	}
	return nil, "", fmt.Errorf("the certificate is neither an SVID of this trust domain nor a device certificate of a trusted manufacturer")
}

// ztpOnboardLocked resolves the claim of a device that presented its IDevID
// and returns the (new or existing) client record to issue the SVID to.
func (g *Gateway) ztpOnboardLocked(peer []*x509.Certificate, from string) (*ClientRecord, error) {
	m, serial, err := g.verifyIDevIDLocked(peer)
	if err != nil {
		return nil, &enrollError{401, "not-authenticated", "Not Authenticated", err.Error()}
	}
	if !g.Standalone() {
		return nil, &enrollError{409, "not-supported", "Zero-touch onboarding not available",
			"flightctl mode: devices onboard through flightctl enrollment (auto-approval)"}
	}
	k := claimKey(m.ID, serial)
	c := g.Store.S.Claims[k]
	if c == nil && m.AutoClaim {
		c = &DeviceClaim{Key: k, Manufacturer: m.ID, Serial: serial, ClientID: clientNameFor(m.ClientPrefix, serial),
			Role: "device", Labels: copyLabels(m.DefaultLabels), Source: "auto", Status: "claimed", ClaimedAt: time.Now()}
		g.Store.S.Claims[k] = c
	}
	if c == nil {
		a := g.Store.S.Attempts[k]
		if a == nil {
			a = &OnboardAttempt{Key: k, Manufacturer: m.ID, Serial: serial, Subject: peer[0].Subject.String(), First: time.Now()}
			g.Store.S.Attempts[k] = a
		}
		a.Last, a.From = time.Now(), from
		a.Count++
		_ = g.Store.SaveLocked()
		return nil, &enrollError{403, "device-not-claimed", "Device Not Claimed",
			fmt.Sprintf("device %s (serial %s) is not claimed by the operator of this WFM", m.Name, serial)}
	}
	cl := g.Store.S.Clients[c.ClientID]
	if cl != nil && (cl.ZTP == nil || cl.ZTP.Manufacturer != m.ID || cl.ZTP.Serial != serial) && cl.SPIFFEID != "" {
		return nil, &enrollError{409, "client-id-conflict", "Client ID Conflict", "client id " + c.ClientID + " is already used by another device"}
	}
	if cl == nil {
		cl = &ClientRecord{ClientID: c.ClientID, CreatedAt: time.Now(), Settings: defaultSettings(c.Role)}
		g.Store.S.Clients[c.ClientID] = cl
	}
	cl.SPIFFEID = spiffe.ClientID(g.Cfg.TrustDomain, g.Cfg.WFMID, c.ClientID)
	cl.Status = "active"
	cl.Role = c.Role
	cl.FlightctlDevice = ""
	cl.AcquisitionMode = ModeEnrolled
	// the claim's labels are the initial labels of a device onboarded for the first
	// time; a device onboarding again (mode switch, reinstall) keeps the operator's
	cl.Labels = registrationLabels(cl.Labels, map[string]string{"margo.org/client-id": c.ClientID,
		"margo.org/role": c.Role, "margo.org/onboarding": "zero-touch"}, c.Labels)
	cl.ZTP = &ZTPIdentity{Manufacturer: m.ID, Serial: serial, OnboardedAt: time.Now()}
	if c.Status != "onboarded" {
		c.Status, c.OnboardedAt = "onboarded", time.Now()
	}
	delete(g.Store.S.Attempts, k)
	g.recomputeManifestLocked(cl.ClientID)
	g.Events.Add(Event{Channel: "mis", Client: cl.ClientID, Method: "ZTP", Path: "/enroll/v1/svid",
		Summary: fmt.Sprintf("zero-touch onboarding: %s serial %s → WFM client %s (claim by %s)", m.Name, serial, cl.ClientID, c.Source)})
	return cl, nil
}

func copyLabels(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	o := make(map[string]string, len(m))
	for k, v := range m {
		o[k] = v
	}
	return o
}

// ---------------------------------------------------------------------------
// north-bound API
// ---------------------------------------------------------------------------

func (g *Gateway) apiZTP(w http.ResponseWriter, r *http.Request) error {
	g.Store.RLock()
	defer g.Store.RUnlock()
	ms := []*Manufacturer{}
	for _, m := range g.Store.S.Manufacturers {
		ms = append(ms, m)
	}
	sort.Slice(ms, func(i, j int) bool { return ms[i].Name < ms[j].Name })
	cs := []*DeviceClaim{}
	for _, c := range g.Store.S.Claims {
		cs = append(cs, c)
	}
	sort.Slice(cs, func(i, j int) bool { return cs[i].ClientID < cs[j].ClientID })
	as := []*OnboardAttempt{}
	for _, a := range g.Store.S.Attempts {
		as = append(as, a)
	}
	sort.Slice(as, func(i, j int) bool { return as[i].Last.After(as[j].Last) })
	writeJSON(w, 200, map[string]interface{}{"available": g.Standalone(), "manufacturers": ms, "claims": cs, "attempts": as,
		"enrollmentUrl": fmt.Sprintf("https://%s:%d/enroll/v1/svid", g.Cfg.ExternalHost, g.Cfg.MISPort)})
	return nil
}

func (g *Gateway) apiAddManufacturer(w http.ResponseWriter, r *http.Request) error {
	var req Manufacturer
	if err := readJSON(r, &req); err != nil {
		return err
	}
	certs, err := spiffe.ParseCertsPEM([]byte(req.CertPEM))
	if err != nil || len(certs) == 0 || !certs[0].IsCA {
		return &APIError{Status: 422, Msg: "certPem MUST be the PEM certificate of the manufacturer's CA"}
	}
	req.ID = fingerprint16(certs[0].Raw)
	if req.Name == "" {
		req.Name = certs[0].Subject.CommonName
	}
	req.AddedAt = time.Now()
	g.Store.Lock()
	if old := g.Store.S.Manufacturers[req.ID]; old != nil { // re-import keeps the operator's settings
		req.AddedAt = old.AddedAt
		if !req.AutoClaim {
			req.AutoClaim = old.AutoClaim
		}
		if req.ClientPrefix == "" {
			req.ClientPrefix = old.ClientPrefix
		}
		if req.DefaultLabels == nil {
			req.DefaultLabels = old.DefaultLabels
		}
	}
	g.Store.S.Manufacturers[req.ID] = &req
	_ = g.Store.SaveLocked()
	g.Store.Unlock()
	g.Events.Add(Event{Channel: "gateway", Summary: "trusted device manufacturer added for zero-touch onboarding: " + req.Name})
	writeJSON(w, 200, req)
	return nil
}

func (g *Gateway) apiUpdateManufacturer(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		AutoClaim     *bool             `json:"autoClaim"`
		ClientPrefix  *string           `json:"clientPrefix"`
		DefaultLabels map[string]string `json:"defaultLabels"`
	}
	if err := readJSON(r, &req); err != nil {
		return err
	}
	g.Store.Lock()
	defer g.Store.Unlock()
	m := g.Store.S.Manufacturers[r.PathValue("id")]
	if m == nil {
		return &APIError{Status: 404, Msg: "unknown manufacturer"}
	}
	if req.AutoClaim != nil {
		m.AutoClaim = *req.AutoClaim
	}
	if req.ClientPrefix != nil {
		m.ClientPrefix = *req.ClientPrefix
	}
	if req.DefaultLabels != nil {
		m.DefaultLabels = req.DefaultLabels
	}
	_ = g.Store.SaveLocked()
	writeJSON(w, 200, m)
	return nil
}

func (g *Gateway) apiDeleteManufacturer(w http.ResponseWriter, r *http.Request) error {
	g.Store.Lock()
	delete(g.Store.S.Manufacturers, r.PathValue("id"))
	_ = g.Store.SaveLocked()
	g.Store.Unlock()
	w.WriteHeader(204)
	return nil
}

type claimReq struct {
	Manufacturer string            `json:"manufacturer"`
	Serials      []string          `json:"serials"`
	ClientID     string            `json:"clientId"`     // single device
	ClientPrefix string            `json:"clientPrefix"` // bulk: <prefix><serial>
	Role         string            `json:"role"`
	Labels       map[string]string `json:"labels"`
}

// apiClaim (POST /wfm/v1/ztp/claims) claims devices by serial number.
func (g *Gateway) apiClaim(w http.ResponseWriter, r *http.Request) error {
	var req claimReq
	if err := readJSON(r, &req); err != nil {
		return err
	}
	if req.Role == "" {
		req.Role = "device"
	}
	if req.Role != "device" && req.Role != "gateway" {
		return &APIError{Status: 422, Msg: "role MUST be device or gateway"}
	}
	var serials []string
	for _, s := range req.Serials {
		if s = strings.TrimSpace(s); s != "" {
			serials = append(serials, s)
		}
	}
	if len(serials) == 0 {
		return &APIError{Status: 422, Msg: "serials MUST list at least one serial number"}
	}
	if req.ClientID != "" && len(serials) > 1 {
		return &APIError{Status: 422, Msg: "clientId names a single device; use clientPrefix for several"}
	}
	g.Store.Lock()
	defer g.Store.Unlock()
	if g.Store.S.Manufacturers[req.Manufacturer] == nil {
		return &APIError{Status: 422, Msg: "manufacturer MUST be a trusted manufacturer id"}
	}
	out := []*DeviceClaim{}
	for _, s := range serials {
		id := req.ClientID
		if id == "" {
			id = clientNameFor(req.ClientPrefix, s)
		}
		if !spiffe.ValidSegment(id) || !margo.ValidWorkloadTargetID(id) {
			return &APIError{Status: 422, Msg: "invalid client id " + id}
		}
		k := claimKey(req.Manufacturer, s)
		c := &DeviceClaim{Key: k, Manufacturer: req.Manufacturer, Serial: s, ClientID: id, Role: req.Role, Labels: copyLabels(req.Labels),
			Source: "operator", Status: "claimed", ClaimedAt: time.Now()}
		if old := g.Store.S.Claims[k]; old != nil && old.Status == "onboarded" {
			c.Status, c.OnboardedAt = old.Status, old.OnboardedAt
			if cl := g.Store.S.Clients[old.ClientID]; cl != nil && old.ClientID == id { // relabel an onboarded device
				for lk, lv := range req.Labels {
					cl.Labels[lk] = lv
				}
			}
		}
		g.Store.S.Claims[k] = c
		out = append(out, c)
	}
	_ = g.Store.SaveLocked()
	g.Events.Add(Event{Channel: "gateway", Summary: fmt.Sprintf("%d device(s) claimed for zero-touch onboarding", len(out))})
	writeJSON(w, 200, out)
	return nil
}

func (g *Gateway) apiDeleteClaim(w http.ResponseWriter, r *http.Request) error {
	g.Store.Lock()
	delete(g.Store.S.Claims, r.PathValue("key"))
	delete(g.Store.S.Attempts, r.PathValue("key"))
	_ = g.Store.SaveLocked()
	g.Store.Unlock()
	w.WriteHeader(204)
	return nil
}

// apiZTPImage (GET /wfm/v1/ztp/image) is the generic device software image
// setup: the same for every device (no token, no name). Together with the
// IDevID installed at the factory it is all a device needs to onboard itself.
func (g *Gateway) apiZTPImage(w http.ResponseWriter, r *http.Request) error {
	if !g.Standalone() {
		return &APIError{Status: 409, Msg: "flightctl mode: devices onboard through flightctl enrollment"}
	}
	kube := r.URL.Query().Get("k8s") == "true"
	g.Store.RLock()
	cfg := ClientFileConfig{Role: "device",
		WFMURL:       fmt.Sprintf("https://%s:%d", g.Cfg.WFMHost, g.Cfg.WFMPort),
		DiscoveryURL: fmt.Sprintf("https://%s:%d/.well-known/margo", g.Cfg.ExternalHost, g.Cfg.MISPort),
		TrustDomain:  g.Cfg.TrustDomain, InitialTrust: "/etc/margo/initial-trust.pem", StateDir: "/var/lib/margo", RegistryHost: g.Cfg.RegistryHost,
		Settings: defaultSettings("device"), OTLPEndpoint: "http://127.0.0.1:4318",
		AcquisitionMode: ModeEnrolled, TrustBundle: "/etc/margo/trust-bundle.json",
		SVIDCert: "/var/lib/margo/identity/svid.crt", SVIDKey: "/var/lib/margo/identity/svid.key",
		CSRPath:       "/var/lib/margo/identity/svid.csr",
		EnrollmentURL: fmt.Sprintf("https://%s:%d/enroll/v1/svid", g.Cfg.ExternalHost, g.Cfg.MISPort),
		ImportChain:   "/var/lib/margo/import/svid-chain.pem",
		IDevIDCert:    "/etc/margo/idevid/device.crt", IDevIDKey: "/etc/margo/idevid/device.key",
		BundleMaxRefreshSec: 3600, BundleStaleSec: 3 * g.Store.S.Settings.BundleRefreshHint}
	bundle := g.bundleJSON(g.Store.S.Settings.MISSequence, g.Store.S.Settings.BundleRefreshHint)
	g.Store.RUnlock()
	script := g.bootstrapScript(cfg, "zero-touch image", "", kube, otelConfig(false, g.Cfg.CentralOTLP, ""), bundle)
	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(script))
	return nil
}

func fingerprint16(der []byte) string {
	fp := sha256.Sum256(der)
	return hex.EncodeToString(fp[:])[:16]
}
