#!/usr/bin/env bash
# Create (or update) the `rescue` login: a separate local user whose SSH
# sessions run outside your capped user slice (see SKILL.md, Step 4.6).
#
# Usage, on the VM:  sudo bash rescue-user.sh "<ssh public key line>"
# Idempotent: rerunning replaces the key and rewrites the sudoers rule.
set -euo pipefail

key=${1:?usage: sudo bash rescue-user.sh "<ssh public key line>"}
user=rescue
[ "$(id -u)" = 0 ] || { echo "run with sudo" >&2; exit 1; }

# Plain bash, no fish and no Nix profile, so logging in touches little memory.
if ! id "$user" >/dev/null 2>&1; then
  useradd --create-home --shell /bin/bash \
    --comment "SSH login outside the capped user slice" "$user"
fi
usermod --shell /bin/bash "$user"

home=$(getent passwd "$user" | cut -d: -f6)
install -d -m 700 -o "$user" -g "$user" "$home/.ssh"
printf '%s\n' "$key" >"$home/.ssh/authorized_keys"
chown "$user:$user" "$home/.ssh/authorized_keys"
chmod 600 "$home/.ssh/authorized_keys"

# It exists to kill your processes, so it needs root without a password
# (it has no password; key-only SSH is its only way in).
rule=/etc/sudoers.d/90-rescue
printf '%s ALL=(ALL) NOPASSWD:ALL\n' "$user" >"$rule.tmp"
chmod 440 "$rule.tmp"
visudo -cqf "$rule.tmp"
mv "$rule.tmp" "$rule"

uid=$(id -u "$user")
echo "rescue uid=$uid; its sessions go in user-$uid.slice"
echo "MemoryMax there: $(systemctl show "user-$uid.slice" -p MemoryMax --value)"
