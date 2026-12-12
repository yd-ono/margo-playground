// Package spiffe implements the parts of the Margo Identity and Authorization
// Framework (MIAF) used by the demo: X.509-SVID issuance and validation, the
// WFM Identity Profile SPIFFE ID shapes, and SPIFFE bundles (JWK Sets).
package spiffe

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

var reSegment = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// ValidSegment checks a wfm-id / wfm-client-id path segment.
func ValidSegment(s string) bool { return reSegment.MatchString(s) && s != "." && s != ".." }

// WFMID returns spiffe://<td>/margo/wfm/<wfm-id>.
func WFMID(td, wfm string) string { return fmt.Sprintf("spiffe://%s/margo/wfm/%s", td, wfm) }

// ClientID returns spiffe://<td>/margo/wfm/<wfm-id>/client/<client-id>.
func ClientID(td, wfm, client string) string {
	return fmt.Sprintf("spiffe://%s/margo/wfm/%s/client/%s", td, wfm, client)
}

// ParseClientID verifies the exact WFM Client shape and returns
// (trustDomain, wfmID, clientID).
func ParseClientID(id string) (string, string, string, error) {
	u, err := url.Parse(id)
	if err != nil || u.Scheme != "spiffe" || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
		return "", "", "", errors.New("not a SPIFFE ID")
	}
	p := strings.Split(strings.TrimPrefix(u.Path, "/"), "/")
	if len(p) != 5 || p[0] != "margo" || p[1] != "wfm" || p[3] != "client" || !ValidSegment(p[2]) || !ValidSegment(p[4]) {
		return "", "", "", fmt.Errorf("SPIFFE ID %q does not have the WFM Client shape", id)
	}
	return u.Host, p[2], p[4], nil
}

// ParseWFMID verifies the exact WFM shape.
func ParseWFMID(id string) (string, string, error) {
	u, err := url.Parse(id)
	if err != nil || u.Scheme != "spiffe" || u.Host == "" {
		return "", "", errors.New("not a SPIFFE ID")
	}
	p := strings.Split(strings.TrimPrefix(u.Path, "/"), "/")
	if len(p) != 3 || p[0] != "margo" || p[1] != "wfm" || !ValidSegment(p[2]) {
		return "", "", fmt.Errorf("SPIFFE ID %q does not have the WFM shape", id)
	}
	return u.Host, p[2], nil
}

// ---------------------------------------------------------------------------
// Key / certificate helpers
// ---------------------------------------------------------------------------

func NewKey() (*ecdsa.PrivateKey, error) { return ecdsa.GenerateKey(elliptic.P256(), rand.Reader) }

func serial() *big.Int {
	n, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 126))
	return n
}

func ski(pub crypto.PublicKey) []byte {
	der, _ := x509.MarshalPKIXPublicKey(pub)
	s := sha256.Sum256(der)
	return s[:20]
}

// CA is a certificate authority (self-signed root or intermediate).
type CA struct {
	Cert *x509.Certificate
	Key  *ecdsa.PrivateKey
	// Chain holds intermediates between Cert and the root (excluding the root).
	Chain []*x509.Certificate
}

// NewRootCA creates a self-signed trust anchor.
func NewRootCA(cn, td string, validity time.Duration) (*CA, error) {
	k, err := NewKey()
	if err != nil {
		return nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial(), Subject: pkix.Name{CommonName: cn, Organization: []string{td}},
		NotBefore: time.Now().Add(-5 * time.Minute), NotAfter: time.Now().Add(validity),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		SubjectKeyId: ski(&k.PublicKey),
	}
	if td != "" {
		u, _ := url.Parse("spiffe://" + td)
		tmpl.URIs = []*url.URL{u}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &k.PublicKey, k)
	if err != nil {
		return nil, err
	}
	c, _ := x509.ParseCertificate(der)
	return &CA{Cert: c, Key: k}, nil
}

// NewIntermediate creates an intermediate CA signed by parent.
func (p *CA) NewIntermediate(cn string, validity time.Duration) (*CA, error) {
	k, err := NewKey()
	if err != nil {
		return nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial(), Subject: pkix.Name{CommonName: cn},
		NotBefore: time.Now().Add(-5 * time.Minute), NotAfter: time.Now().Add(validity),
		IsCA: true, BasicConstraintsValid: true, MaxPathLenZero: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign, SubjectKeyId: ski(&k.PublicKey),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, p.Cert, &k.PublicKey, p.Key)
	if err != nil {
		return nil, err
	}
	c, _ := x509.ParseCertificate(der)
	chain := append([]*x509.Certificate{}, p.Chain...)
	if p.Cert.Subject.String() != p.Cert.Issuer.String() { // parent itself is an intermediate
		chain = append([]*x509.Certificate{p.Cert}, chain...)
	}
	return &CA{Cert: c, Key: k, Chain: chain}, nil
}

// IssueSVID issues an X.509-SVID (leaf: cA=false, digitalSignature, exactly one
// URI SAN, client+server auth). Returns the leaf followed by intermediates.
func (p *CA) IssueSVID(spiffeID string, pub crypto.PublicKey, validity time.Duration) ([]*x509.Certificate, error) {
	u, err := url.Parse(spiffeID)
	if err != nil || u.Scheme != "spiffe" {
		return nil, fmt.Errorf("invalid SPIFFE ID %q", spiffeID)
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial(), Subject: pkix.Name{Organization: []string{"SPIRE-compatible Margo MIS"}},
		NotBefore: time.Now().Add(-5 * time.Minute), NotAfter: time.Now().Add(validity),
		BasicConstraintsValid: true, IsCA: false,
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageKeyAgreement,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		URIs:        []*url.URL{u}, SubjectKeyId: ski(pub),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, p.Cert, pub, p.Key)
	if err != nil {
		return nil, err
	}
	leaf, _ := x509.ParseCertificate(der)
	out := []*x509.Certificate{leaf}
	if p.Cert.Subject.String() != p.Cert.Issuer.String() {
		out = append(out, p.Cert)
	}
	out = append(out, p.Chain...)
	return out, nil
}

// IssueTLSServer issues an ordinary DNS/IP server certificate (infrastructure TLS).
func (p *CA) IssueTLSServer(cn string, dns []string, ips []net.IP, validity time.Duration) ([]*x509.Certificate, *ecdsa.PrivateKey, error) {
	k, err := NewKey()
	if err != nil {
		return nil, nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial(), Subject: pkix.Name{CommonName: cn},
		NotBefore: time.Now().Add(-5 * time.Minute), NotAfter: time.Now().Add(validity),
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, DNSNames: dns, IPAddresses: ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, p.Cert, &k.PublicKey, p.Key)
	if err != nil {
		return nil, nil, err
	}
	c, _ := x509.ParseCertificate(der)
	return []*x509.Certificate{c}, k, nil
}

// ---------------------------------------------------------------------------
// PEM I/O
// ---------------------------------------------------------------------------

func CertsPEM(certs ...*x509.Certificate) []byte {
	var b []byte
	for _, c := range certs {
		b = append(b, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})...)
	}
	return b
}

func KeyPEM(k *ecdsa.PrivateKey) []byte {
	der, _ := x509.MarshalPKCS8PrivateKey(k)
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
}

func ParseCertsPEM(b []byte) ([]*x509.Certificate, error) {
	var out []*x509.Certificate
	for {
		var blk *pem.Block
		blk, b = pem.Decode(b)
		if blk == nil {
			break
		}
		if blk.Type != "CERTIFICATE" {
			continue
		}
		c, err := x509.ParseCertificate(blk.Bytes)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if len(out) == 0 {
		return nil, errors.New("no certificates found")
	}
	return out, nil
}

func ParseKeyPEM(b []byte) (*ecdsa.PrivateKey, error) {
	blk, _ := pem.Decode(b)
	if blk == nil {
		return nil, errors.New("no PEM key")
	}
	if k, err := x509.ParsePKCS8PrivateKey(blk.Bytes); err == nil {
		if ek, ok := k.(*ecdsa.PrivateKey); ok {
			return ek, nil
		}
		return nil, errors.New("not an ECDSA key")
	}
	return x509.ParseECPrivateKey(blk.Bytes)
}

func SaveCA(dir, name string, ca *CA) error {
	if err := os.WriteFile(dir+"/"+name+".crt", CertsPEM(append([]*x509.Certificate{ca.Cert}, ca.Chain...)...), 0o644); err != nil {
		return err
	}
	return os.WriteFile(dir+"/"+name+".key", KeyPEM(ca.Key), 0o600)
}

func LoadCA(dir, name string) (*CA, error) {
	cb, err := os.ReadFile(dir + "/" + name + ".crt")
	if err != nil {
		return nil, err
	}
	kb, err := os.ReadFile(dir + "/" + name + ".key")
	if err != nil {
		return nil, err
	}
	certs, err := ParseCertsPEM(cb)
	if err != nil {
		return nil, err
	}
	k, err := ParseKeyPEM(kb)
	if err != nil {
		return nil, err
	}
	return &CA{Cert: certs[0], Key: k, Chain: certs[1:]}, nil
}

// ---------------------------------------------------------------------------
// X.509-SVID validation (MIAF "verifying an X.509-SVID")
// ---------------------------------------------------------------------------

// VerifySVID validates a presented chain (leaf first) against the trust anchors
// of the verifier's own trust domain and returns the SPIFFE ID.
func VerifySVID(raw [][]byte, anchors []*x509.Certificate, trustDomain string) (string, *x509.Certificate, error) {
	if len(raw) == 0 {
		return "", nil, errors.New("no certificate presented")
	}
	if len(raw) > 6 {
		return "", nil, errors.New("presented chain exceeds six certificates")
	}
	total := 0
	certs := make([]*x509.Certificate, 0, len(raw))
	for _, r := range raw {
		total += len(r)
		c, err := x509.ParseCertificate(r)
		if err != nil {
			return "", nil, fmt.Errorf("parse certificate: %w", err)
		}
		certs = append(certs, c)
	}
	if total > 64*1024 {
		return "", nil, errors.New("presented chain exceeds 64 KiB")
	}
	leaf := certs[0]
	if len(leaf.URIs) != 1 {
		return "", nil, errors.New("SVID MUST carry exactly one URI SAN")
	}
	id := leaf.URIs[0]
	if id.Scheme != "spiffe" || id.Path == "" || id.Path == "/" {
		return "", nil, errors.New("SVID URI SAN is not a SPIFFE ID with a non-root path")
	}
	if id.Host != trustDomain {
		return "", nil, fmt.Errorf("SVID trust domain %q is not %q", id.Host, trustDomain)
	}
	if leaf.IsCA {
		return "", nil, errors.New("SVID leaf MUST NOT be a CA")
	}
	if leaf.KeyUsage&(x509.KeyUsageCertSign|x509.KeyUsageCRLSign) != 0 {
		return "", nil, errors.New("SVID leaf MUST NOT carry keyCertSign/cRLSign")
	}
	for _, c := range certs {
		if rk, ok := c.PublicKey.(*rsa.PublicKey); ok && rk.E < 65537 {
			return "", nil, errors.New("RSA public exponent below 65537 is rejected")
		}
	}
	roots := x509.NewCertPool()
	for _, a := range anchors {
		roots.AddCert(a)
	}
	inter := x509.NewCertPool()
	for _, c := range certs[1:] {
		inter.AddCert(c)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, Intermediates: inter,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}}); err != nil {
		return "", nil, fmt.Errorf("chain validation failed: %w", err)
	}
	return id.String(), leaf, nil
}

// ---------------------------------------------------------------------------
// SPIFFE bundle (JWK Set)
// ---------------------------------------------------------------------------

type JWK struct {
	Kty string   `json:"kty"`
	Crv string   `json:"crv,omitempty"`
	X   string   `json:"x,omitempty"`
	Y   string   `json:"y,omitempty"`
	Use string   `json:"use"`
	X5c []string `json:"x5c,omitempty"`
	Kid string   `json:"kid,omitempty"`
}

type Bundle struct {
	Sequence    uint64 `json:"spiffe_sequence,omitempty"`
	RefreshHint int    `json:"spiffe_refresh_hint,omitempty"`
	Keys        []JWK  `json:"keys"`
}

func b64u(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// NewBundle builds a SPIFFE bundle carrying the given X.509 trust anchors.
func NewBundle(seq uint64, refresh int, anchors []*x509.Certificate) *Bundle {
	b := &Bundle{Sequence: seq, RefreshHint: refresh}
	for _, a := range anchors {
		ek, ok := a.PublicKey.(*ecdsa.PublicKey)
		if !ok {
			continue
		}
		size := (ek.Curve.Params().BitSize + 7) / 8
		b.Keys = append(b.Keys, JWK{Kty: "EC", Crv: "P-256", Use: "x509-svid",
			X: b64u(ek.X.FillBytes(make([]byte, size))), Y: b64u(ek.Y.FillBytes(make([]byte, size))),
			X5c: []string{base64.StdEncoding.EncodeToString(a.Raw)}})
	}
	return b
}

// AnchorsFromBundle extracts usable X.509 trust anchors (x509-svid entries whose
// certificate is a CA with keyCertSign). Other key material is ignored.
func AnchorsFromBundle(raw []byte) (*Bundle, []*x509.Certificate, error) {
	var b Bundle
	if err := json.Unmarshal(raw, &b); err != nil {
		return nil, nil, err
	}
	var out []*x509.Certificate
	for _, k := range b.Keys {
		if k.Use != "x509-svid" || len(k.X5c) == 0 {
			continue
		}
		der, err := base64.StdEncoding.DecodeString(k.X5c[0])
		if err != nil {
			continue
		}
		c, err := x509.ParseCertificate(der)
		if err != nil || !c.BasicConstraintsValid || !c.IsCA || (c.KeyUsage != 0 && c.KeyUsage&x509.KeyUsageCertSign == 0) {
			continue
		}
		out = append(out, c)
	}
	if len(out) == 0 {
		return &b, nil, errors.New("bundle carries no X.509 trust anchors (fail closed)")
	}
	return &b, out, nil
}

// ---------------------------------------------------------------------------
// Enrolled acquisition mode: PKCS#10 round-trip (MIAF credential provisioning)
// ---------------------------------------------------------------------------

// NewCSR exports a PKCS#10 CSR (PEM) for key. The optional spiffeID is advisory
// only: the issuer is authoritative for the identity it mints.
func NewCSR(k *ecdsa.PrivateKey, spiffeID string) ([]byte, error) {
	tmpl := &x509.CertificateRequest{SignatureAlgorithm: x509.ECDSAWithSHA256}
	if spiffeID != "" {
		if u, err := url.Parse(spiffeID); err == nil {
			tmpl.URIs = []*url.URL{u}
		}
	}
	der, err := x509.CreateCertificateRequest(rand.Reader, tmpl, k)
	if err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der}), nil
}

// ParseCSR parses a PEM (or DER) PKCS#10 CSR, verifies its proof of possession
// and enforces the MIAF cryptographic requirements on the requested key.
func ParseCSR(b []byte) (*x509.CertificateRequest, error) {
	der := b
	if blk, _ := pem.Decode(b); blk != nil {
		if blk.Type != "CERTIFICATE REQUEST" && blk.Type != "NEW CERTIFICATE REQUEST" {
			return nil, fmt.Errorf("PEM block %q is not a PKCS#10 CSR", blk.Type)
		}
		der = blk.Bytes
	}
	csr, err := x509.ParseCertificateRequest(der)
	if err != nil {
		return nil, fmt.Errorf("malformed PKCS#10 CSR: %w", err)
	}
	if err := csr.CheckSignature(); err != nil {
		return nil, fmt.Errorf("CSR proof of possession failed: %w", err)
	}
	if err := CheckKey(csr.PublicKey); err != nil {
		return nil, err
	}
	return csr, nil
}

// CheckKey enforces MIAF key parameters (ECDSA P-256/P-384, Ed25519, RSA>=3072 e>=65537).
func CheckKey(pub crypto.PublicKey) error {
	switch k := pub.(type) {
	case *ecdsa.PublicKey:
		if n := k.Curve.Params().Name; n != "P-256" && n != "P-384" {
			return fmt.Errorf("ECDSA curve %s is not permitted (P-256 or P-384)", n)
		}
	case ed25519.PublicKey:
	case *rsa.PublicKey:
		if k.N.BitLen() < 3072 || k.E < 65537 {
			return fmt.Errorf("RSA key %d bits / e=%d does not meet MIAF minimums", k.N.BitLen(), k.E)
		}
	default:
		return fmt.Errorf("unsupported public key type %T", pub)
	}
	return nil
}

// SamePublicKey reports whether two public keys are equal.
func SamePublicKey(a, b crypto.PublicKey) bool {
	da, e1 := x509.MarshalPKIXPublicKey(a)
	db, e2 := x509.MarshalPKIXPublicKey(b)
	return e1 == nil && e2 == nil && bytes.Equal(da, db)
}

// Fingerprint returns the SHA-256 fingerprint (hex) of a certificate.
func Fingerprint(c *x509.Certificate) string {
	s := sha256.Sum256(c.Raw)
	return fmt.Sprintf("%x", s[:])
}

// ChainAnchor returns the anchor (from anchors) that the presented chain
// validates to, or nil.
func ChainAnchor(chain []*x509.Certificate, anchors []*x509.Certificate) *x509.Certificate {
	if len(chain) == 0 {
		return nil
	}
	inter := x509.NewCertPool()
	for _, c := range chain[1:] {
		inter.AddCert(c)
	}
	for _, a := range anchors {
		roots := x509.NewCertPool()
		roots.AddCert(a)
		if _, err := chain[0].Verify(x509.VerifyOptions{Roots: roots, Intermediates: inter, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}}); err == nil {
			return a
		}
	}
	return nil
}
