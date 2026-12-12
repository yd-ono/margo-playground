package gateway

// MIAF identity management on the WFM side: the MIS issuing authority, the
// two acquisition modes (installed / enrolled), automated enrollment over a
// PKCS#10 round-trip, manual CSR signing, and the trust anchor rotation
// playbook (identity-lifecycle.md).

import (
	"crypto"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/margo-demo/margo/pkg/spiffe"
)

const (
	ModeInstalled = "installed"
	ModeEnrolled  = "enrolled"

	RotIdle      = "idle"
	RotPublished = "published"
	RotSwitched  = "switched"
)

func (g *Gateway) loadPKI() error {
	var err error
	if g.Infra, err = spiffe.LoadCA(g.PKIDir, "infra-ca"); err != nil {
		return err
	}
	g.Store.RLock()
	phase := g.Store.S.Settings.Rotation.Phase
	g.Store.RUnlock()
	g.pkiMu.Lock()
	if g.root, err = spiffe.LoadCA(g.PKIDir, "root"); err != nil {
		g.pkiMu.Unlock()
		return err
	}
	if g.issuing, err = spiffe.LoadCA(g.PKIDir, "issuing"); err != nil {
		g.pkiMu.Unlock()
		return err
	}
	if phase == RotPublished || phase == RotSwitched {
		if g.nextRoot, err = spiffe.LoadCA(g.PKIDir, "root-next"); err != nil {
			g.pkiMu.Unlock()
			return fmt.Errorf("rotation in phase %s but successor anchor missing: %w", phase, err)
		}
		if g.nextIss, err = spiffe.LoadCA(g.PKIDir, "issuing-next"); err != nil {
			g.pkiMu.Unlock()
			return err
		}
	}
	g.rotPhase = phase
	g.rebuildAnchorsLocked()
	g.pkiMu.Unlock()
	return g.ensureWFMSVID(false)
}

func (g *Gateway) rebuildAnchorsLocked() {
	g.anchors = []*x509.Certificate{g.root.Cert}
	if g.nextRoot != nil {
		g.anchors = append(g.anchors, g.nextRoot.Cert)
	}
}

// Anchors returns the trust anchors currently published in the Trust Bundle.
func (g *Gateway) Anchors() []*x509.Certificate {
	g.pkiMu.RLock()
	defer g.pkiMu.RUnlock()
	return append([]*x509.Certificate{}, g.anchors...)
}

// IssuerCA is the authority new SVIDs are issued from (switches to the
// successor in step 3 of the rotation playbook).
func (g *Gateway) IssuerCA() *spiffe.CA {
	g.pkiMu.RLock()
	defer g.pkiMu.RUnlock()
	if g.nextIss != nil && g.rotationPhase() == RotSwitched {
		return g.nextIss
	}
	return g.issuing
}

// IssuingAnchor is the anchor SVIDs issued now chain to.
func (g *Gateway) IssuingAnchor() *x509.Certificate {
	g.pkiMu.RLock()
	defer g.pkiMu.RUnlock()
	if g.nextRoot != nil && g.rotationPhase() == RotSwitched {
		return g.nextRoot.Cert
	}
	return g.root.Cert
}

// rotationPhase: the caller holds pkiMu.
func (g *Gateway) rotationPhase() string { return g.rotPhase }

func anchorName(c *x509.Certificate) string {
	if c == nil {
		return ""
	}
	return c.Subject.CommonName + " [" + spiffe.Fingerprint(c)[:16] + "]"
}

// anchorOf returns the anchor (subject + fingerprint) a chain validates to.
func (g *Gateway) anchorOf(chain []*x509.Certificate) *x509.Certificate {
	return spiffe.ChainAnchor(chain, g.Anchors())
}

// ensureWFMSVID issues the WFM X.509-SVID spiffe://<td>/margo/wfm/<wfm-id>
// from the current issuing authority (re-issued on expiry or authority switch).
func (g *Gateway) ensureWFMSVID(force bool) error {
	crt, key := filepath.Join(g.PKIDir, "wfm-svid.crt"), filepath.Join(g.PKIDir, "wfm-svid.key")
	iss := g.IssuerCA()
	if !force {
		if c, err := tls.LoadX509KeyPair(crt, key); err == nil {
			leaf, _ := x509.ParseCertificate(c.Certificate[0])
			if leaf != nil && time.Until(leaf.NotAfter) > 15*24*time.Hour && leaf.CheckSignatureFrom(iss.Cert) == nil {
				g.wfmMu.Lock()
				g.wfmCert = c
				g.wfmMu.Unlock()
				return nil
			}
		}
	}
	k, err := spiffe.NewKey()
	if err != nil {
		return err
	}
	chain, err := iss.IssueSVID(spiffe.WFMID(g.Cfg.TrustDomain, g.Cfg.WFMID), &k.PublicKey, 30*24*time.Hour)
	if err != nil {
		return err
	}
	_ = os.WriteFile(crt, spiffe.CertsPEM(chain...), 0o644)
	_ = os.WriteFile(key, spiffe.KeyPEM(k), 0o600)
	c, err := tls.LoadX509KeyPair(crt, key)
	if err != nil {
		return err
	}
	g.wfmMu.Lock()
	g.wfmCert = c
	g.wfmMu.Unlock()
	if g.Events != nil {
		g.Events.Add(Event{Channel: "mis", Summary: fmt.Sprintf("WFM X.509-SVID issued by %s (expires %s)", iss.Cert.Subject.CommonName, chain[0].NotAfter.Format(time.RFC3339))})
	}
	return nil
}

// IssueClientSVID issues a WFM Client X.509-SVID with an operator-generated key
// (installed acquisition mode). Used for installed-mode clients and for the
// throw-away identities of the conformance run.
func (g *Gateway) IssueClientSVID(clientID string, validity time.Duration) (certPEM, keyPEM []byte, leaf *x509.Certificate, err error) {
	k, err := spiffe.NewKey()
	if err != nil {
		return nil, nil, nil, err
	}
	chain, err := g.IssuerCA().IssueSVID(spiffe.ClientID(g.Cfg.TrustDomain, g.Cfg.WFMID, clientID), &k.PublicKey, validity)
	if err != nil {
		return nil, nil, nil, err
	}
	return spiffe.CertsPEM(chain...), spiffe.KeyPEM(k), chain[0], nil
}

func (g *Gateway) svidLifetime() time.Duration {
	h := g.Store.S.Settings.SVIDLifetimeHours
	if h <= 0 {
		h = 24
	}
	return time.Duration(h) * time.Hour
}

// issueToClientLocked mints an SVID for cl over pub. The issuer is
// authoritative for the SPIFFE ID: any name content of a CSR is ignored.
// The caller holds the store write lock.
func (g *Gateway) issueToClientLocked(cl *ClientRecord, pub crypto.PublicKey, how string) ([]*x509.Certificate, error) {
	if err := spiffe.CheckKey(pub); err != nil {
		return nil, err
	}
	iss := g.IssuerCA()
	chain, err := iss.IssueSVID(cl.SPIFFEID, pub, g.svidLifetime())
	if err != nil {
		return nil, err
	}
	anchor := g.IssuingAnchor()
	cl.SVIDNotAfter = chain[0].NotAfter
	cl.SVIDSerial = chain[0].SerialNumber.Text(16)
	cl.SVIDIssuedAt = time.Now()
	cl.SVIDAnchor = spiffe.Fingerprint(anchor)
	cl.SVIDChainPEM = string(spiffe.CertsPEM(chain...))
	cl.IssuanceHistory = append(cl.IssuanceHistory, Issuance{At: time.Now(), Mode: how, Serial: cl.SVIDSerial, NotAfter: cl.SVIDNotAfter, Anchor: anchor.Subject.CommonName})
	if len(cl.IssuanceHistory) > 20 {
		cl.IssuanceHistory = cl.IssuanceHistory[len(cl.IssuanceHistory)-20:]
	}
	g.Events.Add(Event{Channel: "mis", Client: cl.ClientID, Summary: fmt.Sprintf("X.509-SVID issued (%s) for %s by %s, expires %s",
		how, cl.SPIFFEID, iss.Cert.Subject.CommonName, cl.SVIDNotAfter.Format(time.RFC3339))})
	return chain, nil
}

// clientSVID returns installed-mode key material (operator-generated key).
// The caller holds the store write lock.
func (g *Gateway) clientSVID(cl *ClientRecord) ([]byte, []byte, error) {
	dir := filepath.Join(g.PKIDir, "clients")
	_ = os.MkdirAll(dir, 0o700)
	crt, key := filepath.Join(dir, cl.ClientID+".crt"), filepath.Join(dir, cl.ClientID+".key")
	cb, e1 := os.ReadFile(crt)
	kb, e2 := os.ReadFile(key)
	life := g.svidLifetime()
	fresh := time.Until(cl.SVIDNotAfter) > life/2 && !cl.SVIDIssuedAt.Before(cl.RenewAfter)
	if e1 == nil && e2 == nil && fresh {
		return cb, kb, nil
	}
	k, err := spiffe.NewKey()
	if err != nil {
		return nil, nil, err
	}
	chain, err := g.issueToClientLocked(cl, &k.PublicKey, ModeInstalled)
	if err != nil {
		return nil, nil, err
	}
	cb, kb = spiffe.CertsPEM(chain...), spiffe.KeyPEM(k)
	_ = os.WriteFile(crt, cb, 0o600)
	_ = os.WriteFile(key, kb, 0o600)
	return cb, kb, nil
}

// newEnrollTokenLocked creates a one-time enrollment authorization for cl,
// delivered through the operator's provisioning channel (flightctl).
func newEnrollTokenLocked(cl *ClientRecord) {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	tok := "margo-enroll-" + hex.EncodeToString(b)
	h := sha256.Sum256([]byte(tok))
	cl.EnrollToken, cl.EnrollTokenHash, cl.EnrollTokenIssued = tok, hex.EncodeToString(h[:]), time.Now()
}

func (g *Gateway) acquisitionMode(cl *ClientRecord) string {
	if cl.AcquisitionMode == "" {
		return g.Store.S.Settings.DefaultAcquisition
	}
	return cl.AcquisitionMode
}

// ---------------------------------------------------------------------------
// Enrollment (enrolled mode): CSR -> chain
// ---------------------------------------------------------------------------

type enrollError struct {
	status int
	typ    string
	title  string
	detail string
}

func (e *enrollError) Error() string { return e.detail }

// EnrollCSR signs a CSR for a client authorized either by its one-time
// enrollment token (first issuance) or by its current valid SVID (renewal).
func (g *Gateway) EnrollCSR(csrPEM []byte, token string, peer []*x509.Certificate, from string) ([]*x509.Certificate, string, error) {
	csr, err := spiffe.ParseCSR(csrPEM)
	if err != nil {
		return nil, "", &enrollError{400, "invalid-csr", "Invalid CSR", err.Error()}
	}
	g.Store.Lock()
	defer g.Store.Unlock()
	var cl *ClientRecord
	how := ModeEnrolled
	switch {
	case len(peer) > 0 && len(peer[0].URIs) == 0 && token == "":
		// zero-touch onboarding: a factory-installed device certificate (IDevID)
		c, err := g.ztpOnboardLocked(peer, from)
		if err != nil {
			return nil, "", err
		}
		cl, how = c, "zero-touch"
	case len(peer) > 0 && len(peer[0].URIs) > 0:
		raw := make([][]byte, len(peer))
		for i, c := range peer {
			raw[i] = c.Raw
		}
		id, _, err := spiffe.VerifySVID(raw, g.Anchors(), g.Cfg.TrustDomain)
		if err != nil {
			return nil, "", &enrollError{401, "not-authenticated", "Not Authenticated", "presented SVID is not valid: " + err.Error()}
		}
		for _, c := range g.Store.S.Clients {
			if c.SPIFFEID == id {
				cl = c
			}
		}
		if cl == nil {
			return nil, "", &enrollError{403, "not-authorized", "Not Authorized", id + " is not in the accepted-client policy"}
		}
		how = "renewal"
	case token != "":
		h := sha256.Sum256([]byte(token))
		hs := hex.EncodeToString(h[:])
		for _, c := range g.Store.S.Clients {
			if c.EnrollTokenHash != "" && c.EnrollTokenHash == hs {
				cl = c
			}
		}
		if cl == nil {
			return nil, "", &enrollError{401, "not-authenticated", "Not Authenticated", "unknown or already consumed enrollment authorization"}
		}
	default:
		return nil, "", &enrollError{401, "not-authenticated", "Not Authenticated", "an enrollment authorization or a current SVID is required"}
	}
	if cl.Status != "active" {
		return nil, "", &enrollError{403, "not-authorized", "Not Authorized", "client " + cl.ClientID + " is retired"}
	}
	if g.acquisitionMode(cl) != ModeEnrolled {
		return nil, "", &enrollError{409, "acquisition-mode-mismatch", "Acquisition Mode Mismatch", "client " + cl.ClientID + " is provisioned in installed mode"}
	}
	if len(csr.URIs) == 1 && csr.URIs[0].String() != cl.SPIFFEID {
		g.Events.Add(Event{Channel: "mis", Client: cl.ClientID, Summary: "CSR SAN " + csr.URIs[0].String() + " ignored (issuer is authoritative)"})
	}
	chain, err := g.issueToClientLocked(cl, csr.PublicKey, how)
	if err != nil {
		return nil, "", &enrollError{400, "invalid-csr", "Invalid CSR", err.Error()}
	}
	cl.LastCSR = string(csrPEM)
	if how == ModeEnrolled || how == "zero-touch" { // one-time authorization consumed
		cl.EnrollToken, cl.EnrollTokenHash = "", ""
	}
	_ = g.Store.SaveLocked()
	go g.kick(cl.ClientID)
	return chain, cl.ClientID, nil
}

// SignManualCSR is the operator's manual round-trip: a CSR exported by the
// principal is signed for the chosen client identity; the chain is delivered
// back through the provisioning channel (/etc/margo/import/svid-chain.pem).
func (g *Gateway) SignManualCSR(clientID string, csrPEM []byte) ([]*x509.Certificate, error) {
	csr, err := spiffe.ParseCSR(csrPEM)
	if err != nil {
		return nil, err
	}
	g.Store.Lock()
	defer g.Store.Unlock()
	cl := g.Store.S.Clients[clientID]
	if cl == nil {
		return nil, errors.New("unknown client")
	}
	if cl.Status != "active" {
		return nil, errors.New("client is retired")
	}
	chain, err := g.issueToClientLocked(cl, csr.PublicKey, "manual")
	if err != nil {
		return nil, err
	}
	cl.LastCSR = string(csrPEM)
	_ = g.Store.SaveLocked()
	go g.kick(cl.ClientID)
	return chain, nil
}

// ---------------------------------------------------------------------------
// Trust anchor rotation playbook
// ---------------------------------------------------------------------------

type RotationStatus struct {
	Rotation
	Anchors       []map[string]interface{} `json:"anchors"`
	Issuing       map[string]interface{}   `json:"issuing"`
	Sequence      uint64                   `json:"sequence"`
	RefreshHint   int                      `json:"refreshHint"`
	Clients       []map[string]interface{} `json:"clients"`
	Propagated    bool                     `json:"propagated"`
	AllRenewed    bool                     `json:"allRenewed"`
	WFMOnNew      bool                     `json:"wfmOnNew"`
	PropagationBy time.Time                `json:"propagationBy,omitempty"`
}

func certInfo(c *x509.Certificate) map[string]interface{} {
	return map[string]interface{}{"subject": c.Subject.CommonName, "fingerprint": spiffe.Fingerprint(c), "notBefore": c.NotBefore, "notAfter": c.NotAfter}
}

// RotationState reports the rotation phase and per-client progress.
func (g *Gateway) RotationState() RotationStatus {
	g.Store.RLock()
	defer g.Store.RUnlock()
	s := g.Store.S.Settings
	st := RotationStatus{Rotation: s.Rotation, Sequence: s.MISSequence, RefreshHint: s.BundleRefreshHint, Propagated: true, AllRenewed: true}
	for _, a := range g.Anchors() {
		m := certInfo(a)
		role := "current"
		if spiffe.Fingerprint(a) == s.Rotation.NewAnchor {
			role = "successor"
		} else if s.Rotation.Phase != RotIdle {
			role = "outgoing"
		}
		m["role"] = role
		st.Anchors = append(st.Anchors, m)
	}
	st.Issuing = certInfo(g.IssuerCA().Cert)
	newFP := spiffe.Fingerprint(g.IssuingAnchor())
	for _, id := range sortedClientIDs(g.Store.S.Clients) {
		c := g.Store.S.Clients[id]
		if c.Status != "active" || isConformanceClient(id) || c.Role == "virtual" || c.Adapted() {
			continue // the flightctl adapter holds no Margo client credentials
		}
		seen := c.BundleSeqSeen >= s.Rotation.PublishedSeq
		onNew := c.SVIDAnchor == newFP
		if s.Rotation.Phase != RotIdle && !seen {
			st.Propagated = false
		}
		if !onNew {
			st.AllRenewed = false
		}
		st.Clients = append(st.Clients, map[string]interface{}{"clientId": id, "mode": g.acquisitionMode(c), "bundleSeqSeen": c.BundleSeqSeen,
			"bundleFetchedAt": c.BundleFetchedAt, "bundleCurrent": seen, "svidAnchor": c.SVIDAnchor, "svidOnIssuingAnchor": onNew,
			"svidNotAfter": c.SVIDNotAfter, "svidIssuedAt": c.SVIDIssuedAt})
	}
	g.wfmMu.RLock()
	if len(g.wfmCert.Certificate) > 0 {
		if leaf, err := x509.ParseCertificate(g.wfmCert.Certificate[0]); err == nil {
			st.WFMOnNew = leaf.CheckSignatureFrom(g.IssuerCA().Cert) == nil
		}
	}
	g.wfmMu.RUnlock()
	if s.Rotation.Phase == RotPublished {
		st.PropagationBy = s.Rotation.StartedAt.Add(time.Duration(s.BundleRefreshHint) * time.Second)
	}
	return st
}

func isConformanceClient(id string) bool { return len(id) > 12 && id[:12] == "conformance-" }

func (g *Gateway) rotEvent(step, detail string) {
	r := &g.Store.S.Settings.Rotation
	r.History = append(r.History, RotationEvent{At: time.Now(), Step: step, Detail: detail})
	if len(r.History) > 50 {
		r.History = r.History[len(r.History)-50:]
	}
	g.Events.Add(Event{Channel: "mis", Summary: "trust anchor rotation: " + step + " — " + detail})
}

// RotationStep advances the rotation playbook: publish | switch | retire | abort.
func (g *Gateway) RotationStep(step string, force bool) error {
	switch step {
	case "publish":
		return g.rotPublish()
	case "switch":
		return g.rotSwitch(force)
	case "retire":
		return g.rotRetire(force)
	case "abort":
		return g.rotAbort()
	}
	return fmt.Errorf("unknown rotation step %q", step)
}

// Step 1: publish both anchors.
func (g *Gateway) rotPublish() error {
	g.Store.Lock()
	defer g.Store.Unlock()
	r := &g.Store.S.Settings.Rotation
	if r.Phase != RotIdle {
		return fmt.Errorf("a rotation is already in phase %s", r.Phase)
	}
	gen := time.Now().UTC().Format("20060102-150405")
	root, err := spiffe.NewRootCA("Margo Trust Domain Root CA ("+g.Cfg.TrustDomain+") "+gen, g.Cfg.TrustDomain, 10*365*24*time.Hour)
	if err != nil {
		return err
	}
	iss, err := root.NewIntermediate("Margo MIS Issuing CA "+gen, 3*365*24*time.Hour)
	if err != nil {
		return err
	}
	if err := spiffe.SaveCA(g.PKIDir, "root-next", root); err != nil {
		return err
	}
	if err := spiffe.SaveCA(g.PKIDir, "issuing-next", iss); err != nil {
		return err
	}
	g.pkiMu.Lock()
	g.nextRoot, g.nextIss = root, iss
	r.Phase = RotPublished
	g.rotPhase = r.Phase
	g.rebuildAnchorsLocked()
	g.pkiMu.Unlock()
	g.Store.S.Settings.MISSequence++
	r.StartedAt, r.PublishedSeq, r.SwitchedAt = time.Now(), g.Store.S.Settings.MISSequence, time.Time{}
	r.OldAnchor, r.NewAnchor = spiffe.Fingerprint(g.root.Cert), spiffe.Fingerprint(root.Cert)
	g.rotEvent("1 publish", fmt.Sprintf("successor anchor %s added; bundle spiffe_sequence=%d carries both anchors", anchorName(root.Cert), r.PublishedSeq))
	_ = g.Store.SaveLocked()
	go g.kickAll()
	return nil
}

// Step 3: switch issuance (after propagation, step 2).
func (g *Gateway) rotSwitch(force bool) error {
	st := g.RotationState()
	if st.Phase != RotPublished {
		return fmt.Errorf("switch requires phase %s (current %s)", RotPublished, st.Phase)
	}
	if !st.Propagated && !force {
		return errors.New("not every client has fetched the bundle with both anchors yet (step 2: wait for propagation)")
	}
	g.Store.Lock()
	r := &g.Store.S.Settings.Rotation
	g.pkiMu.Lock()
	r.Phase = RotSwitched
	g.rotPhase = r.Phase
	g.pkiMu.Unlock()
	r.SwitchedAt = time.Now()
	for _, c := range g.Store.S.Clients {
		if c.Status == "active" {
			c.RenewAfter = r.SwitchedAt // enrolled: re-enroll via CSR; installed: re-provisioned
		}
	}
	g.rotEvent("3 switch", fmt.Sprintf("issuance switched to %s; clients asked to renew (forced=%v)", g.nextIss.Cert.Subject.CommonName, force))
	_ = g.Store.SaveLocked()
	g.Store.Unlock()
	if err := g.ensureWFMSVID(true); err != nil {
		return err
	}
	go g.kickAll()
	return nil
}

// Step 4: retire the old anchor.
func (g *Gateway) rotRetire(force bool) error {
	st := g.RotationState()
	if st.Phase != RotSwitched {
		return fmt.Errorf("retire requires phase %s (current %s)", RotSwitched, st.Phase)
	}
	if (!st.AllRenewed || !st.WFMOnNew) && !force {
		return errors.New("some SVIDs still chain to the outgoing anchor; retiring it now revokes them (use force for compromise response)")
	}
	g.Store.Lock()
	defer g.Store.Unlock()
	r := &g.Store.S.Settings.Rotation
	arch := filepath.Join(g.PKIDir, "retired", time.Now().UTC().Format("20060102-150405"))
	_ = os.MkdirAll(arch, 0o700)
	for _, n := range []string{"root.crt", "root.key", "issuing.crt", "issuing.key"} {
		_ = os.Rename(filepath.Join(g.PKIDir, n), filepath.Join(arch, n))
	}
	for _, n := range []string{"root", "issuing"} {
		for _, ext := range []string{".crt", ".key"} {
			if err := os.Rename(filepath.Join(g.PKIDir, n+"-next"+ext), filepath.Join(g.PKIDir, n+ext)); err != nil {
				return err
			}
		}
	}
	g.pkiMu.Lock()
	old := g.root.Cert
	g.root, g.issuing, g.nextRoot, g.nextIss = g.nextRoot, g.nextIss, nil, nil
	r.Phase = RotIdle
	g.rotPhase = r.Phase
	g.rebuildAnchorsLocked()
	g.pkiMu.Unlock()
	g.Store.S.Settings.MISSequence++
	g.rotEvent("4 retire", fmt.Sprintf("outgoing anchor %s removed; bundle spiffe_sequence=%d (forced=%v)", anchorName(old), g.Store.S.Settings.MISSequence, force))
	r.OldAnchor, r.NewAnchor = "", ""
	_ = g.Store.SaveLocked()
	go g.kickAll()
	return nil
}

func (g *Gateway) rotAbort() error {
	g.Store.Lock()
	defer g.Store.Unlock()
	r := &g.Store.S.Settings.Rotation
	if r.Phase != RotPublished {
		return fmt.Errorf("abort is only possible before issuance is switched (current %s)", r.Phase)
	}
	g.pkiMu.Lock()
	g.nextRoot, g.nextIss = nil, nil
	r.Phase = RotIdle
	g.rotPhase = r.Phase
	g.rebuildAnchorsLocked()
	g.pkiMu.Unlock()
	for _, n := range []string{"root-next", "issuing-next"} {
		_ = os.Remove(filepath.Join(g.PKIDir, n+".crt"))
		_ = os.Remove(filepath.Join(g.PKIDir, n+".key"))
	}
	g.Store.S.Settings.MISSequence++
	g.rotEvent("abort", fmt.Sprintf("successor anchor withdrawn; bundle spiffe_sequence=%d", g.Store.S.Settings.MISSequence))
	r.OldAnchor, r.NewAnchor = "", ""
	_ = g.Store.SaveLocked()
	go g.kickAll()
	return nil
}

func (g *Gateway) kickAll() {
	g.Store.RLock()
	var ids []string
	for id, c := range g.Store.S.Clients {
		if c.Status == "active" && c.FlightctlDevice != "" {
			ids = append(ids, id)
		}
	}
	g.Store.RUnlock()
	for _, id := range ids {
		g.kick(id)
	}
}

func sortedClientIDs(m map[string]*ClientRecord) []string {
	ids := make([]string, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}
