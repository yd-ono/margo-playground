package gateway

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// Device terminal. The Margo specification does not define remote shell
// access; this is a fleet-manager capability. The gateway relays a browser
// WebSocket to flightctl's device console endpoint
// (/ws/v1/devices/{name}/console), which asks the flightctl agent on the device
// to open a login shell and stream it back over its gRPC connection. Frames are
// the Kubernetes "v5.channel.k8s.io" streaming protocol (first byte = channel:
// 0 stdin, 1 stdout, 2 stderr, 3 error, 4 resize, 255 close) and are relayed
// unchanged in both directions; the browser speaks the protocol itself.

const consoleProtocol = "v5.channel.k8s.io"

var consoleUpgrader = websocket.Upgrader{
	ReadBufferSize: 8192, WriteBufferSize: 32768,
	CheckOrigin: func(r *http.Request) bool { return true }, // served behind the UI's same-origin proxy
}

// apiConsole is GET /wfm/v1/clients/{id}/console (WebSocket).
// Text frames from the gateway carry JSON status: {"status":"connecting"|"connected"|"error","message":...}.
func (g *Gateway) apiConsole(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	g.Store.RLock()
	cl := g.Store.S.Clients[id]
	dev, addr := "", ""
	if cl != nil {
		dev, addr = cl.FlightctlDevice, cl.Address
		if addr == "" {
			if h := hostInfo(g.targetsOfLocked(id), id); h != nil {
				addr, _ = h["address"].(string)
			}
		}
	}
	g.Store.RUnlock()
	if cl == nil {
		return &APIError{Status: 404, Msg: "unknown client"}
	}
	if g.Standalone() {
		if addr == "" {
			return &APIError{Status: 409, Msg: "no maintenance address known for this device (virtual device behind a gateway?)"}
		}
		return g.consoleSSH(w, r, id, addr)
	}
	if dev == "" {
		return &APIError{Status: 409, Msg: "this client has no flightctl device (virtual device behind a gateway?)"}
	}
	cols, _ := strconv.Atoi(r.URL.Query().Get("cols"))
	rows, _ := strconv.Atoi(r.URL.Query().Get("rows"))
	if cols <= 0 || cols > 500 {
		cols = 120
	}
	if rows <= 0 || rows > 200 {
		rows = 32
	}

	browser, err := consoleUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return nil // Upgrade already wrote the HTTP error
	}
	defer browser.Close()
	var wmu sync.Mutex
	writeB := func(mt int, b []byte) error {
		wmu.Lock()
		defer wmu.Unlock()
		browser.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return browser.WriteMessage(mt, b)
	}
	status := func(st, msg string) {
		b, _ := json.Marshal(map[string]string{"status": st, "message": msg, "device": dev})
		writeB(websocket.TextMessage, b)
	}

	meta, _ := json.Marshal(map[string]interface{}{
		"tty": true, "term": "xterm-256color",
		"initialDimensions": map[string]int{"Width": cols, "Height": rows},
	})
	u, err := url.Parse(g.Fctl.base)
	if err != nil {
		status("error", err.Error())
		return nil
	}
	u.Scheme = strings.Replace(u.Scheme, "http", "ws", 1)
	u.Path = "/ws/v1/devices/" + url.PathEscape(dev) + "/console"
	u.RawQuery = url.Values{"metadata": {string(meta)}}.Encode()

	status("connecting", "")
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(g.Fctl.caPEM)
	dialer := websocket.Dialer{
		TLSClientConfig:  &tls.Config{RootCAs: pool},
		Subprotocols:     []string{consoleProtocol},
		HandshakeTimeout: 75 * time.Second, // flightctl waits up to 1 min for the agent to answer
		ReadBufferSize:   32768, WriteBufferSize: 8192,
	}
	hdr := http.Header{"Authorization": {"Bearer " + g.Fctl.oidc.Token()}}
	start := time.Now()
	dctx, cancelDial := context.WithTimeout(r.Context(), 80*time.Second)
	device, resp, err := dialer.DialContext(dctx, u.String(), hdr)
	cancelDial()
	ev := Event{Channel: "flightctl", Method: "WS", Path: "/ws/v1/devices/" + dev + "/console", Client: id}
	if err != nil {
		code, body := 0, ""
		if resp != nil {
			code = resp.StatusCode
			var buf [600]byte
			n, _ := resp.Body.Read(buf[:])
			body = strings.TrimSpace(string(buf[:n]))
		}
		ev.Status, ev.Summary = code, "console session failed: "+err.Error()
		g.Events.Add(ev)
		msg := err.Error()
		if body != "" {
			msg = fmt.Sprintf("HTTP %d: %s", code, body)
		}
		status("error", msg)
		return nil
	}
	defer device.Close()
	ev.Status, ev.Summary = 101, fmt.Sprintf("console session opened (agent answered in %.1fs)", time.Since(start).Seconds())
	g.Events.Add(ev)
	status("connected", fmt.Sprintf("%.1f", time.Since(start).Seconds()))

	done := make(chan struct{})
	var once sync.Once
	stop := func() { once.Do(func() { close(done) }) }
	// device → browser
	go func() {
		defer stop()
		for {
			mt, b, err := device.ReadMessage()
			if err != nil {
				return
			}
			if mt == websocket.BinaryMessage {
				if writeB(websocket.BinaryMessage, b) != nil {
					return
				}
			}
		}
	}()
	// browser → device
	go func() {
		defer stop()
		for {
			mt, b, err := browser.ReadMessage()
			if err != nil {
				return
			}
			if mt != websocket.BinaryMessage || len(b) == 0 {
				continue
			}
			device.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if device.WriteMessage(websocket.BinaryMessage, b) != nil {
				return
			}
		}
	}()
	// keep idle sessions alive through the UI proxy
	t := time.NewTicker(25 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-done:
			device.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
			status("closed", "")
			wmu.Lock()
			browser.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
			wmu.Unlock()
			g.Events.Add(Event{Channel: "flightctl", Method: "WS", Path: ev.Path, Client: id, Summary: fmt.Sprintf("console session closed after %s", time.Since(start).Round(time.Second))})
			return nil
		case <-t.C:
			wmu.Lock()
			browser.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second))
			wmu.Unlock()
		}
	}
}
