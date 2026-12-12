[日本語](remote-terminal.md) | **English**

# Remote terminal

This document is for developers who want to know what happens behind the UI's "Terminal" screen. It explains, separately for each of the two modes, how a terminal shown in the browser reaches a login shell on the device.

The Margo specification says nothing about operating a shell remotely. So this demo provides the terminal as an add-on outside the specification. At the heart of it is the gateway, which accepts a WebSocket from the browser and relays it to the device.

## Differences between the two modes

The last leg to the device is completely different depending on the mode.

In standalone mode, the gateway connects over SSH using the device owner's maintenance key and translates between browser frames and the SSH session (`console_ssh.go`). The shell user is `margo`, and sessions are recorded in the event log as `SSH` on the `gateway` channel.

In flightctl mode, SSH is not used. The gateway uses flightctl's remote console and simply relays frames as-is (`console.go`). The shell user is `flightctl-console`, and sessions are recorded in the event log on the `flightctl` channel.

## Path

The browser opens a WebSocket to `/wfm/v1/clients/{id}/console` on the same origin as the UI. nginx (`ui/nginx.conf`) passes the `Upgrade` header for this path only, sets a one-hour timeout, and forwards it to the gateway's `:8080`.

From there, the gateway picks the destination according to the mode (`apiConsole` in `console.go`). The diagram below shows the two paths from the browser to the device.

```mermaid
flowchart LR
    br["Browser<br/>xterm.js (pages/terminal.js)"]
    ng["margo-ui<br/>nginx"]
    gw["margo-gateway<br/>apiConsole"]
    fapi["flightctl API<br/>/ws/v1/devices/{name}/console"]
    agent["flightctl-agent"]
    sshd["Device sshd<br/>(user margo)"]

    br -- "WebSocket<br/>v5.channel.k8s.io" --> ng --> gw
    gw -- "flightctl mode<br/>relay frames as-is" --> fapi --> agent
    gw -- "standalone mode<br/>translate to an SSH session" --> sshd
```

The path from the browser to the gateway is the same in both modes. Only the part beyond the gateway differs, so the browser-side code does not need to know which mode it is in.

The terminal size is given by the `cols` and `rows` query parameters at connection time. If the values are out of range, 120 × 32 is used.

## Frame format

Two kinds of frames flow between the browser and the gateway: binary frames and text frames.

Binary frames use the same format as Kubernetes' `v5.channel.k8s.io` streaming protocol. The first byte is the channel number and the rest is data. Because flightctl's console speaks this format, the browser side (`CH` in `pages/terminal.js`) handles the same format directly. The table below gives the meaning of each channel number.

| Channel | Name | Direction | Contents |
|---|---|---|---|
| `0` | stdin | Browser → device | Keystrokes |
| `1` | stdout | Device → browser | Standard output |
| `2` | stderr | Device → browser | Standard error |
| `3` | status (error) | Device → browser | Exit status JSON (`{"status":"Success"}`, or `Failure` with `reason` and `message`) |
| `4` | resize | Browser → device | Terminal size JSON (`{"Width":120,"Height":32}`) |
| `255` | close | Browser → device | End the session |

Separately, the gateway reports the connection state as JSON in text frames. They look like this:

```json
{"status": "connecting" | "connected" | "error" | "closed", "message": "...", "device": "..."}
```

The browser routes text frames to the status display and binary frames to the terminal. For `connected`, `message` contains the number of seconds the connection took.

The gateway also sends a WebSocket ping to the browser every 25 seconds. This keeps intermediate proxies from cutting idle connections.

## flightctl mode: relaying the console

In flightctl mode, the work is left to flightctl's own remote console. The gateway's job is to connect with authentication and then let frames flow. The diagram below shows the exchange from connection to the end of the session.

```mermaid
sequenceDiagram
    autonumber
    participant BR as Browser
    participant GW as margo-gateway
    participant FC as flightctl API
    participant AG as flightctl-agent
    BR->>GW: WebSocket /wfm/v1/clients/{id}/console?cols&rows
    GW-->>BR: Text {"status":"connecting"}
    GW->>FC: wss /ws/v1/devices/{name}/console<br/>v5.channel.k8s.io, Bearer (OIDC token), metadata
    FC->>AG: Console request (waits up to 1 minute)
    AG-->>FC: Login shell (flightctl-console)
    FC-->>GW: Connected
    GW-->>BR: Text {"status":"connected"}
    loop During the session
        BR->>GW: Binary (channels 0, 4, 255)
        GW->>FC: Relay as-is
        FC-->>GW: Binary (channels 1, 2, 3)
        GW-->>BR: Relay as-is
    end
    GW-->>BR: Text {"status":"closed"}
```

The gateway connects to `wss://.../ws/v1/devices/{name}/console` with the subprotocol `v5.channel.k8s.io`. The `metadata` query contains `tty: true`, `term: xterm-256color`, and the initial size. For authentication, it attaches a token created by the gateway's OIDC issuer as `Authorization: Bearer`.

flightctl waits up to one minute for the agent to respond. For that reason, the gateway's handshake timeout is set to 75 seconds, leaving some margin.

Once connected, the gateway passes binary frames through in both directions without interpreting channel numbers. The start and end of each session are recorded on the `flightctl` channel.

The device shell is a login shell opened by the flightctl agent (user `flightctl-console`). Devices in this mode have no Margo management client. So in the terminal screen's command buttons, the "Whole device" section shows the flightctl agent's status (`systemctl status flightctl-agent`) and logs (`sudo journalctl -u flightctl-agent`) instead of the Margo client's (`deviceChecks` in `pages/terminal.js`).

## standalone mode: relaying over SSH

Devices in standalone mode have no agent that can open a shell for an outside caller. So the gateway uses SSH, the device owner's maintenance path (`consoleSSH` in `console_ssh.go`). The diagram below shows the gateway standing between the browser and SSH and translating between them.

```mermaid
sequenceDiagram
    autonumber
    participant BR as Browser
    participant GW as margo-gateway (consoleSSH)
    participant SD as Device sshd
    BR->>GW: WebSocket /wfm/v1/clients/{id}/console
    GW-->>BR: Text {"status":"connecting"}
    GW->>GW: Decide the destination (Address, or the Profile's host.address if absent)
    GW->>SD: SSH connection (SSH_KEY, SSH_USER)
    GW->>SD: Request a PTY (xterm-256color) and start a shell
    GW-->>BR: Text {"status":"connected"}
    loop During the session
        BR->>GW: Channel 0 (keystrokes)
        GW->>SD: Write to stdin
        SD-->>GW: stdout / stderr
        GW-->>BR: Channel 1 / 2
        BR->>GW: Channel 4 (size)
        GW->>SD: WindowChange
    end
    SD-->>GW: Shell exits
    GW-->>BR: Channel 3 (exit status), {"status":"closed"}
```

The big difference from flightctl mode is that the gateway reads the channel number and routes each frame. Channel `0` is written to SSH's stdin, `4` changes the terminal size with `WindowChange`, and `255` closes the SSH session. In the other direction, SSH's stdout and stderr become frames on channels `1` and `2`. When the shell exits, the gateway sends the exit status JSON on channel `3`, then sends `closed` and closes the connection.

### Destination and credentials

For the destination address, the gateway first uses `Address` from the client record (set with `POST /wfm/v1/clients`). If that is missing, it uses the device profile extension `x-margo-demo-extensions.host.address`. If neither exists, it returns 409.

The key is `SSH_KEY` (default `/ssh/id_ed25519`; `.state/vms/id_ed25519` on the host), and the user is `SSH_USER` (default `margo`). Host keys are not verified. The demo rebuilds VMs frequently, so verification would make the connection fail after every rebuild.

The start and end of each session are recorded as `SSH` on the event log's `gateway` channel.

## Not available for children of a see-thru gateway

Child targets under a see-thru gateway are virtual devices with nothing physical behind them. There is nothing to open a shell on, so the terminal is not available.

In standalone mode, child targets have no destination address, so the request returns 409. flightctl mode has no child targets at all, because the gateway device itself would need a management client. Also in flightctl mode, trying to connect to a client that has no flightctl device returns 409.
