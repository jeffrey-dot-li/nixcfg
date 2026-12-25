# The Nix Store volume on macOS

macOS keeps the system disk read-only, so the Lix installer puts `/nix` on its
own APFS volume called **Nix Store**. On a FileVault Mac that volume is
encrypted with a random password, which is not your login password. The
installer saves it in the **System** keychain, and a launchd service reads it at
boot to unlock and mount `/nix`.

The keychain entry is normally the only copy of that password, and the volume
has no recovery key. If the entry is lost or overwritten, the volume can't be
unlocked and Nix has to be reinstalled. The steps below make sure there is a
second copy and a way back in.

## After installing Lix

Do these right after
`curl -sSf -L https://install.lix.systems/lix | sh -s -- install`.

1. **Back up the volume password.** Print it and save it in Proton Pass as
   `Nix Store volume password (<hostname>)`:

   ```sh
   sudo security find-generic-password -s "Nix Store" -w /Library/Keychains/System.keychain
   ```

   Search by service (`-s "Nix Store"`). On these Macs, searching by label
   (`-l`) or account (`-a`) didn't find the entry.

2. **Keep a shell that doesn't need `/nix`.** In the built-in Terminal.app, open
   Settings → General → "Shells open with" → Command, and set it to `/bin/zsh`.
   If `/nix` fails to mount, Terminal.app still opens, while kitty and the
   Nix-managed fish do not.

3. **Note the volume UUID** next to the password in Proton Pass:

   ```sh
   diskutil info "Nix Store" | grep "Volume UUID"
   ```

## Don't edit the entry in Keychain Access

Leave the `Nix Store` entry alone in Keychain Access. Changing its password
there replaces the stored copy but leaves the volume's password unchanged, so
neither one unlocks the disk any more. To read the password, use the `security`
command above or "Show password" in Keychain Access, nothing else.

## If macOS asks for the "Nix Store" password at boot

This can happen after a macOS update, when macOS tries to mount the volume
before the Nix service has unlocked it. Your login password won't work here.

1. Click **Cancel**.
2. Open Terminal.app (with `/bin/zsh`, see above) and unlock from the keychain.
   The password goes through a pipe, so it isn't shown on screen or saved in
   shell history:

   ```sh
   sudo security find-generic-password -s "Nix Store" -w /Library/Keychains/System.keychain \
     | sudo diskutil apfs unlockVolume "<VOLUME-UUID>" -stdinpassphrase
   ```

   If the keychain entry is missing, paste the password from Proton Pass when
   asked instead:

   ```sh
   sudo diskutil apfs unlockVolume "<VOLUME-UUID>"
   ```

3. Check that it mounted at `/nix` and not `/Volumes/Nix Store`:

   ```sh
   ls /nix/store | head -n 3
   ```

   If it mounted under `/Volumes`, remount it:

   ```sh
   sudo diskutil unmount "Nix Store"
   sudo diskutil mount -mountPoint /nix "<VOLUME-UUID>"
   ```

4. Check the pieces that a macOS update can reset, then rebuild:

   ```sh
   cat /etc/synthetic.conf          # needs a line: nix
   grep -i nix /etc/fstab           # needs the "Nix Store" line with nobrowse
   sudo launchctl list | grep -i nix
   ```

   Then run `sudo darwin-rebuild switch --flake .#<hostname>`.

## If the keychain entry is lost and there's no backup

The password is random, so it can't be guessed. First look for a copy: a local
Time Machine snapshot from before the loss (`tmutil listlocalsnapshots /`) or a
backup of `/Library/Keychains/System.keychain`. Snapshots are only kept for
about a day, so check soon. If there's no copy, delete the volume and reinstall.
`/nix` only holds the store, which gets rebuilt from this flake; your home
directory is not on it.

1. If `/nix` was installed by the Lix installer and is still mounted,
   `/nix/lix-installer uninstall` undoes what the installer set up; still check
   the `/etc` shell files below. Otherwise, by hand:

   ```sh
   # Stop the Nix launchd services and remove them
   ls /Library/LaunchDaemons | grep -i -E "nix|darwin"
   sudo launchctl bootout system/org.nixos.nix-daemon 2>/dev/null
   sudo launchctl bootout system/org.nixos.darwin-store 2>/dev/null
   sudo rm -f /Library/LaunchDaemons/org.nixos.*.plist

   # Restore the shell files nix-darwin replaced, if backups exist
   ls -la /etc/zshrc /etc/bashrc /etc/zprofile /etc/*.backup-before-nix /etc/*.before-nix-darwin 2>/dev/null
   # e.g. sudo mv /etc/zshrc.backup-before-nix /etc/zshrc

   # Remove the old volume's fstab line (opens an editor), keychain entry and volume
   sudo vifs
   sudo security delete-generic-password -s "Nix Store" /Library/Keychains/System.keychain
   sudo diskutil apfs deleteVolume "<VOLUME-UUID>"

   # Remove leftover Nix files and build users
   sudo rm -rf /etc/nix /var/root/.nix-profile /var/root/.nix-defexpr /var/root/.nix-channels \
     ~/.nix-profile ~/.nix-defexpr ~/.nix-channels
   for u in $(dscl . -list /Users | grep _nixbld); do sudo dscl . -delete /Users/$u; done
   sudo dscl . -delete /Groups/nixbld
   ```

2. Reboot.
3. Install Lix and bootstrap the flake as described in the
   [README](../README.md#mac-os). Then do the
   [After installing Lix](#after-installing-lix) steps again for the new
   password.
