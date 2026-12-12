package gateway

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/margo-demo/margo/pkg/margo"
	"github.com/margo-demo/margo/pkg/spiffe"
)

// serveMIS serves the MIAF Trust Domain discovery document and SPIFFE bundle
// over HTTPS. The server certificate chains to the infrastructure CA that is
// provisioned to clients as their initial-trust anchor (no TOFU).
func (g *Gateway) serveMIS(addr string) error {
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/margo", func(w http.ResponseWriter, r *http.Request) {
		doc := map[string]string{"trustDomain": g.Cfg.TrustDomain,
			"trustBundleUri": fmt.Sprintf("https://%s:%d/.well-known/spiffe/bundle.json", g.Cfg.ExternalHost, g.Cfg.MISPort)}
		body, _ := json.Marshal(doc)
		g.serveCached(w, r, "application/json", body, "mis", "discovery document")
	})
	mux.HandleFunc("/.well-known/spiffe/bundle.json", func(w http.ResponseWriter, r *http.Request) {
		body := g.BundleJSON()
		if body == nil {
			writeProblem(w, margo.NewProblem("spiffe-bundle-not-found", 404, "Bundle not found", "No SPIFFE bundle was found for the given Trust Domain.", r.URL.Path))
			return
		}
		g.noteBundleFetch(r)
		g.serveCached(w, r, "application/json", body, "mis", "SPIFFE trust bundle")
	})
	// Enrolled acquisition mode: PKCS#10 round-trip. Authorization is the
	// one-time enrollment authorization delivered through the provisioning
	// channel (first issuance) or the client's current valid SVID (renewal).
	mux.HandleFunc("/enroll/v1/svid", g.handleEnroll)
	tc := &tls.Config{MinVersion: tls.VersionTLS12, ClientAuth: tls.RequestClientCert}
	srv := &http.Server{Addr: addr, Handler: mux, TLSConfig: tc, ErrorLog: log.New(io.Discard, "", 0), ReadHeaderTimeout: 10 * time.Second}
	return srv.ListenAndServeTLS(filepath.Join(g.PKIDir, "tls-server.crt"), filepath.Join(g.PKIDir, "tls-server.key"))
}

// noteBundleFetch records which bundle sequence a client holds when it
// presents its SVID (optional TLS client auth) while refreshing — used to
// observe step 2 (propagation) of the rotation playbook.
func (g *Gateway) noteBundleFetch(r *http.Request) {
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		return
	}
	raw := make([][]byte, len(r.TLS.PeerCertificates))
	for i, c := range r.TLS.PeerCertificates {
		raw[i] = c.Raw
	}
	id, _, err := spiffe.VerifySVID(raw, g.Anchors(), g.Cfg.TrustDomain)
	if err != nil {
		return
	}
	g.Store.Lock()
	defer g.Store.Unlock()
	for _, c := range g.Store.S.Clients {
		if c.SPIFFEID == id {
			c.BundleSeqSeen = g.Store.S.Settings.MISSequence
			c.BundleFetchedAt = time.Now()
		}
	}
}

func (g *Gateway) handleEnroll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeProblem(w, margo.NewProblem("method-not-allowed", 405, "Method Not Allowed", "use POST with a PKCS#10 CSR", r.URL.Path))
		return
	}
	if ok, reset := g.limiter.Allow("mis-enroll|"+strings.Split(r.RemoteAddr, ":")[0], 30); !ok {
		p := margo.NewProblem("too-many-requests", 429, "Too Many Requests", "enrollment rate limit exceeded", r.URL.Path)
		p.RetryAfterSeconds = reset
		writeProblem(w, p)
		return
	}
	body, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if tok == r.Header.Get("Authorization") {
		tok = ""
	}
	var peer []*x509.Certificate
	if r.TLS != nil {
		peer = r.TLS.PeerCertificates
	}
	chain, client, err := g.EnrollCSR(body, tok, peer, strings.Split(r.RemoteAddr, ":")[0])
	if err != nil {
		var ee *enrollError
		if errors.As(err, &ee) {
			writeProblem(w, margo.NewProblem(ee.typ, ee.status, ee.title, ee.detail, r.URL.Path))
		} else {
			writeProblem(w, margo.NewProblem("internal-error", 500, "Internal Error", err.Error(), r.URL.Path))
		}
		g.Events.Add(Event{Channel: "mis", Method: "POST", Path: r.URL.Path, Status: statusOfErr(err), Summary: "enrollment rejected: " + err.Error()})
		return
	}
	out := spiffe.CertsPEM(chain...)
	w.Header().Set("Content-Type", "application/pem-certificate-chain")
	w.WriteHeader(201)
	_, _ = w.Write(out)
	g.Events.Add(Event{Channel: "mis", Method: "POST", Path: r.URL.Path, Status: 201, Client: client,
		Summary: "PKCS#10 CSR signed for " + client, Request: trimBody(body, 1500), Response: trimBody(out, 1500)})
}

func statusOfErr(err error) int {
	var ee *enrollError
	if errors.As(err, &ee) {
		return ee.status
	}
	return 500
}

func (g *Gateway) serveCached(w http.ResponseWriter, r *http.Request, ctype string, body []byte, ch, what string) {
	etag := `"` + margo.Digest(body) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "no-cache")
	status := 200
	if etagMatch(r.Header.Get("If-None-Match"), etag) && r.Header.Get("If-None-Match") != "" {
		status = 304
		w.WriteHeader(304)
	} else {
		w.Header().Set("Content-Type", ctype)
		w.WriteHeader(200)
		_, _ = w.Write(body)
	}
	g.Events.Add(Event{Channel: ch, Method: r.Method, Path: r.URL.Path, Status: status, Summary: what + " from " + r.RemoteAddr,
		Response: trimBody(body, 1500)})
}

// BundleJSON returns the current SPIFFE bundle (JWK Set) of the trust domain.
func (g *Gateway) BundleJSON() []byte {
	g.Store.RLock()
	seq := g.Store.S.Settings.MISSequence
	hint := g.Store.S.Settings.BundleRefreshHint
	g.Store.RUnlock()
	return g.bundleJSON(seq, hint)
}

// bundleJSON renders the bundle; usable while holding the store lock.
func (g *Gateway) bundleJSON(seq uint64, hint int) []byte {
	b := spiffe.NewBundle(seq, hint, g.Anchors())
	if len(b.Keys) == 0 {
		return nil
	}
	body, _ := json.MarshalIndent(b, "", "  ")
	return body
}
