[日本語](troubleshooting.md) | **English**

# Troubleshooting

This document explains problems that commonly occur in the demo environment and how to investigate and fix them.
Each symptom has its own subsection, explaining in turn why it happens and how to fix it.

When you run into trouble, first use the diagram in the next section to get an idea of where to look.
Then find the heading closest to your symptom in the table of contents and read it.

## Where to start

For most problems, you can narrow down roughly where the cause lies from the visible symptom.
The following diagram is a signpost that leads you from a symptom to the section to read.

```mermaid
flowchart TD
  q(["What is happening?"]) --> a{"The UI does not open, or<br/>&quot;Margo Gateway<br/>unreachable&quot;"}
  a -- "Yes" --> base["Things to check first<br/>(container and VM status)"]
  a -- "No" --> b{"A device does not<br/>become &quot;online&quot;"}
  b -- "Yes" --> dev["Devices section"]
  b -- "No" --> c{"A deployment stays<br/>pending or failed"}
  c -- "Yes" --> depl["Deployments section"]
  c -- "No" --> d{"Zero-touch onboarding or<br/>a policy does not progress"}
  d -- "Yes" --> ztp["Zero-touch onboarding and fleets section"]
  d -- "No" --> e{"Workload Management API returns<br/>429, 503, or a TLS error"}
  e -- "Yes" --> api["Workload Management API responses section"]
  e -- "No" --> f{"No data appears<br/>in the graphs"}
  f -- "Yes" --> mon["Observability section"]
  f -- "No" --> mon2["Watch the exchange in<br/>the interface monitor"]
```

Whichever section you go to, there are four places that give you clues.

The most reliable one is the "Interface monitor". It keeps the exchanges between devices and the management server, together with status codes and problem details.
For example, if `403` or `401` appears on the `mis` channel, you know the problem is with zero-touch onboarding.

For a deployment problem, look at the "State" tab of the deployment details. It shows the state and error code reported by the device.

If you still cannot tell, read the logs.
What happened on the management server side is in the Gateway's log, and what happened on the device side is in the device's client log (standalone).

## Things to check first

If the UI does not open, or "Margo Gateway unreachable" appears in the top right, start by checking whether the components are running.
The following commands show, in order, the mode, the Gateway's state, the containers, the VMs, and the Gateway's log.

```bash
cat .state/mode                                        # The installed mode
curl -s http://127.0.0.1:8480/wfm/v1/info              # The Gateway's mode and state
sudo podman ps --filter name=margo- --format '{{.Names}}\t{{.Status}}'
sudo virsh list --all | grep margo-                    # VM status
sudo podman logs --tail 50 margo-gateway               # The Gateway's log
```

If a container whose name starts with `margo-` has stopped, that is the cause. If a VM is not `running`, the device cannot reach the management server.

On the device side, log in over SSH to investigate. The following example shows the status and log of the client on edge-01.

```bash
ssh -i .state/vms/id_ed25519 margo@192.168.150.11 \
  'systemctl status margo-wfm-client --no-pager; sudo podman logs --tail 50 margo-wfm-client'
```

## Installation and switching modes

This section covers problems that occur when you run the scripts in `deploy/`.

### up.sh stops with "The ... mode is installed. Run deploy/uninstall.sh first"

The other mode is already installed.
The two modes cannot be installed at the same time, so the script deliberately stops here.

Run `deploy/uninstall.sh`, then run `up.sh` again in the mode you want.

### 60-standalone-devices.sh keeps waiting for a VM to become ready

The VM's cloud-init has not finished, or podman is not installed on the VM.
The script is built not to proceed until the VM is ready.

Log in to the VM and check its state with `cloud-init status` and `systemctl is-enabled podman.socket`.

### 60-standalone-devices.sh aborts because the flightctl agent is running

The VM has leftovers from flightctl mode.
Installing the Margo client on top would mean one device managed by two pieces of management software, so the script stops.

Run `deploy/uninstall.sh --mode flightctl` to clean up the flightctl parts.

### VMs cannot reach the Workload Management API, the certificate issuing service, or the registry

The required ports are closed in firewalld's `libvirt` zone.
By default, this zone rejects everything other than DHCP, DNS, and SSH.

Running `deploy/10-networks.sh` again adds the ports back.

### Another service answers on the host's port 443

This is expected behavior.
On the shared host, another Kubernetes setup DNATs port 443 on all of the host's addresses.

The Workload Management API listens on a dedicated address on the edge bridge, `192.168.150.2:443`. Connect to that address instead.

## Devices

This section covers problems where a device does not appear on the management server or does not behave as expected.

### A device does not become "online" (standalone)

The client is not running, or it has not obtained a certificate.
First, check the client log on the device ([Things to check first](#things-to-check-first)).

A common cause is that the enrollment token has already been used. A token can be used only once.
Fetch the bootstrap script again and run it once more. Each time you fetch the script, a new token is issued.

### A device is shown as "Not used in this mode"

The device is registered only in the previous mode. In flightctl mode, for example, a device that was registered in standalone mode and is not enrolled with flightctl (such as edge-03, the zero-touch VM that was shut down) is shown this way.

Such a device is neither a policy target nor a deployment target. Creating a deployment for it returns `409`. This is also why its details page shows no buttons for the terminal, retire, or certificate renewal. Switch back to the mode it was registered in to use it as before. To use it in the running mode, register it again in this mode (in flightctl mode, approve its enrollment request).

### The client log shows 403 not-authorized

The device has been removed from the accepted-client policy (retired). The management server refuses requests from devices that are not on the list.

Click "Reinstate" in the device details to restore it.

### In flightctl mode, no Profile is created for a device

There are two possible causes: the enrollment request has not been approved, or the flightctl agent has not reported device information yet.

First, check on the "Devices" screen whether the request under "Pending enrollment requests" has been approved with "Approve".
If it has, look at the agent with "flightctl agent logs" in the terminal.
Then check with `tools/fctl-api.sh GET /api/v1/devices/<name>` whether `status.systemInfo` has arrived.

### In flightctl mode, the storage in the Profile is 0

The device owner's custom information (`margoStorageAvailableGiB`) is not being reported.
This value is reported from the settings that `50-edge-vms.sh` places for the agent.

Run `deploy/50-edge-vms.sh <VM name>` again to put the agent settings back in place.

### In flightctl mode, certificate renewal or re-enrollment returns 409

This is expected behavior.
Devices in flightctl mode have no Margo certificate; flightctl manages their identity.

### Container images cannot be pulled on your own machine

The machine does not trust the registry's CA.
Configure the CA as described in [Provisioning devices](../installing/provisioning-devices.en.md#installing-on-your-own-machine).

### Deploying to a child device results in 102

The child device is in the "unreachable (102)" state.

Set it back to "reachable" under "Child devices" in the device details.

## Deployments

This section covers errors when creating a deployment and problems where a deployment does not reach the expected state.
The full list of error codes is in [Deployment statuses and error codes](../references/deployment-statuses.en.md).

### Deploying returns 409 "Host port conflict"

A deployment that uses the same host port on the same device already exists.
If two applications use the same port, one of them cannot start, so the management server rejects it up front.

Change to the suggested port, or remove the existing deployment.

### Deploying returns 422

You chose a device that does not meet the application's placement constraints, or the settings do not match the input rules.

Read the assessment reasons and error messages shown in the wizard, and review the device or the settings.

### The state stays at pending

The device is not fetching the deployment instruction.
The device may be in downtime, outside its polling period, or offline.

In standalone mode, check the device's "Polling & downtime".

### In flightctl mode, the state stays at pending

The Gateway has not passed the instruction to flightctl yet.

Wait about 30 seconds. If it still does not progress, check the state on the flightctl side in the "South-bound (flightctl)" tab of the deployment details.

### failed with FLEET_MANAGER_REJECTED (flightctl)

Flightctl did not accept the device spec the Gateway created.

Check the error message and the "South-bound (flightctl)" tab of the deployment details.

### failed with CONTAINER_EXITED (flightctl)

Flightctl reported the application as Error or Stopped. The application's container stopped after starting.

Check the container's state and logs in the terminal.

### failed with TIMEOUT

A component did not start within its `timeout`. This often happens when pulling an image is slow.

Check the state and logs of the container or Pod in the terminal.

### failed with INSTALL_FAILED

The installation itself failed.
In standalone mode, running `podman-compose` or `helm` failed. In flightctl mode, flightctl failed to update the device.

Read the error message, then check the logs.
In standalone mode, look at the client log; in flightctl mode, look at the flightctl agent log.

### failed with PLACEMENT_CONSTRAINTS_NOT_SATISFIED

This is expected behavior.
It happens because you forced a deployment onto a device that does not meet the constraints. It is a demonstration that the device also evaluates placement constraints itself.

In flightctl mode, the adapter holds the deployment back instead of passing it to flightctl and reports it as this failure.

### Reconfiguring returns 422

You tried to change an item that cannot change after installation (immutable).

To change that item, deploy again from scratch.

## Zero-touch onboarding and fleets

This section covers problems where a device does not appear through zero-touch onboarding and where a fleet policy does not progress.

When a zero-touch device does not appear, the `mis` channel of the interface monitor helps you narrow down the cause quickly.
The following diagram shows how to investigate when edge-03 does not appear.

```mermaid
flowchart TD
  s(["edge-03 does not appear in the device list"]) --> w{"Is it under<br/>&quot;Unclaimed devices&quot;?"}
  w -- "Yes" --> claim["Enter the name, site, and line<br/>and click &quot;Claim&quot;"]
  w -- "No" --> m{"What appears on mis<br/>in the interface monitor?"}
  m -- "403 device-not-claimed" --> claim
  m -- "401 not-authenticated" --> mf["Check that the manufacturer's<br/>CA is trusted"]
  m -- "Nothing" --> vm["On the VM:<br/>sudo journalctl -u margo-wfm-client<br/>(has cloud-init finished?)"]
  claim --> c{"409<br/>client-id-conflict?"}
  c -- "Yes" --> rename["Remove the claim and<br/>claim again with another name"]
  c -- "No" --> ok(["Onboarding finishes within tens of seconds"])
```

What appears on `mis` tells you how far the device has progressed. If nothing appears, the device has not talked to the management server yet.
The following subsections explain each symptom in detail.

### 70-ztp-device.sh stops with "zero-touch onboarding is a standalone-mode feature"

Flightctl mode is installed. Zero-touch onboarding is available only in standalone mode.

In flightctl mode, use flightctl's enrollment requests and auto-approval.

### 70-ztp-device.sh stops with "margo-edge-03 already exists"

The edge-03 VM you created earlier is still there.

Delete it with `deploy/uninstall.sh --vms`, or with `sudo virsh destroy margo-edge-03` and `sudo virsh undefine margo-edge-03 --remove-all-storage`, then run the script again.

### edge-03 does not appear in the device list

You have not claimed it. A device without a claim does not join the list right away; it waits to be claimed.

Claim it under "Unclaimed devices" on the "Zero-touch onboarding" screen.
If `403` (`device-not-claimed`) appears on `mis` in the interface monitor, this is the situation.

### It does not appear among the unclaimed devices either

The VM's preparation (cloud-init) has not finished, or the manufacturer is not trusted.

First, run `sudo journalctl -u margo-wfm-client` on the VM to check that the client is running.
If `401` (`not-authenticated`) appears on `mis` in the interface monitor, the management server does not accept the device's certificate. Check that the manufacturer's CA is trusted.

### Zero-touch onboarding returns 409 client-id-conflict

Another device is already using the name you claimed. Within the management server, each name must belong to exactly one device.

Remove the claim and claim the device again with another name.

### An added container device stays "stopped"

The container device stops right after it is powered on (`sudo podman ps -a` shows `margo-ztp-NN` as `Exited (255)`, with an empty log).
A container device runs systemd, so each one uses about 10 inotify instances of the host's root user (one more for each application it runs). The image turns off the password-prompt watchers and udev, which a container does not use.
When the limit (`fs.inotify.max_user_instances`, 128 by default) is used up, systemd cannot start.
For the same reason `margo-container-devices.path`, which receives the add and remove requests of the UI, can go to `failed`.

`deploy/container-devices.sh add` detects this, prints the reason and stops.
Remove a container device you do not use, or ask the host's administrator to raise the limit.
Then power the stopped devices on again with `deploy/container-devices.sh restore`.
When requests from the UI are not processed, run `sudo systemctl reset-failed margo-container-devices.path` and `sudo systemctl start margo-container-devices.path`.

### "Simulator not reachable." is shown

The device simulator's container, `margo-device-sim`, is not running.

Restart it with `deploy/30-margo.sh --only sim`.

### Simulated devices stay "waiting" or "error"

The claims have disappeared, or the simulated devices cannot reach the management server.

Check the simulator's log with `sudo podman logs --tail 50 margo-device-sim`.
If that does not fix it, click "Remove all" and add the devices again.

### Reasons appear under "device(s) skipped" for a policy

A device does not meet the placement constraints, or its ports conflict.
For example, trying to place Vision Inspector on a device without a camera produces this reason.

Read the reason shown and review the policy's targets, application, and settings.

### A policy stopped with "rollout paused automatically"

A device reported `failed` partway through a staged rollout.
The policy stops the rollout itself to keep the failure from spreading.

Find the cause from the details of the failed deployment and the device's log, fix it, then click "Resume".
Changing the version or settings and saving also resumes the rollout.

### It stays at "staged rollout: waiting for the current wave (N device(s)) to be installed"

Devices in the previous wave have not reported `installed` yet.
In a staged rollout, the next wave starts only after every device in the current wave is running. If a device is offline, outside its update window, or in downtime, the rollout keeps waiting here.

Check the devices' state and the "Update window per site".

### The site update window has no effect on simulated devices

This is expected behavior.
From the `client-config` extension, simulated devices read only the request to renew their certificate, not the time window.

Check the effect of the time window with real devices (the Margo management client).

## Workload Management API responses

This section covers retry-related responses and errors returned when you call the Workload Management API.
The retry rules are in [Retry Semantics](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#retry-semantics) in the specification.

### 503 with Retry-After is returned

The management server is in maintenance mode.
It is saying "I cannot handle this right now", and `Retry-After` tells you how many seconds to wait before retrying.

Turn off maintenance mode in "Management server settings".

### 429 with Retry-After is returned

You exceeded the rate limit.

Relax the rate limit in "Management server settings".

### The TLS handshake fails

The management server does not accept the client's certificate.
Either there is no certificate, the certificate is outside this management server's namespace, or the certificate does not chain to the bundle.

Check the client's certificate and the state of the root CA rotation.

## Observability

This section covers problems where no data appears on the observability screen.

### No data appears in the graphs

Exporting is not allowed for that device. By default, device data is not sent anywhere.

On the "Observability" screen, turn on "Export" for that device.

### Kubernetes Pod metrics have no labels

These are Pods that were running before the collector was installed.
The variables for the OTLP endpoint are injected when a Pod is created, so earlier Pods do not have them.

Recreate the Pods.

## Starting over

If nothing else works, or you want to try again from a clean state, you can choose from three levels of starting over.

The lightest is "Reset demo" in the UI ([Resetting the demo](ui-overview.en.md#resetting-the-demo)).
It returns deployments and settings to their defaults and puts zero-touch onboarded devices back to "waiting".

To rebuild the whole setup, run `deploy/uninstall.sh` and then `deploy/up.sh`.

To delete everything and rebuild, run `deploy/uninstall.sh --purge -y` and then `deploy/up.sh`.
This also renews the certificate infrastructure.
