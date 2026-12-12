package spiffe

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"testing"
	"time"
)

func TestCSRRoundTripAndRotation(t *testing.T) {
	root, _ := NewRootCA("old", "td.example", time.Hour)
	iss, _ := root.NewIntermediate("old-iss", time.Hour)
	k, _ := NewKey()
	csrPEM, err := NewCSR(k, "spiffe://td.example/margo/wfm/w/client/asked")
	if err != nil {
		t.Fatal(err)
	}
	csr, err := ParseCSR(csrPEM)
	if err != nil {
		t.Fatal(err)
	}
	chain, err := iss.IssueSVID("spiffe://td.example/margo/wfm/w/client/c1", csr.PublicKey, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if !SamePublicKey(chain[0].PublicKey, &k.PublicKey) {
		t.Fatal("leaf does not certify key")
	}
	raw := [][]byte{chain[0].Raw, chain[1].Raw}
	if id, _, err := VerifySVID(raw, []*x509.Certificate{root.Cert}, "td.example"); err != nil || id != "spiffe://td.example/margo/wfm/w/client/c1" {
		t.Fatalf("verify: %v %s", err, id)
	}
	// rotation overlap: both anchors accepted; after retirement the old chain fails
	newRoot, _ := NewRootCA("new", "td.example", time.Hour)
	if _, _, err := VerifySVID(raw, []*x509.Certificate{root.Cert, newRoot.Cert}, "td.example"); err != nil {
		t.Fatalf("overlap: %v", err)
	}
	if ChainAnchor(chain, []*x509.Certificate{newRoot.Cert, root.Cert}) != root.Cert {
		t.Fatal("ChainAnchor")
	}
	if _, _, err := VerifySVID(raw, []*x509.Certificate{newRoot.Cert}, "td.example"); err == nil {
		t.Fatal("retired anchor still accepted")
	}
	// weak curve rejected
	wk, _ := ecdsa.GenerateKey(elliptic.P224(), rand.Reader)
	der, _ := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{}, wk)
	if _, err := ParseCSR(der); err == nil {
		t.Fatal("P-224 accepted")
	}
}
