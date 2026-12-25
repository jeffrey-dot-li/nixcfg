# Ghost of Tsushima freeze on `latte` — debugging notes

Status: **UNRESOLVED**. Written up so the search does not have to start over.
Host: `latte` (NixOS, `hosts/nixos/latte`). Game: Ghost of Tsushima DIRECTOR'S
CUT, Steam app id **2215430**.

## Symptom

Per the owner: the game **freezes on the loading screen**. Started roughly a
couple of months before 2026-10-25, suspected to follow a NixOS upgrade.

When driven interactively on 2026-10-25, the observable failure was **earlier**
than a freeze: pressing Play produced a coredump from `wine64-preloader`
**before the game launched**, while Steam's install script was running the PSPC
SDK installer.

    Command Line: .../Proton - Experimental/files/lib/wine/i386-unix/wine64-preloader \
                  .../files/lib/wine/i386-unix/wine64 \
                  icacls 'C:\ProgramData\Sony Interactive Entertainment Inc\PSPC_SDK\S22\2.50.00.10' \
                  /q /grant '*S-1-5-32-545:(OI)(CI)(WO,W,D)'

    Signal: 31 (SYS)          <- SIGSYS
    Stack: #0 _start (wine64-preloader + 0x1026)

**These may be two different bugs.** The "freeze on loading screen" symptom was
never reproduced; only this startup crash was. Do not assume they share a cause.

## Environment at time of debugging

|             |                                                                     |
| ----------- | ------------------------------------------------------------------- |
| GPU         | NVIDIA RTX 5070 Ti (GB203, Blackwell) + AMD Radeon 610M iGPU        |
| Driver      | `595.45.04`, via `nvidiaPackages.beta` (unpinned, tracks nixpkgs)   |
| Kernel      | `6.18.58` (nixpkgs default `linuxPackages`)                         |
| CPU         | AMD Ryzen 7 7700X, microcode `0xa60120c`                            |
| Session     | KDE Plasma 6.8.1 Wayland (`kwin_wayland`), Xwayland on `:0`/`:1`    |
| Proton      | `Proton - Experimental`, `experimental-11.0-20261014` (Wine 11)     |
| Proton pin  | `CompatToolMapping` -> `proton_experimental` for app 2215430        |
| Prefix      | `compatdata/2215430`, recreated 2026-09-30                          |
| Last played | `LastPlayed` = 2026-07-04 (per `userdata/*/config/localconfig.vdf`) |

`programs.nix-ld.enable = true` (see `hosts/nixos/latte/gpu.nix`).

## Verified findings

These were checked directly and reproduce.

### 1. The PSPC SDK never installed

The install script `install_pspc_sdk_runtime.bat` runs, in order:

    msiexec /quiet /i PsPcSdkRuntimeManager.msi
    msiexec /quiet /i PsPcSdkRuntimeInstaller.msi

Both MSIs are present in the game dir (`PsPcSdkRuntimeManager.msi` 1.8 MB,
`PsPcSdkRuntimeInstaller.msi` 373 MB). The result on disk is an **empty**
directory:

    pfx/drive_c/ProgramData/Sony Interactive Entertainment Inc/PSPC_SDK/S22/   <- empty, no files

So the SDK install does not complete, and `icacls` (which runs as part of it)
coredumps.

### 2. Wine itself works

    $ .../"Proton - Experimental"/files/bin/wine --version
    wine-11.0
    exit=0

So neither Wine nor the kernel is fundamentally unusable for Wine.

### 3. Wine's preloader calls `arch_prctl(ARCH_SET_FS)`, and it succeeds

`wine64-preloader` disassembly at `_start`:

    1016:  mov $0x1002,%rdi    ; rdi = 0x1002
    101d:  mov $0x9e,%rax      ; rax = 158 (arch_prctl)
    1024:  syscall
    1026:  mov %rsp,%rdi       ; <- coredump IP was here (+0x1026)

Subcode ground truth (from `asm/prctl.h`, confirmed):

| symbol        | value    |
| ------------- | -------- |
| `ARCH_SET_GS` | `0x1001` |
| `ARCH_SET_FS` | `0x1002` |
| `ARCH_GET_FS` | `0x1003` |
| `ARCH_GET_GS` | `0x1004` |

So Wine calls **`ARCH_SET_FS`**, not `SET_GS`. It **returns 0 (success)**:

    arch_prctl(ARCH_SET_FS, 0x7974d457a000) = 0
    --- SIGSEGV {si_addr=0x7974d4579fb0} ---

The subsequent fault is at `addr - 0x50` from the value just set. That is
**expected**: glibc's next TLS access reads a fixed offset from FS, and FS was
pointed at a bare `mmap`'d page with no TLS. Not a kernel bug.

### 4. 32-bit loader is absent; `nix-ld` ships only the 64-bit one

    /lib64/ld-linux-x86-64.so.2 -> .../nix-ld-2.0.6/libexec/nix-ld     (exists)
    /lib/ld-linux.so.2                                                  (MISSING)

Wine emits `_r_debug not found in ld.so` and
`/lib/ld-linux.so.2: could not open` depending on which entry point is used.
Whether this is on the game's actual launch path was **not** established —
Proton normally sets up its own runtime rather than relying on the host `/lib`.
Treat as a lead, not a cause.

### 5. Kernel/NVIDIA compatibility matrix (build results only)

| Kernel                         | NVIDIA 595.45.04 kernel modules | Note                                                                        |
| ------------------------------ | ------------------------------- | --------------------------------------------------------------------------- |
| `6.18.58` (current)            | running                         |                                                                             |
| `6.12.114` (LTS)               | **builds cleanly**              | all 5 `.ko` (nvidia, -drm, -modeset, -uvm, -peermem), signed, `DEPMOD` ok   |
| `7.3` (`linuxPackages_latest`) | **fails to compile**            | `nvidia/nv-gpio.c: fatal error: linux/of_gpio.h: No such file or directory` |

7.3 is therefore not an option while on driver 595. 6.12 is _buildable_; that
says nothing about whether it fixes the freeze.

## Retracted hypotheses — do not re-investigate

Recorded because these were stated during debugging and were **wrong**.

1. **"`arch_prctl(ARCH_SET_GS)` segfaults."** Wrong — `SET_GS` is `0x1001` and
   works. The test used `0x1002`, which is `SET_FS`. Constants were swapped.
2. **"`arch_prctl(ARCH_SET_FS)` is broken / kernel bug."** Wrong — it returns 0
   every time. The SIGSEGV was in the harness: setting FS to a non-TLS page and
   then calling into libc. Correct kernel behaviour.
3. **"`CONFIG_X86_FSGSBASE` is missing from the kernel config."** Wrong — that
   is not a mainline Kconfig symbol; FSGSBASE is unconditional on x86_64. Its
   absence from `.config` is normal.
4. **"NVIDIA 595 `Xid 109 CTX SWITCH TIMEOUT` regression."** Web search showed
   such reports exist for 595.x on RTX 50-series, but **no `Xid` was ever
   observed on this machine** (`journalctl -k` clean apart from the NIC's
   unrelated `XID 64a`). Unsupported here.
5. **"`patchelf` / `nixos-vscode-server` related."** Unrelated; that was a
   separate issue (see `inputs.md`, `vscode-server` entry).

Also note: my C reproducers were themselves buggy (they corrupted glibc TLS and
then blamed the kernel). Any future syscall-level testing should follow the
`wine64-preloader` pattern — set FS once, in a fresh process, then only use raw
`write(2)`/`exit` syscalls, no libc.

## Suggested next step

Do what should have been done first: **reproduce with logging and read the
Proton log**, rather than reasoning from synthetic tests.

Launch options for the game (Steam -> Properties -> Launch Options):

    PROTON_LOG=1 PROTON_LOG_DIR=/home/jeffreyli/got-logs DXVK_LOG_LEVEL=info VKD3D_DEBUG=warn gamemoderun %command%

then read `~/got-logs/steam-2215430.log`. Note the PSPC SDK `icacls` crash
happens _before_ the game, so if that still coredumps the freeze may never be
reachable until the SDK install is resolved.

Open questions worth answering from the log:

- Does the `icacls` coredump still happen under a real Steam launch?
- Are there `vkd3d`/`dxgi` errors before the freeze?
- Is the freeze (as opposed to the startup crash) still reproducible at all, and
  was it ever the same failure the owner described?

## Loose ends / side effects from this debugging session

- `~/.local/share/Steam/steamapps/compatdata/2215430/.../PSPC_SDK/S22/` left
  empty by the failed install. Safe to delete to force a clean re-run:
  `rm -rf .../drive_c/ProgramData/"Sony Interactive Entertainment Inc"`
- The prefix contains `My Documents BACKUP/` alongside `Documents/`
  (2026-09-30), i.e. a save-preservation attempt. Confirm saves before any
  prefix reset.
- `core.fsmonitor=false` was set **locally** in this repo (overrides the global
  `fsmonitor = true`) to stop git's fsmonitor daemon breaking `nix flake`
  evaluation via `.git/fsmonitor--daemon.ipc`. Revert with
  `git config --local --unset core.fsmonitor` when done.
- A stray empty file `EOF` exists at the repo root (likely a heredoc typo). Not
  touched.
- `hosts/nixos/nixos-defaults.nix` + `flake.nix` + `inputs.md` changes from the
  earlier `vscode-server` work are unrelated to this and were verified
  separately.
