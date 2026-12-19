package gateway

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/margo-demo/margo/pkg/spiffe"
)

// Flightctl is the south-bound client for the flightctl REST API (v1beta1).
type Flightctl struct {
	base   string
	http   *http.Client
	oidc   *oidcIssuer
	events *EventLog
	caPEM  []byte
}

func NewFlightctl(base, caFile string, o *oidcIssuer, ev *EventLog) (*Flightctl, error) {
	pool := x509.NewCertPool()
	ca, err := os.ReadFile(caFile)
	if err == nil {
		pool.AppendCertsFromPEM(ca)
	}
	return &Flightctl{base: strings.TrimSuffix(base, "/"), oidc: o, events: ev, caPEM: ca,
		http: &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}}, nil
}

type FctlError struct {
	Status int
	Body   string
}

func (e *FctlError) Error() string {
	return fmt.Sprintf("flightctl HTTP %d: %s", e.Status, trimBody([]byte(e.Body), 300))
}

// Do performs a request and decodes a JSON response into out (if non-nil).
func (f *Flightctl) Do(method, path string, body interface{}, out interface{}) error {
	var rd io.Reader
	var reqBody []byte
	if body != nil {
		reqBody, _ = json.Marshal(body)
		rd = bytes.NewReader(reqBody)
	}
	req, err := http.NewRequest(method, f.base+"/api/v1"+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+f.oidc.Token())
	if body != nil {
		ct := "application/json"
		if method == http.MethodPatch {
			ct = "application/json-patch+json"
		}
		req.Header.Set("Content-Type", ct)
	}
	resp, err := f.http.Do(req)
	if err != nil {
		f.events.Add(Event{Channel: "flightctl", Method: method, Path: "/api/v1" + path, Summary: err.Error()})
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if method != http.MethodGet || resp.StatusCode >= 300 {
		f.events.Add(Event{Channel: "flightctl", Method: method, Path: "/api/v1" + path, Status: resp.StatusCode,
			Request: trimBody(reqBody, 6000), Response: trimBody(b, 1500)})
	}
	if resp.StatusCode >= 300 {
		return &FctlError{Status: resp.StatusCode, Body: string(b)}
	}
	if out != nil && len(b) > 0 {
		return json.Unmarshal(b, out)
	}
	return nil
}

type fList struct {
	Items []map[string]interface{} `json:"items"`
}

func (f *Flightctl) ListEnrollmentRequests() ([]map[string]interface{}, error) {
	var l fList
	err := f.Do(http.MethodGet, "/enrollmentrequests", nil, &l)
	return l.Items, err
}

func (f *Flightctl) ListDevices() ([]map[string]interface{}, error) {
	var l fList
	err := f.Do(http.MethodGet, "/devices", nil, &l)
	return l.Items, err
}

func (f *Flightctl) GetDevice(name string) (map[string]interface{}, error) {
	var d map[string]interface{}
	err := f.Do(http.MethodGet, "/devices/"+name, nil, &d)
	return d, err
}

// LastSeen returns when flightctl last heard from the device's agent. The Device
// resource does not carry it (status.lastSeen is not returned by the flightctl
// API); it has its own endpoint, which answers 204 while the device has not
// reported yet.
func (f *Flightctl) LastSeen(name string) (string, error) {
	var l struct {
		LastSeen string `json:"lastSeen"`
	}
	err := f.Do(http.MethodGet, "/devices/"+name+"/lastseen", nil, &l)
	return l.LastSeen, err
}

func (f *Flightctl) GetEnrollmentRequest(name string) (map[string]interface{}, error) {
	var er map[string]interface{}
	err := f.Do(http.MethodGet, "/enrollmentrequests/"+name, nil, &er)
	return er, err
}

func (f *Flightctl) Approve(er string, labels map[string]string) error {
	return f.Do(http.MethodPut, "/enrollmentrequests/"+er+"/approval",
		map[string]interface{}{"approved": true, "labels": labels}, nil)
}

func (f *Flightctl) Reject(er string) error {
	return f.Do(http.MethodPut, "/enrollmentrequests/"+er+"/approval",
		map[string]interface{}{"approved": false, "reason": "Rejected from Margo catalog UI"}, nil)
}

func (f *Flightctl) DeleteEnrollmentRequest(name string) error {
	return f.Do(http.MethodDelete, "/enrollmentrequests/"+name, nil, nil)
}

// ReplaceDeviceSpec replaces the device spec (keeping metadata).
func (f *Flightctl) ReplaceDeviceSpec(name string, spec map[string]interface{}) error {
	d, err := f.GetDevice(name)
	if err != nil {
		return err
	}
	md, _ := d["metadata"].(map[string]interface{})
	obj := map[string]interface{}{
		"apiVersion": "flightctl.io/v1beta1", "kind": "Device",
		"metadata": map[string]interface{}{"name": name, "labels": md["labels"]},
		"spec":     spec,
	}
	return f.Do(http.MethodPut, "/devices/"+name, obj, nil)
}

func (f *Flightctl) SetDeviceLabels(name string, labels map[string]string) error {
	d, err := f.GetDevice(name)
	if err != nil {
		return err
	}
	obj := map[string]interface{}{"apiVersion": "flightctl.io/v1beta1", "kind": "Device",
		"metadata": map[string]interface{}{"name": name, "labels": labels}, "spec": d["spec"]}
	return f.Do(http.MethodPut, "/devices/"+name, obj, nil)
}

func (f *Flightctl) Decommission(name string) error {
	return f.Do(http.MethodPut, "/devices/"+name+"/decommission",
		map[string]interface{}{"target": "Unenroll"}, nil)
}

func (f *Flightctl) DeleteDevice(name string) error {
	return f.Do(http.MethodDelete, "/devices/"+name, nil, nil)
}

// AgentConfig produces a flightctl agent config.yaml (Day-0 provisioning) with
// an embedded enrollment certificate, exactly as `flightctl certificate request
// --signer=enrollment` does: create a CSR resource, wait for issuance, then
// combine it with the enrollment service information.
func (f *Flightctl) AgentConfig(name string) (string, error) {
	k, err := spiffe.NewKey()
	if err != nil {
		return "", err
	}
	suffix := make([]byte, 3)
	_, _ = rand.Read(suffix)
	csrName := fmt.Sprintf("%s-enroll-%s", name, hex.EncodeToString(suffix))
	der, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		SignatureAlgorithm: x509.ECDSAWithSHA256, Subject: pkix.Name{CommonName: csrName}}, k)
	if err != nil {
		return "", err
	}
	csrPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der})
	exp := int32(365 * 24 * 3600)
	csr := map[string]interface{}{
		"apiVersion": "v1beta1", "kind": "CertificateSigningRequest",
		"metadata": map[string]interface{}{"name": csrName},
		"spec": map[string]interface{}{"request": base64.StdEncoding.EncodeToString(csrPEM), "signerName": "flightctl.io/enrollment",
			"usages": []string{"clientAuth", "CA:false"}, "expirationSeconds": exp},
	}
	if err := f.Do(http.MethodPost, "/certificatesigningrequests", csr, nil); err != nil {
		return "", err
	}
	var cfg struct {
		EnrollmentService struct {
			Authentication struct {
				ClientCertificateData string `json:"client-certificate-data"`
			} `json:"authentication"`
			Service struct {
				CertificateAuthorityData string `json:"certificate-authority-data"`
				Server                   string `json:"server"`
			} `json:"service"`
			EnrollmentUIEndpoint string `json:"enrollment-ui-endpoint"`
		} `json:"enrollment-service"`
	}
	var cert string
	for i := 0; i < 30; i++ {
		var c map[string]interface{}
		if err := f.Do(http.MethodGet, "/certificatesigningrequests/"+csrName, nil, &c); err == nil {
			if st, ok := c["status"].(map[string]interface{}); ok {
				if s, ok := st["certificate"].(string); ok && s != "" {
					cert = s
					break
				}
			}
		}
		time.Sleep(time.Second)
	}
	if cert == "" {
		return "", fmt.Errorf("enrollment certificate was not issued")
	}
	if err := f.Do(http.MethodGet, "/enrollmentconfig", nil, &cfg); err != nil {
		return "", err
	}
	certPEM, err := base64.StdEncoding.DecodeString(cert)
	if err != nil {
		certPEM = []byte(cert)
	}
	caData := cfg.EnrollmentService.Service.CertificateAuthorityData
	if caData == "" {
		caData = base64.StdEncoding.EncodeToString(f.caPEM)
	}
	b64 := func(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
	return fmt.Sprintf(`enrollment-service:
  authentication:
    client-certificate-data: %s
    client-key-data: %s
  service:
    certificate-authority-data: %s
    server: %s
  enrollment-ui-endpoint: %s
spec-fetch-interval: 10s
status-update-interval: 15s
default-labels:
  margo.org/provisioned-name: %s
`, b64(certPEM), b64(spiffe.KeyPEM(k)), caData, cfg.EnrollmentService.Service.Server,
		cfg.EnrollmentService.EnrollmentUIEndpoint, name), nil
}
