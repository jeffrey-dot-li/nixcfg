# Declarative default apps: `nixcfg.fileHandlers` maps a content type (UTI) to
# the bundle ID of the app that opens it, for every role. macOS keeps these
# defaults in the LaunchServices database, not a file nix can own, so each
# activation converges the database to the declared map: entries that already
# match are left alone, the rest are requested and reported. Types not declared here
# are not touched, and removing an entry leaves its current default in place.
#
# macOS 26 asks the user to confirm every default-app change in a dialog, and
# applies it only once accepted; the call itself returns 0 either way. An
# activation that is already in sync calls nothing, so it shows no dialog; one
# that finds drift shows one dialog per changed type.
#
# Find a file's type with `mdls -name kMDItemContentType <file>`, and an app's
# bundle ID with `osascript -e 'id of app "<Name>"'`. Never fails the switch.
# A declined request leaves the old default, and the next activation asks again.
user: {
  config,
  lib,
  ...
}: let
  handlers = config.nixcfg.fileHandlers;
  # JXA reaches LaunchServices without extra packages. The handler query
  # returns a CFString Ref, read with castRefToObject; an unknown type reads as
  # undefined.
  script = ''
    ObjC.import("CoreServices");
    const all = 0xFFFFFFFF;
    const current = (type) => {
      try { return ObjC.castRefToObject($.LSCopyDefaultRoleHandlerForContentType($(type), all)).js; }
      catch (e) { return undefined; }
    };
    Object.entries(${builtins.toJSON handlers}).map(([type, id]) => {
      const was = current(type);
      if (was === id) return type + ": " + id;
      const status = $.LSSetDefaultRoleHandlerForContentType($(type), all, $(id));
      return type + ": " + (status === 0 ? "asked to change " + was + " -> " + id + "; accept the macOS dialog" : "FAILED to set " + id + ", status " + status);
    }).join("\n");
  '';
in {
  options.nixcfg.fileHandlers = lib.mkOption {
    type = lib.types.attrsOf lib.types.str;
    default = {};
    example = {"net.daringfireball.markdown" = "com.superlogical.rex";};
    description = ''
      Content type (UTI) to the bundle ID of the app that opens it by default
      for ${user}, applied to the LaunchServices database on every activation.
    '';
  };

  config.system.activationScripts.postActivation.text = lib.mkIf (handlers != {}) (lib.mkAfter ''
    echo "file handlers:"
    sudo -u ${user} -H /usr/bin/osascript -l JavaScript -e ${lib.escapeShellArg script} 2>&1 | sed 's/^/  /' || true
  '');
}
