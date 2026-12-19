package gateway

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/margo-demo/margo/pkg/margo"
	"github.com/margo-demo/margo/pkg/spiffe"
)

type ctxKey string

const ctxClient ctxKey = "client"

// wfmTLSConfig: TLS 1.3 only (TLS 1.2 fallback disabled by default), client
// certificate required and validated as an X.509-SVID of this trust domain with
// the exact WFM Client SPIFFE ID shape under this WFM's wfm-id.
func (g *Gateway) wfmTLSConfig() *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS13,
		ClientAuth: tls.RequireAnyClientCert,
		NextProtos: []string{"http/1.1"},
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			g.wfmMu.RLock()
			defer g.wfmMu.RUnlock()
			c := g.wfmCert
			return &c, nil
		},
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			id, _, err := spiffe.VerifySVID(raw, g.Anchors(), g.Cfg.TrustDomain)
			if err != nil {
				g.Events.Add(Event{Channel: "margo-wm", Summary: "mTLS rejected: " + err.Error(), Status: 0})
				return err
			}
			td, wfm, _, err := spiffe.ParseClientID(id)
			if err != nil {
				g.Events.Add(Event{Channel: "margo-wm", Summary: "mTLS rejected: " + err.Error()})
				return err
			}
			if td != g.Cfg.TrustDomain || wfm != g.Cfg.WFMID {
				err := fmt.Errorf("client %s is not in this WFM's namespace", id)
				g.Events.Add(Event{Channel: "margo-wm", Summary: "mTLS rejected: " + err.Error()})
				return err
			}
			return nil
		},
	}
}

func (g *Gateway) serveWFM(addr string) error {
	srv := &http.Server{Addr: addr, Handler: g.wfmHandler(), TLSConfig: g.wfmTLSConfig(),
		TLSNextProto:      map[string]func(*http.Server, *tls.Conn, http.Handler){}, // HTTP/1.1 only
		ReadHeaderTimeout: 10 * time.Second, ErrorLog: log.New(io.Discard, "", 0)}
	return srv.ListenAndServeTLS("", "")
}

// recorder captures the response for the interface monitor.
type recorder struct {
	http.ResponseWriter
	status int
	buf    bytes.Buffer
}

func (r *recorder) WriteHeader(s int) { r.status = s; r.ResponseWriter.WriteHeader(s) }
func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = 200
	}
	if r.buf.Len() < 4096 {
		r.buf.Write(b)
	}
	return r.ResponseWriter.Write(b)
}

func (g *Gateway) wfmHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Caller identity is the authenticated SPIFFE ID — never taken from the request.
		var clientID, spiffeID string
		if r.TLS != nil && len(r.TLS.PeerCertificates) > 0 && len(r.TLS.PeerCertificates[0].URIs) == 1 {
			spiffeID = r.TLS.PeerCertificates[0].URIs[0].String()
			_, _, clientID, _ = spiffe.ParseClientID(spiffeID)
		}
		var reqBody []byte
		if r.Body != nil {
			reqBody, _ = io.ReadAll(io.LimitReader(r.Body, 4<<20))
			r.Body = io.NopCloser(bytes.NewReader(reqBody))
		}
		rec := &recorder{ResponseWriter: w}
		defer func() {
			hdr := []string{}
			for _, h := range []string{"ETag", "Cache-Control", "Content-Type", "Retry-After", "Content-Encoding"} {
				if v := rec.Header().Get(h); v != "" {
					hdr = append(hdr, h+": "+v)
				}
			}
			for _, h := range []string{"If-None-Match", "Accept"} {
				if v := r.Header.Get(h); v != "" {
					hdr = append(hdr, "> "+h+": "+v)
				}
			}
			resp := rec.buf.String()
			if strings.Contains(rec.Header().Get("Content-Type"), "gzip") || rec.Header().Get("Content-Encoding") != "" {
				resp = fmt.Sprintf("<%d bytes binary>", rec.buf.Len())
			}
			g.Events.Add(Event{Channel: "margo-wm", Client: clientID, Method: r.Method, Path: r.URL.EscapedPath(), Status: rec.status,
				Request: trimBody(reqBody, 4000), Response: trimBody([]byte(resp), 4000), Headers: strings.Join(hdr, "\n")})
		}()

		g.Store.Lock()
		cl := g.Store.S.Clients[clientID]
		if cl != nil {
			cl.LastSeen = time.Now()
		}
		maint := g.Store.S.Settings.MaintenanceMode
		limit := g.Store.S.Settings.RateLimitPerMinute
		g.Store.Unlock()

		// Authorization: explicit accepted-client policy keyed on the SPIFFE ID.
		if cl == nil || cl.Status != "active" || cl.SPIFFEID != spiffeID {
			detail := "The WFM Client is not in the accepted-client policy."
			if cl != nil && cl.Status == "retired" {
				detail = "The WFM Client relationship has been retired by local policy."
			}
			writeProblem(rec, margo.NewProblem("not-authorized", 403, "Not Authorized", detail, r.URL.EscapedPath()))
			return
		}
		if maint {
			p := margo.NewProblem("", 503, "Service Unavailable", "The WFM is in a maintenance window.", r.URL.EscapedPath())
			p.RetryAfterSeconds = 30
			writeProblem(rec, p)
			return
		}
		if ok, wait := g.limiter.Allow(clientID, limit); !ok {
			p := margo.NewProblem("", 429, "Too Many Requests", "Request rate limit exceeded for this WFM Client.", r.URL.EscapedPath())
			p.RetryAfterSeconds = wait
			writeProblem(rec, p)
			return
		}
		ctx := context.WithValue(r.Context(), ctxClient, clientID)
		r = r.WithContext(ctx)
		p := r.URL.Path
		// {workloadTargetId} is one path segment: a child id arrives with each "/"
		// percent-encoded as %2F and is percent-decoded here (profiles §Route Parameters)
		ep := r.URL.EscapedPath()
		switch {
		case strings.HasPrefix(ep, "/api/v1/profile/mapping/"):
			if id, ok := targetSegment(rec, r, strings.TrimPrefix(ep, "/api/v1/profile/mapping/")); ok {
				g.handleMapping(rec, r, clientID, id)
			}
		case strings.HasPrefix(ep, "/api/v1/profile/"):
			if id, ok := targetSegment(rec, r, strings.TrimPrefix(ep, "/api/v1/profile/")); ok {
				g.handleProfile(rec, r, clientID, id)
			}
		case p == "/api/v1/deployments":
			g.handleManifest(rec, r, cl.ClientID)
		case strings.HasPrefix(p, "/api/v1/deployments/") && strings.HasSuffix(p, "/status"):
			g.handleStatus(rec, r, clientID, strings.TrimSuffix(strings.TrimPrefix(p, "/api/v1/deployments/"), "/status"))
		case strings.HasPrefix(p, "/api/v1/deployments/"):
			g.handleDeploymentYAML(rec, r, clientID, strings.TrimPrefix(p, "/api/v1/deployments/"))
		case strings.HasPrefix(p, "/api/v1/bundles/"):
			g.handleBundle(rec, r, clientID, strings.TrimPrefix(p, "/api/v1/bundles/"))
		case p == "/api/v1/"+ExtensionKey+"/client-config":
			g.handleClientConfig(rec, r, clientID) // vendor extension (specification-extensions)
		default:
			writeProblem(rec, margo.NewProblem("", 404, "Not Found", "no such endpoint", p))
		}
	})
}

func methodNotAllowed(w http.ResponseWriter, r *http.Request) {
	writeProblem(w, margo.NewProblem("", 405, "Method Not Allowed", r.Method+" is not supported here", r.URL.EscapedPath()))
}

// targetSegment percent-decodes the {workloadTargetId} route parameter. The
// parameter is a single path segment, so a path that still contains a literal
// "/" (a child id sent without encoding its separators as %2F) matches no route.
func targetSegment(w http.ResponseWriter, r *http.Request, seg string) (string, bool) {
	if seg == "" || strings.Contains(seg, "/") {
		writeProblem(w, margo.NewProblem("", 404, "Not Found",
			"no such endpoint: {workloadTargetId} is a single path segment; each \"/\" separator of a child workloadTargetId MUST be percent-encoded as %2F", r.URL.EscapedPath()))
		return "", false
	}
	id, err := url.PathUnescape(seg)
	if err != nil {
		writeProblem(w, margo.NewProblem("", 400, "Bad Request", "malformed percent-encoding in the {workloadTargetId} route parameter", r.URL.EscapedPath()))
		return "", false
	}
	return id, true
}

// --- Profile ----------------------------------------------------------------------

func (g *Gateway) handleProfile(w http.ResponseWriter, r *http.Request, client, id string) {
	if !margo.ValidWorkloadTargetID(id) {
		writeProblem(w, margo.NewProblem("invalid-request", 400, "Invalid Request", "workloadTargetId MUST contain only unreserved characters", r.URL.EscapedPath()))
		return
	}
	parent := ""
	if i := strings.LastIndex(id, "/"); i > 0 {
		parent = id[:i]
	}
	switch r.Method {
	case http.MethodPut:
		body, _ := io.ReadAll(r.Body)
		prof, kind, ferrs := margo.ParseProfile(body)
		if kind == "invalid-request" {
			p := margo.NewProblem("invalid-request", 400, "Invalid Request", "Malformed request body.", r.URL.EscapedPath())
			p.Errors = ferrs
			writeProblem(w, p)
			return
		}
		if kind == "semantic-error" {
			p := margo.NewProblem("semantic-error", 422, "Semantic Error", "Request body includes a semantic error.", r.URL.EscapedPath())
			p.Errors = ferrs
			writeProblem(w, p)
			return
		}
		g.Store.Lock()
		defer g.Store.Unlock()
		if parent != "" {
			if _, ok := g.Store.S.Targets[TargetKey(client, parent)]; !ok {
				writeProblem(w, margo.NewProblem("gateway-not-found", 404, "Gateway not found",
					"No gateway was found for the client for the given child workloadTargetId.", r.URL.EscapedPath()))
				return
			}
		}
		k := TargetKey(client, id)
		now := time.Now()
		t, exists := g.Store.S.Targets[k]
		if !exists {
			t = &TargetRecord{ClientID: client, WorkloadTargetID: id, Parent: parent, CreatedAt: now}
		}
		// atomic replace of the whole profile document
		t.Profile = margo.Profile{Characteristics: prof.Characteristics}
		t.Extensions = prof.Extensions
		t.UpdatedAt = now
		t.Revision++
		g.Store.S.Targets[k] = t
		_ = g.Store.SaveLocked()
		if exists {
			w.WriteHeader(http.StatusOK)
		} else {
			w.WriteHeader(http.StatusCreated)
		}
	case http.MethodDelete:
		g.Store.Lock()
		defer g.Store.Unlock()
		k := TargetKey(client, id)
		if _, ok := g.Store.S.Targets[k]; !ok {
			writeProblem(w, margo.NewProblem("workload-target-not-found", 404, "Workload Target Not Found",
				"No Workload Target with the given workloadTargetId was found for the client.", r.URL.EscapedPath()))
			return
		}
		for tk, t := range g.Store.S.Targets { // remove the target and any children it fronts
			if tk == k || (t.ClientID == client && strings.HasPrefix(t.WorkloadTargetID, id+"/")) {
				delete(g.Store.S.Targets, tk)
			}
		}
		_ = g.Store.SaveLocked()
		w.WriteHeader(http.StatusNoContent)
	default:
		methodNotAllowed(w, r)
	}
}

// --- Profile mapping (informative intent page) ----------------------------------------

func (g *Gateway) handleMapping(w http.ResponseWriter, r *http.Request, client, id string) {
	if !margo.ValidWorkloadTargetID(id) {
		writeProblem(w, margo.NewProblem("invalid-request", 400, "Invalid Request", "invalid workloadTargetId", r.URL.EscapedPath()))
		return
	}
	g.Store.Lock()
	defer g.Store.Unlock()
	t, ok := g.Store.S.Targets[TargetKey(client, id)]
	if !ok {
		writeProblem(w, margo.NewProblem("workload-target-not-found", 404, "Workload Target Not Found", "No profile was found for the client for the given workloadTargetId, including its full hierarchy.", r.URL.EscapedPath()))
		return
	}
	switch r.Method {
	case http.MethodPut:
		body, _ := io.ReadAll(r.Body)
		var terms map[string]map[string]interface{}
		if err := json.Unmarshal(body, &terms); err != nil {
			writeProblem(w, margo.NewProblem("invalid-request", 400, "Invalid Request", "Malformed request body.", r.URL.EscapedPath()))
			return
		}
		var errs margo.FieldErrors
		for name, tm := range terms {
			if _, ok := tm["key"].(string); !ok {
				errs = append(errs, margo.FieldError{Field: name + ".key", Message: "required"})
			}
			if p, ok := tm["property"].(string); !ok || !strings.HasPrefix(p, "$") {
				errs = append(errs, margo.FieldError{Field: name + ".property", Message: "required JSONPath (RFC 9535) expression"})
			}
		}
		if len(errs) > 0 {
			p := margo.NewProblem("semantic-error", 422, "Semantic Error", "Request body includes a semantic error.", r.URL.EscapedPath())
			p.Errors = errs
			writeProblem(w, p)
			return
		}
		existed := t.Mapping != nil
		t.Mapping = json.RawMessage(body)
		_ = g.Store.SaveLocked()
		if existed {
			w.WriteHeader(200)
		} else {
			w.WriteHeader(201)
		}
	case http.MethodDelete:
		if t.Mapping == nil {
			writeProblem(w, margo.NewProblem("workload-target-not-found", 404, "Workload Target Not Found", "No mapping for the given workloadTargetId.", r.URL.EscapedPath()))
			return
		}
		t.Mapping = nil
		_ = g.Store.SaveLocked()
		w.WriteHeader(204)
	default:
		methodNotAllowed(w, r)
	}
}

// --- State manifest ---------------------------------------------------------------------

func acceptsManifest(accept string) bool {
	if strings.TrimSpace(accept) == "" {
		return true
	}
	for _, part := range strings.Split(accept, ",") {
		mt := strings.TrimSpace(strings.SplitN(part, ";", 2)[0])
		if mt == margo.MediaManifestV1 || mt == "*/*" || mt == "application/*" {
			return true
		}
	}
	return false
}

func (g *Gateway) handleManifest(w http.ResponseWriter, r *http.Request, client string) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, r)
		return
	}
	if !acceptsManifest(r.Header.Get("Accept")) {
		writeProblem(w, margo.NewProblem("server-cannot-generate-response", 406, "Not Acceptable",
			"Server cannot generate a response matching the Accept header.", r.URL.EscapedPath()))
		return
	}
	g.Store.Lock()
	cl := g.Store.S.Clients[client]
	g.recomputeManifestLocked(client)
	body, etag := []byte(cl.ManifestJSON), cl.ManifestETag
	cl.LastManifestGet = time.Now()
	g.settleUnacknowledgedRemovalsLocked(cl)
	cl.LastETagServed = etag
	_ = g.Store.SaveLocked()
	g.Store.Unlock()
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private")
	if inm := r.Header.Get("If-None-Match"); inm != "" && etagMatch(inm, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", margo.MediaManifestV1)
	w.WriteHeader(200)
	_, _ = w.Write(body)
}

func etagMatch(header, etag string) bool {
	for _, t := range strings.Split(header, ",") {
		t = strings.TrimSpace(t)
		if t == etag || t == "*" {
			return true
		}
	}
	return false
}

// --- Individual deployment YAML (content-addressed, immutable) ------------------------

func (g *Gateway) handleDeploymentYAML(w http.ResponseWriter, r *http.Request, client, rest string) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, r)
		return
	}
	parts := strings.SplitN(rest, "/", 2)
	notFound := func() {
		writeProblem(w, margo.NewProblem("deployment-not-found", 404, "Deployment Not Found", "Deployment not found for the given digest.", r.URL.EscapedPath()))
	}
	if len(parts) != 2 || !margo.ValidDigest(parts[1]) {
		notFound()
		return
	}
	id, digest := parts[0], parts[1]
	g.Store.RLock()
	rec, ok := g.Store.S.Deployments[id]
	allowed := ok && rec.ClientID == client // caller scoping: same 404 for out-of-scope
	if allowed {
		allowed = false
		for _, d := range rec.Digests {
			if d == digest {
				allowed = true
			}
		}
	}
	g.Store.RUnlock()
	data, have := g.blobs.Get(digest)
	if !allowed || !have || margo.Digest(data) != digest {
		notFound()
		return
	}
	serveImmutable(w, r, digest, "application/yaml", data)
}

func serveImmutable(w http.ResponseWriter, r *http.Request, digest, ctype string, data []byte) {
	etag := `"` + digest + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	w.Header().Set("Vary", "Accept-Encoding")
	if inm := r.Header.Get("If-None-Match"); inm != "" && etagMatch(inm, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", ctype)
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") && ctype == "application/yaml" {
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		_, _ = gz.Write(data)
		_ = gz.Close()
		w.Header().Set("Content-Encoding", "gzip")
		w.WriteHeader(200)
		_, _ = w.Write(buf.Bytes())
		return
	}
	w.WriteHeader(200)
	_, _ = w.Write(data)
}

// --- Bundle ----------------------------------------------------------------------------------

func (g *Gateway) handleBundle(w http.ResponseWriter, r *http.Request, client, digest string) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, r)
		return
	}
	g.Store.RLock()
	cl := g.Store.S.Clients[client]
	allowed := false
	for _, b := range cl.Bundles {
		if b == digest {
			allowed = true
		}
	}
	g.Store.RUnlock()
	data, have := g.blobs.Get(digest)
	if !allowed || !have || margo.Digest(data) != digest {
		writeProblem(w, margo.NewProblem("invalid-bundle", 404, "Invalid Bundle", "Bundle not found for the given digest.", r.URL.EscapedPath()))
		return
	}
	serveImmutable(w, r, digest, margo.MediaBundleV1, data)
}

// --- Deployment status -------------------------------------------------------------------------

func (g *Gateway) handleStatus(w http.ResponseWriter, r *http.Request, client, id string) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, r)
		return
	}
	body, _ := io.ReadAll(r.Body)
	var s margo.DeploymentStatusManifest
	dec := json.NewDecoder(bytes.NewReader(body))
	if err := dec.Decode(&s); err != nil {
		p := margo.NewProblem("invalid-request", 400, "Invalid Request", "Malformed request body.", r.URL.EscapedPath())
		writeProblem(w, p)
		return
	}
	semantic := func(errs margo.FieldErrors) {
		p := margo.NewProblem("semantic-error", 422, "Semantic Error", "Request body includes a semantic error.", r.URL.EscapedPath())
		p.Errors = errs
		writeProblem(w, p)
	}
	if errs := margo.ValidateStatus(&s); len(errs) > 0 {
		semantic(errs)
		return
	}
	if s.DeploymentID != id {
		semantic(margo.FieldErrors{{Field: "deploymentId", Message: "MUST equal the {deploymentId} route parameter"}})
		return
	}
	g.Store.Lock()
	defer g.Store.Unlock()
	rec, ok := g.Store.S.Deployments[id]
	if !ok || rec.ClientID != client {
		semantic(margo.FieldErrors{{Field: "deploymentId", Message: "unknown deployment for this client"}})
		return
	}
	cl := g.Store.S.Clients[client]
	if s.AdoptedManifestVersion > cl.ManifestVersion {
		semantic(margo.FieldErrors{{Field: "adoptedManifestVersion", Message: fmt.Sprintf("greater than the latest published manifestVersion %d", cl.ManifestVersion)}})
		return
	}
	want := map[string]bool{}
	for _, c := range rec.Doc.Spec.DeploymentProfile.Components {
		want[c.Name] = true
	}
	var errs margo.FieldErrors
	got := map[string]bool{}
	for _, c := range s.Components {
		if !want[c.Name] {
			errs = append(errs, margo.FieldError{Field: "components", Message: "unknown component " + c.Name})
		}
		got[c.Name] = true
	}
	for n := range want {
		if !got[n] {
			errs = append(errs, margo.FieldError{Field: "components", Message: "missing entry for component " + n})
		}
	}
	if len(errs) > 0 {
		semantic(errs)
		return
	}
	first := g.applyStatusLocked(rec, &s)
	_ = g.Store.SaveLocked()
	if first {
		w.WriteHeader(http.StatusCreated)
	} else {
		w.WriteHeader(http.StatusOK)
	}
}

// applyStatusLocked records a Deployment Status report (from a WFM client over
// the WM API, or from the flightctl adapter). It reports whether it was the first.
// settleUnacknowledgedRemovalsLocked finishes deletions the client will never
// report. Removal is signalled only by absence from the State Manifest, and a
// client reports "removed" only for deployments it knows. A deployment created
// and deleted while the client was away (for example while its software was
// being reinstalled), or one whose client lost its local state, would wait in
// "deleting" for ever. Once the client has kept fetching manifests without the
// deployment for a grace period and has sent no status for it since it was
// deleted, the deletion is treated as done.
func (g *Gateway) settleUnacknowledgedRemovalsLocked(cl *ClientRecord) {
	now := time.Now()
	grace := 2 * time.Minute
	if p := cl.Settings.PollingIntervalSeconds; p > 0 && time.Duration(4*p)*time.Second > grace {
		grace = time.Duration(4*p) * time.Second
	}
	for id, rec := range g.Store.S.Deployments {
		if rec.ClientID != cl.ClientID || rec.Phase != "deleting" {
			continue
		}
		if rec.DeletedAt.IsZero() {
			rec.DeletedAt = rec.UpdatedAt // records from before this field existed
		}
		if rec.StatusAt.After(rec.DeletedAt) {
			continue // the client is working on it (removing): wait for its report
		}
		if rec.RemovalSeenAt.IsZero() {
			rec.RemovalSeenAt = now
			continue
		}
		if now.Sub(rec.RemovalSeenAt) < grace {
			continue
		}
		rec.Phase = "deleted"
		rec.UpdatedAt = now
		rec.StatusHistory = append(rec.StatusHistory, StatusEvent{At: now, State: margo.StateRemoved, AdoptedManifestVersion: cl.ManifestVersion,
			Components: "settled by the management server: the client never reported this deployment"})
		g.Events.Add(Event{Channel: "gateway", Client: cl.ClientID, Summary: fmt.Sprintf(
			"ApplicationDeployment %s: no report from the client %s after its removal; treated as removed", id, grace)})
		if rec.AutoPurge {
			delete(g.Store.S.Deployments, id)
		}
	}
}

func (g *Gateway) applyStatusLocked(rec *DeploymentRecord, sp *margo.DeploymentStatusManifest) bool {
	s := *sp
	id := rec.ID
	first := rec.Status == nil
	rec.Status = &s
	rec.StatusAt = time.Now()
	comps := []string{}
	for _, c := range s.Components {
		comps = append(comps, c.Name+"="+c.State)
	}
	ev := StatusEvent{At: rec.StatusAt, State: s.Status.State, AdoptedManifestVersion: s.AdoptedManifestVersion, WorkloadTargetID: s.WorkloadTargetID, Components: strings.Join(comps, ", ")}
	if s.Status.Error != nil && s.Status.Error.Code != "" {
		ev.Error = fmt.Sprintf("[%s] %s (source %s)", s.Status.Error.Code, s.Status.Error.Message, s.Status.Error.Source)
	}
	if n := len(rec.StatusHistory); n == 0 || rec.StatusHistory[n-1].State != ev.State || rec.StatusHistory[n-1].AdoptedManifestVersion != ev.AdoptedManifestVersion || rec.StatusHistory[n-1].Components != ev.Components {
		rec.StatusHistory = append(rec.StatusHistory, ev)
		if len(rec.StatusHistory) > 200 {
			rec.StatusHistory = rec.StatusHistory[len(rec.StatusHistory)-200:]
		}
	}
	if rec.Phase == "deleting" && s.Status.State == margo.StateRemoved {
		rec.Phase = "deleted"
		if rec.AutoPurge {
			delete(g.Store.S.Deployments, id) // demo reset: forget it once the device removed it
		}
	}
	return first
}
