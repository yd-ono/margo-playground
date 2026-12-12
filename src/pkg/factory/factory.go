// Package factory plays the device manufacturer for zero-touch onboarding:
// a manufacturer CA and IDevIDs (initial device identities) installed at the
// factory — an X.509 client certificate whose subject carries the device's
// serial number (in the spirit of IEEE 802.1AR / FDO device credentials).
package factory

import (
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"time"

	"github.com/margo-demo/margo/pkg/spiffe"
)

type CA struct {
	Cert *x509.Certificate
	Key  *ecdsa.PrivateKey
}

// Init loads the manufacturer CA from dir or creates it.
func Init(dir, name string) (*CA, error) {
	if ca, err := Load(dir); err == nil {
		return ca, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	k, err := spiffe.NewKey()
	if err != nil {
		return nil, err
	}
	sn, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	tpl := &x509.Certificate{SerialNumber: sn, Subject: pkix.Name{CommonName: name + " Device CA", Organization: []string{name}},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(25, 0, 0), IsCA: true, BasicConstraintsValid: true,
		MaxPathLen: 0, MaxPathLenZero: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	if err != nil {
		return nil, err
	}
	cert, _ := x509.ParseCertificate(der)
	if err := os.WriteFile(filepath.Join(dir, "ca.crt"), spiffe.CertsPEM(cert), 0o644); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, "ca.key"), spiffe.KeyPEM(k), 0o600); err != nil {
		return nil, err
	}
	return &CA{Cert: cert, Key: k}, nil
}

func Load(dir string) (*CA, error) {
	cb, err := os.ReadFile(filepath.Join(dir, "ca.crt"))
	if err != nil {
		return nil, err
	}
	kb, err := os.ReadFile(filepath.Join(dir, "ca.key"))
	if err != nil {
		return nil, err
	}
	certs, err := spiffe.ParseCertsPEM(cb)
	if err != nil {
		return nil, err
	}
	k, err := spiffe.ParseKeyPEM(kb)
	if err != nil {
		return nil, err
	}
	return &CA{Cert: certs[0], Key: k}, nil
}

// IDevID issues the device identity for a serial number (key generated here,
// at the "factory", and installed on the device together with the certificate).
func (ca *CA) IDevID(serial, model string) (certPEM, keyPEM []byte, err error) {
	k, err := spiffe.NewKey()
	if err != nil {
		return nil, nil, err
	}
	sn, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	org := ca.Cert.Subject.Organization
	tpl := &x509.Certificate{SerialNumber: sn,
		Subject:   pkix.Name{CommonName: fmt.Sprintf("%s %s", model, serial), SerialNumber: serial, Organization: org},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(20, 0, 0),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tpl, ca.Cert, &k.PublicKey, ca.Key)
	if err != nil {
		return nil, nil, err
	}
	c, _ := x509.ParseCertificate(der)
	return spiffe.CertsPEM(c), spiffe.KeyPEM(k), nil
}
