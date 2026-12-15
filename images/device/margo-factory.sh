#!/bin/bash
# First boot of a Margo container device: apply what the "factory" put at
# /usr/lib/margo-factory (read-only, device-specific), then run its onboarding
# step (firstboot.sh: the zero-touch image in standalone mode, the flightctl
# agent enrollment in flightctl mode). Runs once.
set -euo pipefail
F=/usr/lib/margo-factory
log() { echo "margo-factory: $*"; }

# trust anchor of the demo infrastructure (registry, management server)
if [ -f "$F/ca.crt" ]; then
  install -m 0644 "$F/ca.crt" /etc/pki/ca-trust/source/anchors/margo-infra-ca.crt
  update-ca-trust
fi
# device owner's maintenance account (same as the VM devices)
if ! id margo >/dev/null 2>&1; then
  useradd -m -G wheel margo
  echo 'margo:margo' | chpasswd
  echo 'margo ALL=(ALL) NOPASSWD:ALL' > /etc/sudoers.d/margo && chmod 0440 /etc/sudoers.d/margo
fi
if [ -f "$F/authorized_keys" ]; then
  install -d -m 0700 -o margo -g margo /home/margo/.ssh
  install -m 0600 -o margo -g margo "$F/authorized_keys" /home/margo/.ssh/authorized_keys
fi
mkdir -p /var/lib/margo /etc/margo
if [ -f "$F/firstboot.sh" ]; then
  log "running the onboarding step"
  bash "$F/firstboot.sh"
fi
touch /var/lib/margo-factory.done
log "done"
