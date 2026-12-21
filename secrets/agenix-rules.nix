# Post-quantum age recipients (ML-KEM-768 + X25519 via `age-keygen -pq`).
#
# User keys live at ~/.config/age/pq-key.txt (used to edit/rekey secrets via `agenix -i`).
# System keys live at /etc/age/<host>-pq-key.txt (used by NixOS agenix module at activation).
let
  keys = import ./age_keys.nix;
in {
  "wifi/empress.age".publicKeys = [keys.systems.latte keys.users.jeffreyli];
  "wifi/wabuwabu.age".publicKeys = [keys.systems.latte keys.users.jeffreyli];
  "cloudflared-environment.age".publicKeys = [keys.systems.latte keys.users.jeffreyli];
  "survey-tunnel-credentials.age".publicKeys = [keys.systems.latte keys.users.jeffreyli];
}
