{
  pkgs,
  lib,
  config,
  ...
}: {
  nix = {
    # gc kills ssds
    gc.automatic = false;

    # nix but cooler
    # macOS 27 rejects a rule in Lix's sandbox profile (errno ENOTSUP), so every
    # sandboxed build fails with exit code 1 and no output. Lix commit 3d326c50ff
    # fixes it (https://git.lix.systems/lix-project/lix/issues/1308), but 2.95.4
    # and 2.96.0 lack it. Drop the patch once the Lix in nixpkgs has the fix; it
    # then no longer applies, and building Lix fails.
    package =
      if pkgs.stdenv.hostPlatform.isDarwin
      then
        pkgs.lix.overrideAttrs (old: {
          patches = (old.patches or []) ++ [./patches/lix-darwin-sandbox-macos-27.patch];
        })
      else pkgs.lix;

    # Make builds run with low priority so my system stays responsive
    # daemonCPUSchedPolicy = "idle";
    # daemonIOSchedClass = "idle";
    optimise.automatic = true;
    settings = {
      # flake-registry = "/etc/nix/registry.json";
      # use binary cache, its not gentoo

      builders-use-substitutes = true;
      # allow sudo users to mark the following values as trusted
      allowed-users = ["@wheel" "jeffrey" "jeffreyli"];
      trusted-users = ["@wheel" "jeffrey" "jeffreyli"];
      commit-lockfile-summary = "chore: Update flake.lock";
      accept-flake-config = true;
      keep-derivations = true;
      keep-outputs = true;
      warn-dirty = false;

      sandbox = "relaxed";
      max-jobs = "auto";
      # continue building derivations if one fails
      keep-going = true;
      log-lines = 20;
      # https://discourse.nixos.org/t/lix-mismatch-in-feature-name-compared-to-nix/59879/8
      # Pipe operators is broken in lix
      extra-experimental-features = ["flakes" "nix-command" "pipe-operator"];
      # extra-experimental-features = ["flakes" "nix-command" "recursive-nix" "ca-derivations"];

      # extra-sandbox-paths = [config.programs.ccache.cacheDir];

      experimental-features = ["flakes" "nix-command" "pipe-operator"];

      # use binary cache, its not gentoo
      substituters = [
        "https://cache.nixos.org"
        "https://nix-community.cachix.org"
      ];

      trusted-public-keys = [
        "cache.nixos.org-1:6NCHdD59X431o0gWypbMrAURkbJ16ZPMQFGspcDShjY="
        "nix-community.cachix.org-1:mB9FSh9qf2dCimDSUo8Zy7bkq5CX+/rkCWyvRCYg3Fs="
      ];
    };
  };

  # WE DONT WANT TO BUILD STUFF ON TMPFS
  # ITS NOT A GOOD IDEA
  # systemd.services.nix-daemon = {
  #   environment.TMPDIR = "/var/tmp";
  # };

  # # this makes rebuilds little faster
  # system.switch = {
  #   enable = false;
  #   enableNg = true;
  # };
}
