package gateway

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/margo-demo/margo/pkg/margo"
	"github.com/margo-demo/margo/pkg/spiffe"
	"gopkg.in/yaml.v3"
)

// Standalone mode (SOUTHBOUND=none): no fleet manager underneath the WFM.
//
//   - Devices are provisioned by the device owner with a bootstrap script
//     (GET /wfm/v1/clients/{id}/bootstrap) that installs the Margo WFM client and
//     the OpenTelemetry collector as systemd (Quadlet) services and hands over a
//     one-time enrollment authorization. The client then obtains its X.509-SVID
//     through the MIAF enrolled mode (device-generated key, PKCS#10 CSR).
//   - Every Margo interaction (profiles, State Manifest, ApplicationDeployments,
//     bundles, Deployment Status) uses the WM API unchanged. The WFM clients
//     install the workloads themselves (Compose via podman, Helm via helm).
//   - The settings the end user configures for a device (polling interval and
//     period, downtime, see-thru gateway children, observability export, SVID
//     renewal) are not carried by any Margo document. They are served to the
//     authenticated client by a vendor extension endpoint of the same mTLS API:
//     GET /api/v1/x-margo-demo-extensions/client-config (specification-extensions).

const ExtensionKey = "x-margo-demo-extensions"

// deliveryChannel names how device settings reach the client (for event texts).
func (g *Gateway) deliveryChannel() string {
	if g.Standalone() {
		return "the client-config extension endpoint"
	}
	return "flightctl"
}

// hostInfo is what the client reports about its host in the device's own
// profile (x-margo-demo-extensions.host): OS, kernel, hostname, address.
func hostInfo(targets []*TargetRecord, clientID string) map[string]interface{} {
	for _, t := range targets {
		if t.WorkloadTargetID != clientID {
			continue
		}
		if ext, ok := t.Extensions[ExtensionKey].(map[string]interface{}); ok {
			if h, ok := ext["host"].(map[string]interface{}); ok {
				return h
			}
		}
	}
	return nil
}

type registerReq struct {
	ClientID string `json:"clientId"`
	Role     string `json:"role"`
	K8s      bool   `json:"k8s"`
	Address  string `json:"address"` // maintenance address (terminal), optional
}

// apiRegisterClient (POST /wfm/v1/clients) adds a device in standalone mode:
// accepted-client policy entry + one-time enrollment authorization.
func (g *Gateway) apiRegisterClient(w http.ResponseWriter, r *http.Request) error {
	if !g.Standalone() {
		return &APIError{Status: 409, Msg: "devices enroll through flightctl in this mode"}
	}
	var req registerReq
	if err := readJSON(r, &req); err != nil {
		return err
	}
	if req.ClientID == "" || !spiffe.ValidSegment(req.ClientID) || !margo.ValidWorkloadTargetID(req.ClientID) {
		return &APIError{Status: 422, Msg: "clientId MUST be a valid wfm-client-id (letters, digits, '.', '-', '_')"}
	}
	if req.Role != "gateway" {
		req.Role = "device"
	}
	g.Store.Lock()
	cl := g.Store.S.Clients[req.ClientID]
	if cl == nil {
		cl = &ClientRecord{ClientID: req.ClientID, CreatedAt: time.Now(), Settings: defaultSettings(req.Role)}
		g.Store.S.Clients[req.ClientID] = cl
	}
	if cl.Role != req.Role || (req.Role == "gateway" && len(cl.Settings.Children) == 0) {
		cl.Settings = defaultSettings(req.Role) // e.g. a former flightctl-mode device becomes a see-thru gateway
	}
	cl.SPIFFEID = spiffe.ClientID(g.Cfg.TrustDomain, g.Cfg.WFMID, req.ClientID)
	cl.Status = "active"
	cl.Role = req.Role
	if cl.FlightctlDevice != "" {
		g.Store.clearTargetsLocked(cl.ClientID) // profiles derived in flightctl mode: the client reports its own
	}
	cl.FlightctlDevice = ""
	cl.AcquisitionMode = ModeEnrolled
	if req.Address != "" {
		cl.Address = req.Address
	}
	// a device registered again under its name (mode switch, reinstall) keeps its site/line labels
	cl.Labels = keepOperatorLabels(cl.Labels, map[string]string{"margo.org/client-id": req.ClientID, "margo.org/role": req.Role, "margo.org/k8s": fmt.Sprint(req.K8s)})
	g.recomputeManifestLocked(cl.ClientID)
	_ = g.Store.SaveLocked()
	copyCl := *cl
	g.Store.Unlock()
	g.Events.Add(Event{Channel: "gateway", Client: req.ClientID, Summary: fmt.Sprintf("device registered: WFM client %s added to the accepted-client policy", copyCl.SPIFFEID)})
	writeJSON(w, 200, copyCl)
	return nil
}

// apiBootstrap (GET /wfm/v1/clients/{id}/bootstrap) returns the device-owner
// provisioning script for one device. Every call issues a new one-time
// enrollment authorization, so the script is a secret until it has been run.
func (g *Gateway) apiBootstrap(w http.ResponseWriter, r *http.Request) error {
	if !g.Standalone() {
		return &APIError{Status: 409, Msg: "devices are provisioned through flightctl in this mode"}
	}
	id := r.PathValue("id")
	g.Store.Lock()
	cl := g.Store.S.Clients[id]
	if cl == nil {
		g.Store.Unlock()
		return &APIError{Status: 404, Msg: "unknown client: register it first"}
	}
	newEnrollTokenLocked(cl)
	token := cl.EnrollToken
	kube := cl.Labels["margo.org/k8s"] == "true"
	cfg := ClientFileConfig{ClientID: cl.ClientID, WorkloadTargetID: cl.ClientID, Role: cl.Role,
		WFMURL:       fmt.Sprintf("https://%s:%d", g.Cfg.WFMHost, g.Cfg.WFMPort),
		DiscoveryURL: fmt.Sprintf("https://%s:%d/.well-known/margo", g.Cfg.ExternalHost, g.Cfg.MISPort),
		TrustDomain:  g.Cfg.TrustDomain, InitialTrust: "/etc/margo/initial-trust.pem", StateDir: "/var/lib/margo", RegistryHost: g.Cfg.RegistryHost,
		Settings: cl.Settings, FlightctlManaged: false, OTLPEndpoint: "http://127.0.0.1:4318",
		AcquisitionMode: ModeEnrolled, TrustBundle: "/etc/margo/trust-bundle.json",
		SVIDCert: "/var/lib/margo/identity/svid.crt", SVIDKey: "/var/lib/margo/identity/svid.key",
		CSRPath:             "/var/lib/margo/identity/svid.csr",
		EnrollmentURL:       fmt.Sprintf("https://%s:%d/enroll/v1/svid", g.Cfg.ExternalHost, g.Cfg.MISPort),
		ImportChain:         "/var/lib/margo/import/svid-chain.pem",
		EnrollmentToken:     "/etc/margo/enrollment-token",
		BundleMaxRefreshSec: 3600, BundleStaleSec: 3 * g.Store.S.Settings.BundleRefreshHint}
	bundle := g.bundleJSON(g.Store.S.Settings.MISSequence, g.Store.S.Settings.BundleRefreshHint)
	otel := otelConfig(cl.ObservabilityExport, g.Cfg.CentralOTLP, cl.ClientID)
	_ = g.Store.SaveLocked()
	g.Store.Unlock()
	script := g.bootstrapScript(cfg, cl.ClientID, token, kube, otel, bundle)
	g.Events.Add(Event{Channel: "gateway", Client: id, Summary: "bootstrap script issued (new one-time enrollment authorization)"})
	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(script))
	return nil
}

func ensureNL(s string) string {
	if strings.HasSuffix(s, "\n") {
		return s
	}
	return s + "\n"
}

// ClientConfigExt is the vendor extension document served to an authenticated
// WFM client: the device settings the end user manages in the WFM.
type ClientConfigExt struct {
	Settings        ClientSettings `json:"settings"`
	AcquisitionMode string         `json:"acquisitionMode"`
	Role            string         `json:"role,omitempty"`
	RenewAfter      time.Time      `json:"renewAfter,omitempty"`
	SVIDChain       string         `json:"svidChain,omitempty"` // public: completes a manually signed CSR
	Observability   struct {
		Export          bool   `json:"export"`
		CollectorConfig string `json:"collectorConfig"`
		Kubernetes      *struct {
			Chart     string                 `json:"chart"`
			Namespace string                 `json:"namespace"`
			Values    map[string]interface{} `json:"values"`
		} `json:"kubernetes,omitempty"`
	} `json:"observability"`
}

// handleClientConfig serves GET /api/v1/x-margo-demo-extensions/client-config.
func (g *Gateway) handleClientConfig(w http.ResponseWriter, r *http.Request, client string) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, r)
		return
	}
	g.Store.RLock()
	cl := g.Store.S.Clients[client]
	var doc ClientConfigExt
	if cl != nil {
		doc.Settings = cl.Settings
		doc.AcquisitionMode = g.acquisitionMode(cl)
		doc.Role = cl.Role
		doc.RenewAfter = cl.RenewAfter
		doc.SVIDChain = cl.SVIDChainPEM
		doc.Observability.Export = cl.ObservabilityExport
		doc.Observability.CollectorConfig = otelConfig(cl.ObservabilityExport, g.Cfg.CentralOTLP, cl.ClientID)
		if cl.Labels["margo.org/k8s"] == "true" {
			kc := otelK8sConfig(cl.ObservabilityExport, g.Cfg.CentralOTLP, cl.ClientID)
			krev := sha256.Sum256([]byte(kc))
			doc.Observability.Kubernetes = &struct {
				Chart     string                 `json:"chart"`
				Namespace string                 `json:"namespace"`
				Values    map[string]interface{} `json:"values"`
			}{Chart: g.Cfg.OtelK8sChart, Namespace: "margo-observability", Values: map[string]interface{}{
				"image": g.Cfg.OtelImage, "config": kc, "revision": hex.EncodeToString(krev[:8]), "deviceId": cl.ClientID}}
		}
	}
	g.Store.RUnlock()
	if cl == nil {
		writeProblem(w, margo.NewProblem("not-authorized", 403, "Not Authorized", "unknown client", r.URL.Path))
		return
	}
	body, _ := json.Marshal(doc)
	etag := `"` + margo.Digest(body) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, no-cache")
	if etagMatch(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
}

// bootstrapScript renders the device-owner installation script (Quadlet units,
// client configuration, initial trust). token is empty for the zero-touch image.
func (g *Gateway) bootstrapScript(cfg ClientFileConfig, title, token string, kube bool, otel string, bundle []byte) string {
	cy, _ := yaml.Marshal(cfg)

	kubeVol, kubeEnv := "", ""
	if kube {
		kubeVol = "Volume=/var/lib/microshift/resources/kubeadmin:/var/lib/microshift/resources/kubeadmin:ro\n"
		kubeEnv = "Environment=KUBECONFIG=/var/lib/microshift/resources/kubeadmin/kubeconfig\n"
	}
	var b strings.Builder
	fmt.Fprintf(&b, `#!/bin/bash
# Margo WFM client bootstrap for %[1]s (standalone mode, generated by the WFM %[2]s)
# Installs the WFM client and the OpenTelemetry collector as systemd (Quadlet)
# services. A per-device script contains a ONE-TIME enrollment authorization
# (run it once, as root, then discard it); the zero-touch image script contains
# nothing device-specific (the device presents its factory-installed IDevID).
set -euo pipefail
[ "$(id -u)" = 0 ] || { echo "run as root" >&2; exit 1; }
command -v podman >/dev/null || { echo "podman is required" >&2; exit 1; }
mkdir -p /etc/margo /var/lib/margo/otel /var/lib/margo/import /etc/containers/systemd /etc/containers/containers.conf.d
umask 022
`, title, spiffe.WFMID(g.Cfg.TrustDomain, g.Cfg.WFMID))
	file := func(path, mode, content string) {
		fmt.Fprintf(&b, "install -m %s /dev/null %s\ncat > %s <<'MARGO_EOF'\n%sMARGO_EOF\n", mode, path, path, ensureNL(content))
	}
	file("/etc/margo/client.yaml", "0644", string(cy))
	file("/etc/margo/initial-trust.pem", "0644", string(g.InfraCAPEM()))
	file("/etc/margo/trust-bundle.json", "0644", string(bundle))
	if token != "" {
		file("/etc/margo/enrollment-token", "0600", token+"\n")
	}
	fmt.Fprintf(&b, "[ -s /var/lib/margo/otel/otel-collector.yaml ] || cat > /var/lib/margo/otel/otel-collector.yaml <<'MARGO_EOF'\n%sMARGO_EOF\n", ensureNL(otel))
	// device owner: OTEL connection variables for every container on the device
	file("/etc/containers/containers.conf.d/50-margo-otel.conf", "0644", "[containers]\nenv = [\n"+
		"  \"HTTP_OTEL_EXPORTER_OTLP_ENDPOINT=http://host.containers.internal:4318\",\n"+
		"  \"GRPC_OTEL_EXPORTER_OTLP_ENDPOINT=http://host.containers.internal:4317\",\n"+
		"  \"OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf\",\n]\n")
	file("/etc/containers/systemd/margo-wfm-client.container", "0644", fmt.Sprintf(`[Unit]
Description=Margo WFM client (%s)
Wants=network-online.target podman.socket
After=network-online.target podman.socket

[Container]
Image=%s
ContainerName=margo-wfm-client
Pull=newer
Network=host
SecurityLabelDisable=true
PodmanArgs=--privileged
Volume=/etc/margo:/etc/margo:ro
Volume=/var/lib/margo:/var/lib/margo
Volume=/run/podman/podman.sock:/run/podman/podman.sock
Volume=/etc/os-release:/run/host/os-release:ro
%s%sLabel=io.containers.autoupdate=registry

[Service]
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
`, title, g.Cfg.ClientImage, kubeVol, kubeEnv))
	file("/etc/containers/systemd/margo-otel-collector.container", "0644", fmt.Sprintf(`[Unit]
Description=OpenTelemetry collector (device owner platform service for Margo workloads)
Wants=network-online.target podman.socket
After=network-online.target podman.socket

[Container]
Image=%s
ContainerName=margo-otel-collector
Network=host
User=0
SecurityLabelDisable=true
PodmanArgs=--privileged
Exec=--config=/var/lib/margo/otel/otel-collector.yaml
Volume=/var/lib/margo/otel:/var/lib/margo/otel:ro
Volume=/run/podman/podman.sock:/run/podman/podman.sock
Volume=/:/hostfs:ro

[Service]
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
`, g.Cfg.OtelImage))
	b.WriteString(`systemctl enable --now podman.socket
systemctl enable --now podman-restart.service 2>/dev/null || true
systemctl daemon-reload
systemctl restart margo-otel-collector.service margo-wfm-client.service
echo "Margo WFM client installed; it enrolls with the WFM and starts polling its State Manifest."
`)
	return b.String()
}
