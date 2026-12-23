{
  # This is the everything package. This is the shell env that I am shipping basically.
  inputs',
  pkgs,
  #
  lib,
  symlinkJoin,
  pixi,
  watch,
  dig,
  #
  nix-index,
  fish,
  elf-info,
  gh,
  unar,
  hexyl,
  dust,
  fd,
  libarchive,
  # dogdns,
  # Use custom git - this is override
  git,
  difftastic,
  devenv,
  # elfutils-cli,
  # lurk,
  fq,
  nixfmt-rfc-style,
  # psmisc,
  starship,
  # cd with memory
  zoxide,
  # better cat
  bat,
  tmux,
  nvim,
  # TODO: Customize: https://github.com/NotAShelf/microfetch
  fastfetch,
  htop,
  fzf,
  # Search
  ripgrep,
  less,
  # Better ls
  eza,
  # I'll keep alejandra here just because I assume that whereever you are working you will need to edit nix files.
  # I.E. to use this shell, you need a flake.nix, so you need to format that nix anyways.
  alejandra,
  direnv,
  nix-direnv,
  xdg-utils,
  nil,
  jq,
  # go
  go,
  pre-commit,
  # On gpu, need to use system c++ otherwise transformer-engine[jax] won't build
  # gcc,
  # pipx,
  krew,
  kubectl,
  kubernetes-helm,
  # awscli2,
  # eksctl,
  lsof,
  lazygit,
  elan,
  deno,
  cachix,
  pi,
  # VSIX + `pi-vscode-install` for installing Pi Coding on SSH remotes.
  pi-vscode,
  # Shared Rex config (share/rex/init.lua) + `rex-config-link`.
  rex-config,
  # Self-owned workflow CLIs (`review`, etc.)
  workflow-tools,
  # tailscale,
  terraform,
  tflint,
} @ args:
symlinkJoin {
  name = "profile";
  paths =
    (builtins.filter lib.isDerivation (builtins.attrValues args))
    ++ [
      # (
      #   pkgs.google-cloud-sdk.withExtraComponents [
      #     pkgs.google-cloud-sdk.components.gke-gcloud-auth-plugin
      #   ]
      # )
      # (pkgs.azure-cli.withExtensions [
      #   pkgs.azure-cli.extensions.aks-preview
      #   pkgs.azure-cli.extensions.k8s-extension
      # ])
      # So no longer complains about terminal xterm-kitty not installed
      pkgs.kitty.terminfo
      # rex CLI plus its xterm-rex terminfo entry and ssh guard file
      inputs'.rex.packages.rex

      # inputs'.nil.packages.default
      # inputs'.nh.packages.default
      # inputs'.hover-rs.packages.default
      # inputs'.guix-search.packages.default
      (pkgs.writeShellScriptBin "kubectl-krew" ''
        exec ${krew}/bin/krew "$@"
      '')
    ]
    ++ lib.optionals pkgs.stdenv.hostPlatform.isLinux [
      pkgs.bubblewrap
    ];
}
