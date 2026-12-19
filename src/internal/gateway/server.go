// Package gateway implements the Margo WFM Gateway: the north-bound side speaks
// the Margo specification (Workload Management API over mTLS, MIAF discovery and
// trust bundle, Application Registry consumption, Application Description /
// ApplicationDeployment documents), the south-bound side drives flightctl.
package gateway

import (
	"crypto/ecdsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/margo-demo/margo/pkg/margo"
	"github.com/margo-demo/margo/pkg/oci"
	"github.com/margo-demo/margo/pkg/spiffe"
)

type Config struct {
	DataDir      string
	TrustDomain  string
	WFMID        string
	ExternalHost string // address of the host as seen by edge devices
	WFMHost      string // address of the Margo Workload Management API (port 443)
	WFMPort      int    // externally published port of the WM API (443)
	MISPort      int
	RegistryHost string // registry address as seen by devices (host:port)
	RegistryAPI  string // registry address used by the gateway itself
	// Southbound selects the deployment mode:
	//   "none"      — standalone Margo: the WFM clients install workloads themselves
	//                 (no fleet manager underneath; devices are provisioned directly)
	//   "flightctl" — the gateway translates desired state into flightctl device specs
	Southbound     string
	SSHKey         string // device-owner maintenance key (standalone terminal)
	SSHUser        string
	FlightctlAPI   string
	FlightctlCA    string
	FlightctlAgent string // agent endpoint as seen by devices
	OIDCIssuer     string
	ClientImage    string // margo-wfm-client container image (as seen by devices)
	OtelImage      string
	OtelK8sChart   string // device-owner collector chart for Kubernetes devices
	CentralOTLP    string // central collector endpoint (opt-in export)
	PrometheusURL  string
	UIURL          string
}

func ConfigFromEnv() Config {
	g := func(k, d string) string {
		if v := os.Getenv(k); v != "" {
			return v
		}
		return d
	}
	var c Config
	c.DataDir = g("DATA_DIR", "/data")
	c.TrustDomain = g("TRUST_DOMAIN", "margo.demo")
	c.WFMID = g("WFM_ID", "flightctl-wfm")
	c.ExternalHost = g("EXTERNAL_HOST", "192.168.150.1")
	c.WFMHost = g("WFM_HOST", c.ExternalHost)
	fmt.Sscan(g("WFM_PORT", "443"), &c.WFMPort)
	fmt.Sscan(g("MIS_PORT", "9443"), &c.MISPort)
	c.RegistryHost = g("REGISTRY_HOST", c.ExternalHost+":5050")
	c.RegistryAPI = g("REGISTRY_API", "margo-registry:5000")
	c.Southbound = g("SOUTHBOUND", "none")
	c.SSHKey = g("SSH_KEY", "/ssh/id_ed25519")
	c.SSHUser = g("SSH_USER", "margo")
	c.FlightctlAPI = g("FLIGHTCTL_API", "https://margo-flightctl-api:3443")
	c.FlightctlCA = g("FLIGHTCTL_CA", "/flightctl/ca.crt")
	c.FlightctlAgent = g("FLIGHTCTL_AGENT", "https://"+c.ExternalHost+":7443")
	c.OIDCIssuer = g("OIDC_ISSUER", "http://margo-gateway:8090/oidc")
	c.ClientImage = g("CLIENT_IMAGE", c.RegistryHost+"/margo/platform/margo-wfm-client:1.0.0")
	c.OtelImage = g("OTEL_IMAGE", c.RegistryHost+"/margo/platform/otel-collector:0.115.1")
	c.OtelK8sChart = g("OTEL_K8S_CHART", c.RegistryHost+"/margo/platform/charts/margo-otel-k8s:0.1.1")
	c.CentralOTLP = g("CENTRAL_OTLP", "http://"+c.ExternalHost+":4318")
	c.PrometheusURL = g("PROMETHEUS_URL", "http://margo-prometheus:9090")
	c.UIURL = g("UI_URL", "http://"+c.ExternalHost+":8800")
	return c
}

// Gateway is the running WFM gateway.
type Gateway struct {
	Cfg      Config
	Store    *Store
	PKIDir   string
	Infra    *spiffe.CA // infrastructure TLS CA (initial-trust anchor for MIS/registry)
	pkiMu    sync.RWMutex
	root     *spiffe.CA          // current trust anchor of the trust domain
	issuing  *spiffe.CA          // current issuing intermediate (MIS)
	nextRoot *spiffe.CA          // successor anchor during a rotation
	nextIss  *spiffe.CA          // successor issuing CA during a rotation
	anchors  []*x509.Certificate // anchors published in the Trust Bundle
	rotPhase string
	wfmCert  tls.Certificate
	wfmMu    sync.RWMutex
	Events   *EventLog
	Fctl     *Flightctl
	Registry *oci.Client
	oidc     *oidcIssuer
	limiter  *rateLimiter
	syncCh   chan string
	blobs    *blobCache
}

func New(cfg Config) (*Gateway, error) {
	g := &Gateway{Cfg: cfg, PKIDir: filepath.Join(cfg.DataDir, "pki"), Events: NewEventLog(3000), syncCh: make(chan string, 64)}
	if err := os.MkdirAll(g.PKIDir, 0o700); err != nil {
		return nil, err
	}
	st, err := OpenStore(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	g.Store = st
	if err := g.loadPKI(); err != nil {
		return nil, fmt.Errorf("pki: %w", err)
	}
	g.blobs = newBlobCache(filepath.Join(cfg.DataDir, "blobs"))
	g.rerenderLegacyDeployments()
	pool := x509.NewCertPool()
	pool.AddCert(g.Infra.Cert)
	g.Registry = oci.NewClient(cfg.RegistryAPI, pool)
	g.Registry.Trace = func(m, u string, s int, note string) {
		g.Events.Add(Event{Channel: "registry", Method: m, Path: u, Status: s, Summary: note})
	}
	g.oidc, err = newOIDCIssuer(g.PKIDir, cfg.OIDCIssuer)
	if err != nil {
		return nil, err
	}
	if cfg.Southbound == "flightctl" {
		g.Fctl, err = NewFlightctl(cfg.FlightctlAPI, cfg.FlightctlCA, g.oidc, g.Events)
		if err != nil {
			return nil, err
		}
	}
	g.limiter = newRateLimiter()
	return g, nil
}

// InitPKI creates (once) the Margo trust domain CA hierarchy and the
// infrastructure TLS CA with server certificates for MIS and the registry.
func InitPKI(dir, td string, hosts []string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, "root.crt")); err != nil {
		root, err := spiffe.NewRootCA("Margo Trust Domain Root CA ("+td+")", td, 10*365*24*time.Hour)
		if err != nil {
			return err
		}
		inter, err := root.NewIntermediate("Margo MIS Issuing CA", 3*365*24*time.Hour)
		if err != nil {
			return err
		}
		if err := spiffe.SaveCA(dir, "root", root); err != nil {
			return err
		}
		if err := spiffe.SaveCA(dir, "issuing", inter); err != nil {
			return err
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "infra-ca.crt")); err != nil {
		infra, err := spiffe.NewRootCA("Margo Demo Infrastructure TLS CA", "", 10*365*24*time.Hour)
		if err != nil {
			return err
		}
		if err := spiffe.SaveCA(dir, "infra-ca", infra); err != nil {
			return err
		}
	}
	infra, err := spiffe.LoadCA(dir, "infra-ca")
	if err != nil {
		return err
	}
	var dns []string
	var ips []net.IP
	for _, h := range hosts {
		if ip := net.ParseIP(h); ip != nil {
			ips = append(ips, ip)
		} else {
			dns = append(dns, h)
		}
	}
	for _, name := range []string{"tls-server"} {
		if _, err := os.Stat(filepath.Join(dir, name+".crt")); err == nil {
			continue
		}
		certs, key, err := infra.IssueTLSServer("margo-infra", dns, ips, 5*365*24*time.Hour)
		if err != nil {
			return err
		}
		_ = os.WriteFile(filepath.Join(dir, name+".crt"), spiffe.CertsPEM(certs...), 0o644)
		_ = os.WriteFile(filepath.Join(dir, name+".key"), spiffe.KeyPEM(key), 0o600)
	}
	return os.WriteFile(filepath.Join(dir, "margo-infra-ca.crt"), spiffe.CertsPEM(infra.Cert), 0o644)
}

// Standalone reports whether the WFM runs without a fleet manager underneath.
func (g *Gateway) Standalone() bool { return g.Fctl == nil }

func (g *Gateway) InfraCAPEM() []byte { return spiffe.CertsPEM(g.Infra.Cert) }

// Run starts all listeners and background loops.
func (g *Gateway) Run() error {
	go g.syncLoop()
	go g.fleetLoop()
	if g.Fctl != nil {
		go g.enrollmentLoop()
		go g.adapterLoop()
	}
	go g.maintenanceLoop()
	errc := make(chan error, 4)
	go func() { errc <- g.serveWFM(":8443") }()
	go func() { errc <- g.serveWFM(":443") }()
	go func() { errc <- g.serveMIS(":9443") }()
	go func() { errc <- http.ListenAndServe(":8090", g.oidc.handler()) }()
	go func() { errc <- http.ListenAndServe(":8080", g.northHandler()) }()
	log.Printf("margo gateway mode: southbound=%s", g.Cfg.Southbound)
	log.Printf("margo gateway running: WM API :443/:8443 (%s:%d), MIS :9443, north :8080, oidc :8090", g.Cfg.WFMHost, g.Cfg.WFMPort)
	return <-errc
}

// ---------------------------------------------------------------------------
// HTTP helpers
// ---------------------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeProblem(w http.ResponseWriter, p *margo.Problem) {
	w.Header().Set("Content-Type", margo.MediaProblem)
	if p.RetryAfterSeconds > 0 {
		w.Header().Set("Retry-After", fmt.Sprint(p.RetryAfterSeconds))
	}
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(p)
}

func trimBody(b []byte, n int) string {
	s := string(b)
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

func pathAfter(p, prefix string) string { return strings.TrimPrefix(p, prefix) }

// keyPublic returns the ECDSA public key (helper for tests/UI).
func keyPublic(k *ecdsa.PrivateKey) *ecdsa.PublicKey { return &k.PublicKey }
