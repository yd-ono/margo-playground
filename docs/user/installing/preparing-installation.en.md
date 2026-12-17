[日本語](preparing-installation.md) | **English**

# Preparing the installation

This document is for anyone who is about to build Margo Playground on their own host.
The build scripts rewrite the host's networks and firewall, so before you run them, you should know what gets created and which ports are used.

When you finish reading, you will be able to tell whether your host meets the requirements, and you will have a clear picture of what the environment looks like after the build (networks, VMs, ports and generated files).
Once you are ready, continue to the build instructions for either standalone mode or flightctl mode.

## Host requirements

This demo puts the management-side containers and the VMs that play the edge devices together on a single Linux host.
It does not have to be RHEL. It has been tested on RHEL 9.6 (kernel 5.14). The OS, CPU, memory, and disk guidelines are summarized under [Requirements in the README](../../../README.en.md#requirements).

You need `podman` (5.0 or later), `libvirt` / KVM (`virsh`, `virt-install`, `qemu-img`), `firewalld`, `genisoimage`, `python3`, `curl` and `ssh`.
If you build in flightctl mode, `helm` is also required.
All containers run under root podman, so work as a user who can use `sudo`.

You do not need to install Go or Node.js on the host, because every build runs inside a container.

You do, however, need an internet connection: the build downloads container images, VM cloud images, RPMs and MicroShift.
The VM images and container images take up several tens of GiB of disk space (at least 50 GiB free, 100 GiB recommended).

### VM sizing

To estimate CPU and memory, add up the VMs that will be created and leave some headroom for the control plane.

`deploy/up.sh` creates the following three VMs, for a total of 8 vCPUs and 14 GiB.

- edge-01: Fedora 44. 2 vCPUs, 3 GiB of memory
- edge-02: CentOS Stream 9 + MicroShift. 4 vCPUs, 8 GiB of memory
- gw-01: a Fedora 44 see-thru gateway. 2 vCPUs, 3 GiB of memory

In addition, there is edge-03 (Fedora 44, 2 vCPUs, 2 GiB of memory) for trying out zero-touch onboarding.
edge-03 is created only when you run `deploy/70-ztp-device.sh`.

## Networks that are created

The build script (`deploy/10-networks.sh`) creates two networks: one for the management-side containers and one for the edge VMs.
All of their names start with `margo-`. If they already exist, they are not recreated.

The following diagram shows the networks created inside the host and what connects to them.

```mermaid
flowchart TB
  subgraph host["Host (RHEL 9)"]
    GW["margo-gateway<br/>Workload Management API"]
    subgraph pnet["podman network margo-net (10.89.150.0/24)"]
      UI["margo-ui"]
      REG["margo-registry"]
      OBS["margo-otel-central<br/>margo-prometheus"]
      SIM["margo-device-sim<br/>(standalone)"]
      FC["margo-flightctl-*<br/>(flightctl)"]
    end
  end
  subgraph enet["libvirt network margo-edge (NAT, 192.168.150.0/24)"]
    BR["bridge virbr-margo<br/>host is .1, margo-gateway is .2"]
    E1["edge-01 .11"]
    E2["edge-02 .12"]
    G1["gw-01 .21"]
    E3["edge-03 .13<br/>(only when needed)"]
  end
  GW --- pnet
  GW --- BR
  BR --- E1 & E2 & G1 & E3
```

The key point is that only the Gateway (`margo-gateway`) spans both networks.

The first network, the podman network `margo-net` (`10.89.150.0/24`), is where the control-plane containers talk to each other.
It holds the UI, the registry, the central collector, Prometheus and, depending on the mode, either the device simulator or the flightctl containers.

The second network, the libvirt network `margo-edge`, is the NAT network that the edge VMs connect to.
Its bridge is `virbr-margo` (`192.168.150.0/24`), and the host is `.1`.
Each VM gets a fixed address over DHCP: edge-01 is `.11`, edge-02 is `.12`, gw-01 is `.21` and edge-03 is `.13`.

The Workload Management API is given a dedicated address on this edge bridge, `192.168.150.2`.
This works by connecting the Gateway container to the bridge through the podman network `margo-edge-direct`.
Why a dedicated address is needed is explained in [Notes for shared hosts](#notes-for-shared-hosts).

## Ports in use

The following table lists the ports that are listening after the build. Use it as a reference when you check the firewall or when you cannot connect.

| Port | Listens on | Purpose | Mode |
|---|---|---|---|
| 443 | `192.168.150.2` | Margo Workload Management API (mutual TLS) | Both |
| 9443 | Host | Certificate issuing service (Margo Identity Service: discovery, SPIFFE bundle, `/enroll/v1/svid`) | Both |
| 5050 | Host | Application Registry (OCI, TLS) | Both |
| 8800 | Host | App catalog UI | Both |
| 8480 | `127.0.0.1` | Gateway management API (`/wfm/v1`, used by the UI through nginx) | Both |
| 4318 | Host | Central OTLP/HTTP collector (used only by devices that are allowed to export data) | Both |
| 9095 | `127.0.0.1` | Prometheus | Both |
| 3443 | Host | flightctl API | flightctl only |
| 7443 | Host | flightctl agent endpoint (mutual TLS) | flightctl only |

The libvirt firewalld zone rejects all traffic other than DHCP, DNS and SSH.
Left as is, the VMs could not reach the management side, so `10-networks.sh` adds the ports the VMs use (443, 9443, 5050, 4318, 3443, 7443) to the `libvirt` zone.
This change is also written to the permanent configuration.

## Notes for shared hosts

This demo is designed to run on the same host as other demos.
For that reason, the build scripts touch nothing except what carries their own name (`margo-`).

Specifically, the following are left alone:

- Another local registry (`:5443`)
- registry-ui (`:8080`)
- libvirt VMs and networks whose names do not start with `margo-`
- Another Kubernetes (which DNATs 443/TCP on every address of the host)

The last one is the one that causes trouble.
The Margo specification requires the Workload Management API to use port 443 ([Transport](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#transport)).
On this host, however, port 443 is already taken by another Kubernetes.

So the Gateway is given a dedicated address on the edge bridge, `192.168.150.2`, and listens on 443 at that address.
From the devices' point of view, the Workload Management API URL is `https://192.168.150.2`.
The following diagram shows how the two port 443s stay out of each other's way.

```mermaid
flowchart LR
  VM["Edge VM"] -->|"https://192.168.150.2:443"| GW["margo-gateway<br/>(dedicated address)"]
  X[":443 on each host address"] -->|"DNAT (another demo)"| K["Another Kubernetes"]
```

Because the destination address is different, traffic from the edge VMs is not subject to the DNAT. It reaches the Gateway directly, on port 443 as the specification requires.

## Generated files

Everything the build generates goes into `.state/` at the top of the repository: the certificate infrastructure (CAs and keys), configuration, databases, registry contents, VM keys and so on.
Nothing is written anywhere else on the host, so when you clean up, this directory is all you need to look at.

These are the files you will refer to most often:

- `.state/mode`: the installed mode (`standalone` or `flightctl`)
- `.state/margo/data/`: the Gateway's data (`state.json`, the certificate infrastructure, caches). Owned by root
- `.state/vms/id_ed25519`: the SSH key for logging in to the VMs (user `margo`)
- `.state/edge-net.xml`: the libvirt network definition

`.state/` stays until you delete it. To remove it completely, see [Switching modes and uninstalling](switching-modes-and-uninstalling.en.md).

## Next steps

When you are ready, choose a setup and start the build.

If this is your first time, we recommend the default standalone mode. It is the reference setup that fully reproduces the Margo specification.
The instructions are in [Installing in standalone mode](installing-standalone.en.md).

The other option, flightctl mode, is a setup that makes existing software (flightctl) conform to the Margo specification.
The instructions are in [Installing in flightctl mode](installing-flightctl-mode.en.md).
