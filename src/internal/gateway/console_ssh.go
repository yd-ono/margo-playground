package gateway

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"golang.org/x/crypto/ssh"
)

// Standalone terminal: without a fleet manager there is no agent-initiated
// console, so the gateway uses the device owner's maintenance path (SSH with the
// owner's key) and speaks the same v5.channel.k8s.io framing to the browser.
// Like the flightctl console, this is outside the Margo specification.

func (g *Gateway) targetsOfLocked(clientID string) []*TargetRecord {
	var out []*TargetRecord
	for _, t := range g.Store.S.Targets {
		if t.ClientID == clientID {
			out = append(out, t)
		}
	}
	return out
}

func (g *Gateway) consoleSSH(w http.ResponseWriter, r *http.Request, id, addr string) error {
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
		return nil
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
		b, _ := json.Marshal(map[string]string{"status": st, "message": msg, "device": addr})
		writeB(websocket.TextMessage, b)
	}
	frame := func(ch byte, p []byte) error { return writeB(websocket.BinaryMessage, append([]byte{ch}, p...)) }
	ev := Event{Channel: "gateway", Method: "SSH", Path: g.Cfg.SSHUser + "@" + addr, Client: id}
	status("connecting", "")
	start := time.Now()
	fail := func(err error) error {
		ev.Summary = "terminal session failed: " + err.Error()
		g.Events.Add(ev)
		status("error", err.Error())
		return nil
	}
	keyPEM, err := os.ReadFile(g.Cfg.SSHKey)
	if err != nil {
		return fail(fmt.Errorf("device-owner SSH key not available to the gateway: %w", err))
	}
	signer, err := ssh.ParsePrivateKey(keyPEM)
	if err != nil {
		return fail(err)
	}
	conn, err := ssh.Dial("tcp", net.JoinHostPort(addr, "22"), &ssh.ClientConfig{
		User: g.Cfg.SSHUser, Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)}, Timeout: 15 * time.Second,
		// demo: lab VMs are re-created often; a production device owner pins host keys
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
	})
	if err != nil {
		return fail(err)
	}
	defer conn.Close()
	sess, err := conn.NewSession()
	if err != nil {
		return fail(err)
	}
	defer sess.Close()
	if err := sess.RequestPty("xterm-256color", rows, cols, ssh.TerminalModes{ssh.ECHO: 1}); err != nil {
		return fail(err)
	}
	stdin, _ := sess.StdinPipe()
	stdout, _ := sess.StdoutPipe()
	stderr, _ := sess.StderrPipe()
	if err := sess.Shell(); err != nil {
		return fail(err)
	}
	ev.Status, ev.Summary = 101, fmt.Sprintf("terminal session opened over SSH (%.1fs)", time.Since(start).Seconds())
	g.Events.Add(ev)
	status("connected", fmt.Sprintf("%.1f", time.Since(start).Seconds()))

	pump := func(ch byte, rd interface{ Read([]byte) (int, error) }) {
		buf := make([]byte, 16384)
		for {
			n, err := rd.Read(buf)
			if n > 0 && frame(ch, buf[:n]) != nil {
				return
			}
			if err != nil {
				return
			}
		}
	}
	go pump(1, stdout)
	go pump(2, stderr)
	go func() { // browser → device
		for {
			mt, b, err := browser.ReadMessage()
			if err != nil {
				sess.Close()
				return
			}
			if mt != websocket.BinaryMessage || len(b) == 0 {
				continue
			}
			switch b[0] {
			case 0:
				_, _ = stdin.Write(b[1:])
			case 4:
				var sz struct{ Width, Height int }
				if json.Unmarshal(b[1:], &sz) == nil && sz.Width > 0 && sz.Height > 0 {
					_ = sess.WindowChange(sz.Height, sz.Width)
				}
			case 255:
				sess.Close()
				return
			}
		}
	}()
	done := make(chan error, 1)
	go func() { done <- sess.Wait() }()
	t := time.NewTicker(25 * time.Second)
	defer t.Stop()
	for {
		select {
		case err := <-done:
			st := map[string]interface{}{"metadata": map[string]interface{}{}, "status": "Success"}
			if err != nil {
				st = map[string]interface{}{"metadata": map[string]interface{}{}, "status": "Failure", "reason": "NonZeroExitCode", "message": err.Error()}
			}
			b, _ := json.Marshal(st)
			_ = frame(3, b)
			status("closed", "")
			wmu.Lock()
			browser.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
			wmu.Unlock()
			g.Events.Add(Event{Channel: "gateway", Method: "SSH", Path: ev.Path, Client: id, Summary: fmt.Sprintf("terminal session closed after %s", time.Since(start).Round(time.Second))})
			return nil
		case <-t.C:
			wmu.Lock()
			browser.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second))
			wmu.Unlock()
		}
	}
}
