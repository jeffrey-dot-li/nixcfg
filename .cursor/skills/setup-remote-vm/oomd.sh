#!/usr/bin/env bash
# Automatic kills under memory pressure (see SKILL.md, Step 4.5), plus the
# memory cap for one user's slice.
#
# Usage, on the VM:  sudo bash oomd.sh <user> [cap, default 50G]
# Idempotent: rerunning rewrites the drop-in and the cap.
set -euo pipefail

user=${1:?usage: sudo bash oomd.sh <user> [cap]}
cap=${2:-50G}
[ "$(id -u)" = 0 ] || { echo "run with sudo" >&2; exit 1; }
uid=$(id -u "$user")

if ! command -v oomctl >/dev/null; then
  DEBIAN_FRONTEND=noninteractive apt-get install -y systemd-oomd
fi

# Applies to every user-<uid>.slice. systemd-oomd reads the slice's PSI
# "full" memory pressure (share of time all its tasks were stalled on memory);
# above the limit for the whole duration, it kills the descendant cgroup
# reclaiming the most memory: one pi background task (tmux-spawn-*.scope),
# one Rex terminal (rex.service/terminal*), or one SSH session scope.
install -d /etc/systemd/system/user-.slice.d
cat >/etc/systemd/system/user-.slice.d/50-oomd.conf <<'EOF'
[Slice]
ManagedOOMMemoryPressure=kill
ManagedOOMMemoryPressureLimit=30%
ManagedOOMMemoryPressureDurationSec=20s
EOF

systemctl daemon-reload
systemctl enable --now systemd-oomd.service
# Leave room outside the cap for system.slice (Docker, tailscaled, guest
# agents) and kernel memory charged to no cgroup.
systemctl set-property "user-$uid.slice" MemoryMax="$cap"

echo "cap: $(systemctl show "user-$uid.slice" -p MemoryMax --value) bytes"
oomctl | sed -n '/Memory Pressure Monitored CGroups/,$p' | head -12
