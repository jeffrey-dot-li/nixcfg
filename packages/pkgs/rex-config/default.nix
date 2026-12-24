# Shared Rex configuration. $out/share/rex/init.lua is the config itself;
# `rex-config-link` points ~/.config/rex/init.lua at the copy in whichever
# profile installs this package (a nix-darwin/NixOS system, or `nix profile` on
# a VM), so rebuilding or `nix profile upgrade` updates it without re-linking.
# Machine-specific settings go in the unmanaged ~/.config/rex/local.lua.
{
  lib,
  fetchFromGitHub,
  runCommand,
  writeShellScript,
  jq,
  workflow-tools,
}: let
  # Cmd+Shift+V pastes a clipboard image as a file path, uploading it first when
  # the pane is on another Rex server (pi then attaches the path). init.lua loads
  # it from the store by absolute path, so nothing is linked beside init.lua.
  imagePaste = fetchFromGitHub {
    owner = "pablasso";
    repo = "rex-image-paste";
    rev = "1d883efb5d348477796733555306f2e445a3593e";
    hash = "sha256-bbClHHHmhovu0A862BgwhhDDZuUNfICDOCPQyh+F6Oo=";
  };

  # Best effort: ask an already-running Rex server to reload its config. The
  # system rebuilds call this after relinking; it never starts a server. On a Mac
  # the CLI inside Rex.app comes first, so it matches the app's own server.
  reload = writeShellScript "rex-config-reload" ''
    for rex in \
      "$HOME/Library/Application Support/com.superlogical.rex/RexServer/Versions/Current/Rex Server.app/Contents/MacOS/rex" \
      /run/current-system/sw/bin/rex \
      "$HOME/.nix-profile/bin/rex" \
      /usr/bin/rex; do
      if [ -x "$rex" ]; then
        exec "$rex" --autostart=false --timeout 5s config reload >/dev/null 2>&1
      fi
    done
    exit 0
  '';
  # Opens an nvim-beside link from Pi (extensions/file-links.ts) on whichever of
  # your Rex servers its pane is. On a Mac, ⌘-click hands them to an app that runs
  # this (hosts/darwin/nvim-links.nix). Servers are asked at once: one may be off.
  openBeside = writeShellScript "open-beside" ''
    url=''${1:?usage: open-beside nvim-beside:///path?block=...}
    for rex in \
      "$HOME/Library/Application Support/com.superlogical.rex/RexServer/Versions/Current/Rex Server.app/Contents/MacOS/rex" \
      /run/current-system/sw/bin/rex "$HOME/.nix-profile/bin/rex" /usr/bin/rex; do
      [ -x "$rex" ] && break
    done
    unset REX_BLOCK REX_SERVER
    answers=$(mktemp -d); trap 'rm -rf "$answers"' EXIT
    ask() { # a name for its answer, then how to reach the server
      name=$1; shift
      "$rex" --autostart=false --timeout 10s "$@" do ${./open-beside.lua} url="$url" >/dev/null 2>"$answers/$name" && : >"$answers/$name.ok"
    }
    ask 0 &
    n=0
    while IFS= read -r server; do
      n=$((n + 1)); ask "$n" -S "$server" </dev/null &
    done < <("$rex" --autostart=false hosts list --json 2>/dev/null | ${jq}/bin/jq -r '[.hosts[].host.endpoints[0]] | unique[]')
    for _ in $(seq $((n + 1))); do
      ls "$answers"/*.ok >/dev/null 2>&1 && exit 0
      wait -n || true
    done
    # Say what went wrong where the pane is, rather than that others don't have it.
    message=$(cat "$answers"/* | grep -v "no such pane" | head -1)
    echo "''${message:-That Pi is no longer open.}" >&2
    exit 1
  '';

  link = writeShellScript "rex-config-link" ''
    set -eu
    dir="''${XDG_CONFIG_HOME:-$HOME/.config}/rex"
    target=""
    # For `nix profile` machines (VMs). nix-darwin and NixOS hosts link it on
    # every rebuild instead (hosts/*/rex-config.nix); their system profile does
    # not include share/rex.
    for profile in "$HOME/.nix-profile" "/etc/profiles/per-user/$USER"; do
      if [ -e "$profile/share/rex/init.lua" ]; then
        target="$profile/share/rex/init.lua"
        break
      fi
    done
    if [ -z "$target" ]; then
      echo "rex-config-link: no profile provides share/rex/init.lua; install nixcfg first" >&2
      exit 1
    fi
    mkdir -p "$dir"
    if [ -e "$dir/init.lua" ] && [ ! -L "$dir/init.lua" ]; then
      backup="$dir/init.lua.bak-$(date +%s)"
      mv "$dir/init.lua" "$backup"
      echo "rex-config-link: moved your existing init.lua to $backup"
    fi
    ln -sfn "$target" "$dir/init.lua"
    echo "rex-config-link: $dir/init.lua -> $target"
    echo "rex-config-link: done; nix profile upgrade keeps it current from now on"
    ${reload} || true
  '';
in
  runCommand "rex-config" {meta.description = "Shared Rex config, plus link and reload commands";} ''
    mkdir -p $out/share/rex
    substitute ${./init.lua} $out/share/rex/init.lua \
      --replace-fail @imagePaste@ ${imagePaste}/init.lua \
      --replace-fail @workflowTools@ ${workflow-tools}
    install -Dm755 ${link} $out/bin/rex-config-link
    install -Dm755 ${reload} $out/bin/rex-config-reload
    install -Dm755 ${openBeside} $out/bin/open-beside
  ''
