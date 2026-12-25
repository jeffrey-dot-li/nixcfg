# Managing Secrets with Post-Quantum `age` + `agenix`

All `.age` secrets in this repository are encrypted to **post-quantum hybrid
(`ML-KEM-768 + X25519`)** `age1pq1...` recipients (requiring `age >= 1.3.0`),
defined in `secrets/age_keys.nix` and mapped in `secrets/agenix-rules.nix`.

- **User key** (`~/.config/age/pq-key.txt`, mode `0600`): used to edit and rekey
  secrets. Back this file up in your password manager.
- **Host key** (`/etc/age/<host>-pq-key.txt`, `root:root`, mode `0400`): used by
  NixOS (`age.identityPaths`) to decrypt secrets during activation. Never reuse
  an SSH host key for GitHub or secrets.

## Generating a new PQ age key pair

```sh
age-keygen -pq -o key.txt
age-keygen -y key.txt   # prints the age1pq1... public key for secrets/age_keys.nix
```

## Creating or editing a secret

1. Add the entry to `secrets/agenix-rules.nix` referencing both the target host
   key and your user key:
   ```nix
   "wifi/network1.age".publicKeys = [keys.systems.latte keys.users.jeffreyli];
   ```
2. Edit or create the secret (pass `-i ~/.config/age/pq-key.txt` so `agenix`
   uses your PQ identity):
   ```sh
   cd secrets
   agenix -e wifi/network1.age -i ~/.config/age/pq-key.txt
   ```
3. Verify decryption with the host key:
   ```sh
   sudo agenix -d wifi/network1.age -i /etc/age/latte-pq-key.txt
   ```
4. Rekey all secrets after changing `secrets/agenix-rules.nix`:
   ```sh
   cd secrets
   agenix -r -i ~/.config/age/pq-key.txt
   ```

## Notes

- Login passwords must be **hashed** before storing; see
  `users.users.<name>.hashedPassword` and `mkpasswd`.
- After migrating from classical `ssh-ed25519` `.age` files, rotate the
  underlying secrets (e.g. Cloudflare Tunnel token, Wi-Fi passwords) because old
  classical ciphertexts remain in git history.
