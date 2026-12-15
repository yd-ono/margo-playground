#!/bin/bash
# Sourced by deploy/50-edge-vms.sh and deploy/container-devices.sh.
# Device-owner settings of the flightctl agent (configuration only, flightctl is
# not modified): report the hardware facts the Margo Gateway turns into the
# device's Margo profile (CPU cores, memory, free storage), since there is no
# Margo WFM client on the device in flightctl mode.
FCTL_OWNER=$(cat <<'O'
mkdir -p /etc/flightctl/conf.d /usr/lib/flightctl/custom-info.d
cat > /etc/flightctl/conf.d/50-margo-system-info.yaml <<'Y'
system-info:
  - hostname
  - kernel
  - distroName
  - distroVersion
  - distroId
  - productName
  - productUuid
  - productSerial
  - biosVendor
  - netInterfaceDefault
  - netIpDefault
  - netMacDefault
  - cpuCores
  - cpuProcessors
  - cpuModel
  - memoryTotalKb
  - managementCertNotAfter
  - managementCertSerial
  - tpmVendorInfo
Y
cat > /usr/lib/flightctl/custom-info.d/margoStorageAvailableGiB <<'S'
#!/bin/sh
df -B1 --output=avail /var | tail -1 | awk '{printf "%.1f", $1/1073741824}'
S
cat > /usr/lib/flightctl/custom-info.d/margoMemoryAvailableGiB <<'S'
#!/bin/sh
awk '/^MemAvailable/{printf "%.1f", $2/1048576}' /proc/meminfo
S
chmod 755 /usr/lib/flightctl/custom-info.d/margo*
O
)
