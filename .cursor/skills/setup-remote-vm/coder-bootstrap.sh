#!/usr/bin/env bash
# Re-bootstraps a root-run Coder workspace after a restart or rebuild, which
# clears /nix and /tmp but keeps /root (see SKILL.md, Coder-specific path).
# Idempotent. From the Mac:  ssh <alias> 'bash -s' < coder-bootstrap.sh
set -euo pipefail
echo "== preconditions"
id -u; grep PRETTY_NAME /etc/os-release; echo "pid1: $(cat /proc/1/comm)"
ls -ld /homeless-shelter 2>/dev/null && echo "WARN: /homeless-shelter exists" || true

echo "== install nix (single-user)"
if [ -x ~/.nix-profile/bin/nix ] && ~/.nix-profile/bin/nix --version; then
  echo "nix already present"
else
  curl -fsSL https://nixos.org/nix/install -o /tmp/nix-install-coder.sh
  NIX_CONFIG='build-users-group =' bash /tmp/nix-install-coder.sh --no-daemon --yes --no-channel-add
fi
NIX=~/.nix-profile/bin/nix
export NIX_REMOTE=local

echo "== build users"
getent group nixbld >/dev/null || groupadd -r nixbld
mkdir -p /var/empty
for i in 1 2 3 4; do
  getent passwd "nixbld$i" >/dev/null || useradd -r -M -g nixbld -G nixbld -d /var/empty -s /usr/sbin/nologin "nixbld$i"
done
getent group nixbld

echo "== ~/.config/nix/nix.conf"
c=~/.config/nix/nix.conf; mkdir -p ~/.config/nix; touch "$c"
sed -i '/^build-users-group *= *$/d' "$c"
set_key() { grep -q "^$1 *=" "$c" || echo "$1 = $2" >> "$c"; }
set_key experimental-features "nix-command flakes"
set_key build-users-group nixbld
set_key sandbox false
set_key sandbox-fallback false
set_key max-jobs 2

echo "== cachix substituter"
if ! grep -q 'jeffrey-dot-li.cachix.org' /etc/nix/nix.conf 2>/dev/null; then
  mkdir -p /etc/nix
  cat >> /etc/nix/nix.conf <<'NIXEOF'
substituters = https://cache.nixos.org https://jeffrey-dot-li.cachix.org
trusted-public-keys = cache.nixos.org-1:6NCHdD59X431o0gWypbMrAURkbJ16ZPMQFGspcDShjY= jeffrey-dot-li.cachix.org-1:51yl0v8t0p7246iaELLSQ4m1Lq2iYWANpyewFgrqJhM=
NIXEOF
fi
$NIX config show | grep -E '^(build-users-group|sandbox|sandbox-fallback|max-jobs|experimental-features|substituters) ='

echo "== profile"
if $NIX profile list 2>/dev/null | grep -q 'jeffrey-dot-li/nixcfg'; then
  $NIX profile upgrade --refresh '.*'
else
  $NIX profile add github:jeffrey-dot-li/nixcfg#default --priority 4
fi
$NIX profile list | grep -E 'Name|Original' | head -6
~/.nix-profile/bin/pi --version
echo "== rex server"
export REX_RUNTIME_DIR=/tmp/rex-run
~/.nix-profile/bin/rex server start
~/.nix-profile/bin/rex whoami | head -2
echo "== done"
