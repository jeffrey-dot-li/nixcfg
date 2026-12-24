# Makes ⌘-click on a file link from Pi open it in Neovim. A plain click goes to
# Pi, which handles it; ⌘-click goes to Rex, which asks macOS for an app that
# knows nvim-beside links. This is that app: it only runs rex-config's
# open-beside, which finds the Pi, also on another machine.
#
# macOS wants a real app bundle, made by its own osacompile, so it is built on
# activation, when what it runs has changed. Never fails the switch.
user: {
  config,
  lib,
  pkgs,
  self',
  ...
}: let
  home = config.users.users.${user}.home;
  id = "li.jeffrey.open-in-neovim";
  source = pkgs.writeText "open-in-neovim.applescript" ''
    on open location link
      try
        do shell script "${self'.packages.rex-config}/bin/open-beside " & quoted form of link
      on error message
        display notification message with title "Could not open the file"
      end try
    end open location
  '';
  install = pkgs.writeShellScript "install-open-in-neovim" ''
    set -eu
    app="$HOME/Applications/Open in Neovim.app"
    plist="$app/Contents/Info.plist"
    [ "$(cat "$app/Contents/Resources/source" 2>/dev/null)" = "${source}" ] && exit 0
    mkdir -p "$HOME/Applications"
    rm -rf "$app"
    /usr/bin/osacompile -o "$app" ${source}
    set_key() { /usr/libexec/PlistBuddy -c "Add :$1" "$plist" 2>/dev/null || /usr/libexec/PlistBuddy -c "Set :''${1/ string/}" "$plist"; }
    set_key "CFBundleIdentifier string ${id}"
    set_key "LSUIElement bool true"
    /usr/libexec/PlistBuddy \
      -c "Add :CFBundleURLTypes array" \
      -c "Add :CFBundleURLTypes:0 dict" \
      -c "Add :CFBundleURLTypes:0:CFBundleURLName string Pi file link" \
      -c "Add :CFBundleURLTypes:0:CFBundleURLSchemes array" \
      -c "Add :CFBundleURLTypes:0:CFBundleURLSchemes:0 string nvim-beside" "$plist"
    printf %s "${source}" > "$app/Contents/Resources/source"
    /usr/bin/codesign --force --sign - "$app" 2>/dev/null
    /System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister -f "$app"
    echo "installed $app"
  '';
in {
  system.activationScripts.postActivation.text = lib.mkAfter ''
    sudo -u ${user} -H ${install} || true
  '';
}
