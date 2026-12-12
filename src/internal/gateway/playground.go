package gateway

// API playground: lets a UI user act as a Margo WFM Client and send real
// Workload Management API requests over mTLS to this WFM, to experience the
// interface first-hand (profiles, State Manifest with ETag/304, deployment
// YAMLs and bundles, status reports, problem details, retry semantics).

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/margo-demo/margo/pkg/margo"
	"github.com/margo-demo/margo/pkg/spiffe"
)

const PlaygroundClient = "ui-playground"

var playMu sync.Mutex
var playCert struct {
	cert, key []byte
	until     time.Time
	anchor    string
}

// ensurePlaygroundClient creates the virtual client relationship once.
func (g *Gateway) ensurePlaygroundClient() {
	g.Store.Lock()
	defer g.Store.Unlock()
	if _, ok := g.Store.S.Clients[PlaygroundClient]; ok {
		return
	}
	g.Store.S.Clients[PlaygroundClient] = &ClientRecord{ClientID: PlaygroundClient, Role: "virtual", Status: "active", CreatedAt: time.Now(),
		SPIFFEID: spiffe.ClientID(g.Cfg.TrustDomain, g.Cfg.WFMID, PlaygroundClient), AcquisitionMode: ModeInstalled,
		Settings: ClientSettings{PollingIntervalSeconds: 15}}
	_ = g.Store.SaveLocked()
	g.Events.Add(Event{Channel: "gateway", Client: PlaygroundClient, Summary: "virtual WFM client for the API playground added to the accepted-client policy"})
}

func (g *Gateway) playgroundCert() ([]byte, []byte) {
	playMu.Lock()
	defer playMu.Unlock()
	anchor := spiffe.Fingerprint(g.IssuingAnchor())
	if time.Now().After(playCert.until) || playCert.anchor != anchor {
		c, k, leaf, err := g.IssueClientSVID(PlaygroundClient, 4*time.Hour)
		if err == nil {
			playCert.cert, playCert.key, playCert.until, playCert.anchor = c, k, leaf.NotAfter.Add(-time.Hour), anchor
		}
	}
	return playCert.cert, playCert.key
}

type playRequest struct {
	Identity string            `json:"identity"` // client | none | foreign | rogue
	Method   string            `json:"method"`
	Path     string            `json:"path"`
	Headers  map[string]string `json:"headers"`
	Body     string            `json:"body"`
}

func (g *Gateway) apiPlayground(w http.ResponseWriter, r *http.Request) error {
	var req playRequest
	if err := readJSON(r, &req); err != nil {
		return err
	}
	req.Method = strings.ToUpper(req.Method)
	switch req.Method {
	case "GET", "POST", "PUT", "DELETE", "HEAD":
	default:
		return &APIError{Status: 400, Msg: "unsupported method"}
	}
	if !strings.HasPrefix(req.Path, "/api/v1/") {
		return &APIError{Status: 400, Msg: "path must start with /api/v1/"}
	}
	g.ensurePlaygroundClient()
	var certPEM, keyPEM []byte
	identity := "spiffe://" + g.Cfg.TrustDomain + "/margo/wfm/" + g.Cfg.WFMID + "/client/" + PlaygroundClient
	switch req.Identity {
	case "", "client":
		certPEM, keyPEM = g.playgroundCert()
	case "none":
		identity = "(no client certificate)"
	case "foreign": // valid chain, but another WFM's namespace
		k, _ := spiffe.NewKey()
		chain, _ := g.IssuerCA().IssueSVID(spiffe.ClientID(g.Cfg.TrustDomain, "another-wfm", PlaygroundClient), &k.PublicKey, time.Hour)
		certPEM, keyPEM = spiffe.CertsPEM(chain...), spiffe.KeyPEM(k)
		identity = chain[0].URIs[0].String()
	case "rogue": // right name, untrusted issuer
		rogue, _ := spiffe.NewRootCA("Rogue CA", g.Cfg.TrustDomain, time.Hour)
		k, _ := spiffe.NewKey()
		chain, _ := rogue.IssueSVID(spiffe.ClientID(g.Cfg.TrustDomain, g.Cfg.WFMID, PlaygroundClient), &k.PublicKey, time.Hour)
		certPEM, keyPEM = spiffe.CertsPEM(chain...), spiffe.KeyPEM(k)
		identity += " (issued by an untrusted CA)"
	default:
		return &APIError{Status: 400, Msg: "unknown identity"}
	}
	hc := g.mtlsClient(certPEM, keyPEM)
	tr := hc.Transport.(*http.Transport)
	tr.DisableCompression = true // show exactly what the WFM sends
	var tlsInfo map[string]interface{}
	base := tr.TLSClientConfig.VerifyPeerCertificate
	tr.TLSClientConfig.VerifyPeerCertificate = func(raw [][]byte, chains [][]*x509.Certificate) error {
		err := base(raw, chains)
		if c, e := x509.ParseCertificate(raw[0]); e == nil && len(c.URIs) == 1 {
			tlsInfo = map[string]interface{}{"serverSpiffeId": c.URIs[0].String(), "serverIssuer": c.Issuer.CommonName, "serverChain": len(raw)}
		}
		return err
	}
	var body io.Reader
	if req.Body != "" {
		body = strings.NewReader(req.Body)
	}
	hreq, err := http.NewRequest(req.Method, "https://127.0.0.1:8443"+req.Path, body)
	if err != nil {
		return &APIError{Status: 400, Msg: err.Error()}
	}
	for k, v := range req.Headers {
		if strings.TrimSpace(k) != "" {
			hreq.Header.Set(k, v)
		}
	}
	if req.Body != "" && hreq.Header.Get("Content-Type") == "" {
		hreq.Header.Set("Content-Type", "application/json")
	}
	start := time.Now()
	resp, err := hc.Do(hreq)
	out := map[string]interface{}{"identity": identity, "request": map[string]interface{}{"method": req.Method, "path": req.Path, "headers": hreq.Header, "body": req.Body}}
	if err != nil {
		out["error"] = "TLS / connection failed: " + strings.TrimPrefix(err.Error(), "Get \"https://127.0.0.1:8443"+req.Path+"\": ")
		out["durationMs"] = time.Since(start).Milliseconds()
		writeJSON(w, 200, out)
		return nil
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	out["status"] = resp.StatusCode
	out["statusText"] = http.StatusText(resp.StatusCode)
	out["headers"] = resp.Header
	out["durationMs"] = time.Since(start).Milliseconds()
	out["sizeBytes"] = len(raw)
	if resp.TLS != nil {
		if tlsInfo == nil {
			tlsInfo = map[string]interface{}{}
		}
		tlsInfo["version"] = tls.VersionName(resp.TLS.Version)
		tlsInfo["cipherSuite"] = tls.CipherSuiteName(resp.TLS.CipherSuite)
		out["tls"] = tlsInfo
	}
	display := raw
	if resp.Header.Get("Content-Encoding") == "gzip" || strings.Contains(resp.Header.Get("Content-Type"), "gzip") {
		if zr, err := gzip.NewReader(bytes.NewReader(raw)); err == nil {
			if d, err := io.ReadAll(zr); err == nil {
				display = d
				out["decoded"] = fmt.Sprintf("gzip: %d bytes on the wire, %d bytes decoded", len(raw), len(d))
			}
		}
	}
	if strings.Contains(resp.Header.Get("Content-Type"), "tar") {
		if names := tarNames(display); len(names) > 0 {
			out["body"] = "tar entries (name, size, sha256 digest of the content):\n" + strings.Join(names, "\n")
			out["binary"] = true
			writeJSON(w, 200, out)
			return nil
		}
	}
	if utf8.Valid(display) {
		out["body"] = string(display)
	} else {
		out["body"] = fmt.Sprintf("<%d bytes of binary data (tar archive of ApplicationDeployment YAMLs)>", len(display))
		out["binary"] = true
		if names := tarNames(display); len(names) > 0 {
			out["body"] = "tar entries:\n" + strings.Join(names, "\n")
		}
	}
	writeJSON(w, 200, out)
	return nil
}

func tarNames(b []byte) []string {
	tr := tar.NewReader(bytes.NewReader(b))
	var out []string
	for {
		h, err := tr.Next()
		if err != nil {
			break
		}
		data, _ := io.ReadAll(tr)
		out = append(out, fmt.Sprintf("%s  (%d bytes, %s)", h.Name, len(data), margo.Digest(data)))
	}
	return out
}
