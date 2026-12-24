{
  inputs,
  pkgs,
  lib,
  ...
}: let
  user = "jeffreyli";
in {
  imports = [
    (import ../rex-config.nix user)
    (import ../file-handlers.nix user)
    (import ../nvim-links.nix user)
  ];
  users.knownUsers = [user];
  networking.hostName = "co-applin";
  # Open Markdown in Rex, not Notion (which claimed it); see ../file-handlers.nix.
  nixcfg.fileHandlers."net.daringfireball.markdown" = "com.superlogical.rex";
  nix.settings = {
    allowed-users = ["@wheel" user];
    trusted-users = ["@wheel" user];
  };
  users.users."${user}" = {
    home = "/Users/${user}";
    shell = pkgs.zsh;
    # HACK.
    # If we set to bin/nucleus by default, it can't read system environment variables properly (So `nix` will not be defined)
    # We set it to zsh, and then load the shellWrapper in the ~/.profile from the $SHELL_PATH environment variable
    uid = 502;
  };
}
