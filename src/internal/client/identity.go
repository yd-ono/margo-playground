package client

// MIAF credential acquisition on the WFM Client.
//
// Declared acquisition modes (credential-provisioning §Declaring Acquisition
// Modes): this client implements BOTH modes and prefers "enrolled".
//
//   - installed: the operator generates key + SVID and places them through the
//     provisioning channel (flightctl) at svidKey / svidCert.
//   - enrolled: the client generates an ECDSA P-256 key with crypto/rand on the
//     device (never exported), exports a PKCS#10 CSR at csrPath and ingests the
//     returned chain. The round-trip is automated against enrollmentUrl
//     (one-time enrollment authorization for first issuance, current SVID for
//     renewal) and can also be completed manually: an operator-signed chain
//     placed at importChain is ingested when its leaf certifies the device key.
//
// Key protection: software storage, PKCS#8 PEM, file mode 0600 owned by root
// under /var/lib/margo/identity (directory 0700).

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/margo-demo/margo/pkg/spiffe"
)

func (c *Client) enrolled() bool { return c.cfg.AcquisitionMode == "enrolled" }

// ensureIdentity makes sure an enrolled-mode client holds a current SVID.
func (c *Client) ensureIdentity() error {
	if !c.enrolled() {
		c.metrics["svid_enrolled"] = 0
		return nil
	}
	c.metrics["svid_enrolled"] = 1
	dir := filepath.Dir(c.cfg.SVIDKey)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	key, err := c.deviceKey(c.cfg.SVIDKey)
	if err != nil {
		return err
	}
	// manual round-trip: ingest an operator-supplied chain for our key
	if c.cfg.ImportChain != "" {
		if raw, err := os.ReadFile(c.cfg.ImportChain); err == nil {
			cur, _ := os.ReadFile(c.cfg.SVIDCert)
			if !bytes.Equal(bytes.TrimSpace(raw), bytes.TrimSpace(cur)) {
				if chain, err := c.verifyChain(raw, key); err == nil {
					if old := c.currentLeaf(); old == nil || chain[0].NotBefore.After(old.NotBefore) {
						if err := c.installChain(raw); err == nil {
							c.logf("ingested operator-supplied SVID chain from %s (serial %s)", c.cfg.ImportChain, chain[0].SerialNumber.Text(16))
						}
					}
				}
			}
		}
	}
	leaf := c.currentLeaf()
	if leaf != nil && !spiffe.SamePublicKey(leaf.PublicKey, &key.PublicKey) {
		leaf = nil // SVID does not certify the device key
	}
	reason := ""
	switch {
	case leaf == nil:
		reason = "no SVID for the device key"
	case time.Now().After(leaf.NotAfter):
		reason = "SVID expired"
	case time.Until(leaf.NotAfter) < leaf.NotAfter.Sub(leaf.NotBefore)/2:
		reason = "SVID past half of its lifetime"
	case !c.cfg.RenewAfter.IsZero() && leaf.NotBefore.Add(5*time.Minute+time.Second).Before(c.cfg.RenewAfter):
		reason = "operator requested renewal"
	}
	if leaf != nil {
		c.metrics["svid_expiry_seconds"] = time.Until(leaf.NotAfter).Seconds()
	}
	if reason == "" {
		return nil
	}
	if time.Since(c.lastEnroll) < 20*time.Second {
		return nil
	}
	c.lastEnroll = time.Now()
	renewing := leaf != nil && time.Now().Before(leaf.NotAfter)
	return c.enroll(reason, key, renewing)
}

// deviceKey loads or generates the device-held private key.
func (c *Client) deviceKey(path string) (*ecdsa.PrivateKey, error) {
	if b, err := os.ReadFile(path); err == nil {
		k, err := spiffe.ParseKeyPEM(b)
		if err != nil {
			return nil, fmt.Errorf("device key %s is malformed: %w", path, err)
		}
		return k, nil
	}
	k, err := spiffe.NewKey()
	if err != nil {
		return nil, err
	}
	if err := writeAtomic(path, spiffe.KeyPEM(k), 0o600); err != nil {
		return nil, err
	}
	c.logf("generated device key pair (ECDSA P-256) at %s; the private key never leaves the device", path)
	return k, nil
}

func (c *Client) currentLeaf() *x509.Certificate {
	b, err := os.ReadFile(c.cfg.SVIDCert)
	if err != nil {
		return nil
	}
	cs, err := spiffe.ParseCertsPEM(b)
	if err != nil {
		return nil
	}
	return cs[0]
}

// enroll runs the PKCS#10 round-trip against the enrollment endpoint.
func (c *Client) enroll(reason string, cur *ecdsa.PrivateKey, renewing bool) error {
	key := cur
	keyPath := c.cfg.SVIDKey
	if renewing {
		// renewal rolls the key: the new key is committed only with its chain
		k, err := spiffe.NewKey()
		if err != nil {
			return err
		}
		key = k
		keyPath = c.cfg.SVIDKey + ".next"
		if err := writeAtomic(keyPath, spiffe.KeyPEM(k), 0o600); err != nil {
			return err
		}
	}
	advisory := ""
	if l := c.currentLeaf(); l != nil && len(l.URIs) == 1 {
		advisory = l.URIs[0].String() // a renewal CSR MAY carry the current SPIFFE ID (advisory)
	}
	csr, err := spiffe.NewCSR(key, advisory)
	if err != nil {
		return err
	}
	if c.cfg.CSRPath != "" {
		_ = writeAtomic(c.cfg.CSRPath, csr, 0o644) // exported through the provisioning interface
	}
	if c.cfg.EnrollmentURL == "" {
		return fmt.Errorf("%s: CSR exported to %s; waiting for an operator-signed chain at %s", reason, c.cfg.CSRPath, c.cfg.ImportChain)
	}
	hc, err := c.initialTrustClient() // MIS authenticated by the initial-trust anchor; SVID presented when held
	if err != nil {
		return err
	}
	req, _ := http.NewRequest("POST", c.cfg.EnrollmentURL, bytes.NewReader(csr))
	req.Header.Set("Content-Type", "application/pkcs10")
	req.Header.Set("Accept", "application/pem-certificate-chain")
	if !renewing {
		tok, err := os.ReadFile(c.cfg.EnrollmentToken)
		switch {
		case err == nil && strings.TrimSpace(string(tok)) != "":
			req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(tok)))
		case c.cfg.IDevIDCert != "":
			// zero-touch: the factory-installed IDevID authenticates the device (TLS client certificate)
			reason += ", zero-touch onboarding with the manufacturer credential (IDevID)"
		default:
			return fmt.Errorf("%s: CSR exported to %s; no enrollment authorization available (%v) — waiting for an operator-signed chain", reason, c.cfg.CSRPath, err)
		}
	}
	c.logf("enrolling (%s): sending PKCS#10 CSR to %s (renewal=%v)", reason, c.cfg.EnrollmentURL, renewing)
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("enrollment: %w", err)
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	resp.Body.Close()
	if resp.StatusCode != 201 && resp.StatusCode != 200 {
		c.metrics["enrollment_failures_total"]++
		return fmt.Errorf("enrollment rejected: HTTP %d %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	chain, err := c.verifyChain(body, key)
	if err != nil {
		c.security("svid-chain-rejected reason=%q", err.Error())
		return err
	}
	if renewing {
		if err := os.Rename(keyPath, c.cfg.SVIDKey); err != nil {
			return err
		}
	}
	if err := c.installChain(body); err != nil {
		return err
	}
	c.metrics["enrollments_total"]++
	if c.cfg.ClientID == "" { // zero-touch: the issuer decided who we are
		adoptIdentity(&c.cfg)
		c.logf("zero-touch onboarding complete: this device is WFM client %s", c.cfg.ClientID)
	}
	c.logf("X.509-SVID ingested: %s serial=%s issuer=%q expires %s", chain[0].URIs[0], chain[0].SerialNumber.Text(16),
		chain[0].Issuer.CommonName, chain[0].NotAfter.Format(time.RFC3339))
	return nil
}

// verifyChain applies the chain ingestion rules (credential-provisioning
// §Chain Ingestion): the leaf certifies our key, carries a well-formed WFM
// Client SPIFFE ID of our trust domain, and path-validates to the bundle.
func (c *Client) verifyChain(pemChain []byte, key *ecdsa.PrivateKey) ([]*x509.Certificate, error) {
	chain, err := spiffe.ParseCertsPEM(pemChain)
	if err != nil {
		return nil, fmt.Errorf("malformed certificate chain: %w", err)
	}
	if !spiffe.SamePublicKey(chain[0].PublicKey, &key.PublicKey) {
		return nil, errors.New("leaf does not certify the device key pair")
	}
	if len(chain[0].URIs) != 1 {
		return nil, errors.New("leaf does not carry exactly one URI SAN")
	}
	td, _, _, err := spiffe.ParseClientID(chain[0].URIs[0].String())
	if err != nil {
		return nil, fmt.Errorf("leaf SPIFFE ID does not match the WFM Client profile: %w", err)
	}
	if td != c.cfg.TrustDomain {
		return nil, fmt.Errorf("leaf trust domain %s is not %s", td, c.cfg.TrustDomain)
	}
	if len(c.anchors) > 0 {
		raw := make([][]byte, len(chain))
		for i, x := range chain {
			raw[i] = x.Raw
		}
		if _, _, err := spiffe.VerifySVID(raw, c.anchors, td); err != nil {
			return nil, fmt.Errorf("chain does not validate to the Trust Bundle: %w", err)
		}
	}
	return chain, nil
}

func (c *Client) installChain(pemChain []byte) error {
	if err := writeAtomic(c.cfg.SVIDCert, pemChain, 0o644); err != nil {
		return err
	}
	// sanity: key pair loads
	if _, err := tls.LoadX509KeyPair(c.cfg.SVIDCert, c.cfg.SVIDKey); err != nil {
		return err
	}
	return nil
}

func writeAtomic(path string, b []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// adoptIdentity fills an empty clientId/workloadTargetId from the current SVID (a
// device onboarded zero-touch learns its name from the SPIFFE ID the issuer
// assigned).
func adoptIdentity(cfg *Config) {
	if cfg.ClientID != "" || cfg.SVIDCert == "" {
		return
	}
	b, err := os.ReadFile(cfg.SVIDCert)
	if err != nil {
		return
	}
	chain, err := spiffe.ParseCertsPEM(b)
	if err != nil || len(chain) == 0 || len(chain[0].URIs) != 1 {
		return
	}
	if _, _, id, err := spiffe.ParseClientID(chain[0].URIs[0].String()); err == nil {
		cfg.ClientID = id
		if cfg.WorkloadTargetID == "" {
			cfg.WorkloadTargetID = id
		}
	}
}
