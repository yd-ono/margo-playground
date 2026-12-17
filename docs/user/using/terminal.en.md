[日本語](terminal.md) | **English**

# Checking devices in the terminal

This document explains how to log in to an edge device from your browser and check that an app is really running.

Even when the management server's screen says "installed", you cannot be sure until you see it for yourself. With the terminal, you can check containers and logs directly inside the device.
Note that the Margo specification has no remote shell API. This feature is therefore positioned outside the specification, as a feature of the device owner or the fleet management side.

## Opening the terminal

You can open the terminal from three places, depending on what you are doing.

The most straightforward way is to open "Terminal" (`#/terminal`) in the menu and select a device.
When you are looking at a device's details, clicking "Open terminal" brings up the same page.
Either way, you get commands for checking the device as a whole.

![The Terminal page, with a device card numbered](../../images/screens/en/terminal.png)

- ① The card of a device to log in to. It also shows how many apps are running. Click it to open that device's terminal.

If you click "Check on the device" from a deployment's details, you also get commands for checking that deployment.
This is handy when you want to see the app working right after installing it.

Once connected, the screen shows "Connected (… s)". If the connection drops, click "Reconnect".

![The terminal connected to edge-01, with the terminal, the device switch, Reconnect and the check commands numbered](../../images/screens/en/terminal-session.png)

- ① The terminal. The device's login shell runs here, and you can type any command. `exit` ends the session.
- ② Switch to another device.
- ③ "Reconnect" connects again.
- ④ Buttons for check commands. Clicking one types that command into the terminal.

You cannot log in directly to equipment behind a gateway (such as `gw-01/sensor-a`), because that equipment sits on the far side of the gateway. Select the parent gateway (gw-01) instead.

You cannot log in to devices of the lightweight simulator (`sim-...`) either: they are a program that only simulates the protocol, with no OS or shell. To add devices you can log in to, add container devices on the zero-touch onboarding screen ([Trying it with container devices](zero-touch-onboarding.en.md#trying-it-with-container-devices)). You log in to container devices over the same path as the VM devices.

## How the connection works

The Gateway sits between the browser and the device.
The browser connects to the Gateway's `GET /wfm/v1/clients/{id}/console` over WebSocket. The exchange uses the format of the Kubernetes `v5.channel.k8s.io` protocol.

How the Gateway connects onward depends on the mode. The following diagram shows the paths for the two modes side by side.

```mermaid
flowchart LR
  br["Browser"] -- "WebSocket<br/>/wfm/v1/clients/{id}/console" --> gw["Margo Gateway"]
  gw -- "standalone: SSH<br/>(device owner's maintenance path)" --> d1["Device<br/>user margo"]
  gw -- "flightctl: remote console" --> fs["flightctl server"]
  ag["flightctl agent<br/>(device)"] -- "Connection opened from the device side (gRPC)" --> fs
  ag --- d2["Device<br/>user flightctl-console"]
```

Notice the direction of the arrow in flightctl mode: the connection to the flightctl server is opened from the device side.

In standalone mode, the Gateway gets into the device using the device owner's SSH. The key is `.state/vms/id_ed25519`.
It connects to the address specified when the device was registered, or to the address the client reported. The login user is `margo` (with sudo).

In flightctl mode, flightctl's remote console (`/ws/v1/devices/{name}/console`) is used.
Because the agent on the device opens the connection to flightctl itself, devices behind NAT can be reached too. The login user is `flightctl-console` (with sudo).

In both modes, connections and their termination are recorded in the `gateway` channel of the "Interface monitor".

## Check commands

On the right side of the terminal is a row of buttons for commonly used check commands. Each button types one command for you.
The following table lists the buttons and the devices each one works on.

| Button | What it checks | Devices |
|---|---|---|
| OS & resources | OS, CPU, memory, disk | All |
| Running containers | `podman ps` | All |
| Margo client service | Status of the `margo-wfm-client` service | standalone |
| Margo client logs | The client's logs | standalone |
| flightctl agent status | Status of the `flightctl-agent` service | flightctl |
| flightctl agent logs | `sudo journalctl -u flightctl-agent --no-pager -n 15`. Shows the agent's logs in place of the Margo client's | flightctl |
| MicroShift pods | `kubectl get pods -A` | edge-02 |
| Helm releases | `helm list -A` | edge-02 |

If you opened the terminal from a deployment's details, three more buttons are added under "Apps on this device".

The first, "Container up?" / "Pods running?", checks whether the app's components are running.
The second, "App logs (last 20)", shows the app's logs.
The third, "Answers HTTP? (component port)", uses `curl` to check whether the app responds over HTTP.

Click these three from top to bottom and you can check, in one go, whether the app is running, whether it is reporting errors and whether it is usable from outside.

## Logging in from the command line

You can also log in directly from the host over SSH, without a browser.
The key is the same `.state/vms/id_ed25519` that the browser terminal uses.

```bash
ssh -i .state/vms/id_ed25519 margo@192.168.150.11    # edge-01
ssh -i .state/vms/id_ed25519 margo@192.168.150.12    # edge-02
ssh -i .state/vms/id_ed25519 margo@192.168.150.21    # gw-01
ssh -i .state/vms/id_ed25519 margo@192.168.150.13    # edge-03 (if created with deploy/70-ztp-device.sh --vm)
ssh -i .state/vms/id_ed25519 margo@192.168.150.31    # ztp-01 (container device; ztp-NN is .30+NN)
```

## Cautions

The terminal is convenient, but keep two points in mind when you use it.

The first is host keys.
To keep the demo easy to run, the SSH relay does not verify the device's host key. In production, always verify host keys ([Security notes](../references/security-guidelines.en.md)).

The second is drift from the management server.
What you do in the terminal acts directly on the device, without going through the management server. Anything you install outside Margo's management may not match the state the management server knows about.
Use the terminal for checking, and make changes to apps from the management server.

## Related documents

- [Remote terminal design](../../developer/architecture/remote-terminal.en.md)
