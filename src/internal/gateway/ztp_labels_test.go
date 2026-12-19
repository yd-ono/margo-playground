package gateway

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"testing"
	"time"
)

// ztpGateway trusts one manufacturer and has edge-03 claimed with the label
// line=test-line; it returns the device certificate (IDevID) edge-03 presents.
func ztpGateway(t *testing.T) (*Gateway, []*x509.Certificate) {
	t.Helper()
	g := testGateway(t)
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Test Devices CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, _ := x509.ParseCertificate(caDER)
	devKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	dev := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "edge-03", SerialNumber: "KE-0003"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		KeyUsage: x509.KeyUsageDigitalSignature}
	devDER, err := x509.CreateCertificate(rand.Reader, dev, caCert, &devKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	devCert, _ := x509.ParseCertificate(devDER)
	g.Store.S.Manufacturers["kestrel"] = &Manufacturer{ID: "kestrel", Name: "Kestrel",
		CertPEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}))}
	k := claimKey("kestrel", "KE-0003")
	g.Store.S.Claims[k] = &DeviceClaim{Key: k, Manufacturer: "kestrel", Serial: "KE-0003", ClientID: "edge-03", Role: "device",
		Labels: map[string]string{"site": "Tokyo", "line": "test-line"}, Source: "operator", Status: "claimed"}
	return g, []*x509.Certificate{devCert}
}

func TestZeroTouchOnboardingAppliesClaimLabelsTheFirstTime(t *testing.T) {
	g, idevid := ztpGateway(t)
	cl, err := g.ztpOnboardLocked(idevid, "test")
	if err != nil {
		t.Fatal(err)
	}
	if cl.Labels["line"] != "test-line" || cl.Labels["site"] != "Tokyo" || cl.Labels["margo.org/onboarding"] != "zero-touch" {
		t.Errorf("When a device onboards for the first time it should get the claim's labels: %v", cl.Labels)
	}
}

func TestZeroTouchOnboardingAgainKeepsOperatorLabels(t *testing.T) {
	g, idevid := ztpGateway(t)
	if _, err := g.ztpOnboardLocked(idevid, "test"); err != nil {
		t.Fatal(err)
	}
	// the operator moves the device to line-1 and drops the site label
	cl := g.Store.S.Clients["edge-03"]
	cl.Labels = map[string]string{"line": "line-1", "margo.org/client-id": "edge-03", "margo.org/onboarding": "zero-touch"}
	// flightctl mode left the record without Margo credentials; back in standalone mode the device onboards again
	cl.SPIFFEID, cl.Status = "", "active"

	cl, err := g.ztpOnboardLocked(idevid, "test")
	if err != nil {
		t.Fatal(err)
	}
	if cl.Labels["line"] != "line-1" {
		t.Errorf("When a device onboards again the operator's label should stay: line=%q", cl.Labels["line"])
	}
	if _, ok := cl.Labels["site"]; ok {
		t.Errorf("When a device onboards again a label the operator removed should not come back from the claim: %v", cl.Labels)
	}
	if cl.Labels["margo.org/role"] != "device" || cl.Labels["margo.org/onboarding"] != "zero-touch" {
		t.Errorf("When a device onboards again the margo.org/ labels should describe this onboarding: %v", cl.Labels)
	}
}

func TestRegistrationLabels(t *testing.T) {
	fixed := func() map[string]string { return map[string]string{"margo.org/role": "device"} }
	initial := map[string]string{"site": "Tokyo", "line": "test-line", "margo.org/role": "gateway", "margo.org/simulated": "true"}
	got := registrationLabels(nil, fixed(), initial)
	if got["site"] != "Tokyo" || got["line"] != "test-line" || got["margo.org/role"] != "device" || got["margo.org/simulated"] != "true" {
		t.Errorf("When a device has no labels yet the initial labels should apply (fixed ones win): %v", got)
	}
	got = registrationLabels(map[string]string{"line": "line-1", "margo.org/role": "old"}, fixed(), initial)
	if got["line"] != "line-1" || got["site"] != "" || got["margo.org/role"] != "device" {
		t.Errorf("When the operator labelled the device before its labels should win over the initial ones: %v", got)
	}
	if got["margo.org/simulated"] != "true" {
		t.Errorf("When a claim carries a margo.org/ label it should always apply: %v", got)
	}
}

func TestEnrollmentRequestLabels(t *testing.T) {
	er := map[string]interface{}{"alias": "ztp-03", "site": "Osaka", "line": "line-9", "margo.org/serial": "NS-1",
		"margo.org/provisioned-name": "ztp-03", "margo.org/role": "device", "margo.org/k8s": "false"}
	fixed, initial := enrollmentRequestLabels(er)
	if fixed["margo.org/serial"] != "NS-1" || fixed["margo.org/k8s"] != "false" || len(fixed) != 2 {
		t.Errorf("The margo.org/ labels of the enrollment request should describe the enrollment: %v", fixed)
	}
	if initial["site"] != "Osaka" || initial["line"] != "line-9" || len(initial) != 2 {
		t.Errorf("site and line of the enrollment request should be the initial labels: %v", initial)
	}
	// a device approved by hand for the first time gets them; one approved again keeps the operator's
	if got := registrationLabels(nil, fixed, initial); got["site"] != "Osaka" || got["line"] != "line-9" {
		t.Errorf("When a device is approved for the first time it should get the request's site and line: %v", got)
	}
	fixed, initial = enrollmentRequestLabels(er)
	if got := registrationLabels(map[string]string{"site": "Osaka", "margo.org/role": "device"}, fixed, initial); got["line"] != "" {
		t.Errorf("When a device is approved again a label the operator removed should not come back: %v", got)
	}
}
