{
  inputs,
  pkgs,
  lib,
  config,
  self',
  ...
}: let
  user = "jeffreyli";
  keys = import ../../../secrets/ssh_keys.nix;
in {
  imports = [
    ./hardware-configuration.nix
    ./cloudflare.nix
    ./survey.nix
    ./secrets.nix
    ./gpu.nix
    ./steam.nix
    (import ../rex-config.nix user)
  ];
  boot.loader.systemd-boot.enable = true;
  boot.loader.efi.canTouchEfiVariables = true;
  boot.loader.systemd-boot.configurationLimit = 10;

  # Network proxy
  networking = {
    hostName = "latte";
    # Juse use ethernet by default.

    # wlps11s0 not working for some reason in `ip a`? TODO: Figure this out
    # wireless = {
    #   enable = true;
    #   secretsFile = config.age.secrets.wifi-ssid.path;
    #   # Bruh our fcking wifi ssid has a space in it :/ otherwise can use ext:WIFI_SSID
    #   networks."Wabu Wabu" = {
    #     pskRaw = "ext:SSID_PASSWORD";
    #   };
    #   interfaces = ["wlp11s0"];
    # };
  };
  # timedatectl list-timezones | grep Paris
  # time.timeZone = "Asia/Tokyo";
  time.timeZone = "America/Toronto";
  i18n.defaultLocale = "en_US.UTF-8";

  services.xserver.enable = true;
  hardware.graphics.enable = true;
  # hardware.graphics.enable32Bit = true;
  # KDE Plasma Desktop Environment
  services.displayManager.sddm.enable = true;
  services.desktopManager.plasma6.enable = true;

  # Select internationalisation properties.

  i18n.extraLocaleSettings = {
    LC_ADDRESS = "en_US.UTF-8";
    LC_IDENTIFICATION = "en_US.UTF-8";
    LC_MEASUREMENT = "en_US.UTF-8";
    LC_MONETARY = "en_US.UTF-8";
    LC_NAME = "en_US.UTF-8";
    LC_NUMERIC = "en_US.UTF-8";
    LC_PAPER = "en_US.UTF-8";
    LC_TELEPHONE = "en_US.UTF-8";
    LC_TIME = "en_US.UTF-8";
  };

  # Configure keymap
  services.xserver.xkb = {
    layout = "us";
    variant = "";
  };
  # Enable sound with pipewire.
  services.pulseaudio.enable = false;
  security.rtkit.enable = true;
  services.pipewire = {
    enable = true;
    alsa.enable = true;
    alsa.support32Bit = true;
    pulse.enable = true;
    # If you want to use JACK applications, uncomment this
    #jack.enable = true;

    # use the example session manager (no others are packaged yet so this is enabled by default,
    # no need to redefine it in your config for now)
    #media-session.enable = true;
  };

  # CUPS to print documents?
  services.printing.enable = true;

  # User account:
  users.users."${user}" = {
    isNormalUser = true;
    # Keep the user's systemd instance (and so the personal Rex server that
    # `ssh://latte` autostarts) running after logout; otherwise logging out
    # kills every Rex session.
    linger = true;
    # See note about login shell being se to bash.
    # shell = self'.packages.fish;
    description = "Li";
    openssh.authorizedKeys.keys = [
      keys.users.jeffreyli
      keys.users.jeffrey_cohere
      keys.users.junli
    ];
    extraGroups = ["networkmanager" "wheel" "docker"];
    packages = with pkgs; [
      kdePackages.kate
    ];
  };

  hardware.bluetooth = {
    enable = true;
    powerOnBoot = true;
  };

  environment.systemPackages = with pkgs; [
    minikube
    docker
    k3s
    kubernetes-helm
    kubectl # You'll likely want this too
    runc
  ];
  virtualisation.docker = {
    enable = true;
    # enableNvidia = true;
  };

  # Enable Docker service

  systemd.services.create-bash-symlink = {
    description = "Create /bin/bash symlink";
    wantedBy = ["multi-user.target"];
    serviceConfig = {
      Type = "oneshot";
      ExecStart = "${pkgs.coreutils}/bin/ln -sf /run/current-system/sw/bin/bash /bin/bash";
      RemainAfterExit = true;
    };
  };

  # Auto login

  services.displayManager.autoLogin.enable = true;
  services.displayManager.autoLogin.user = user;

  # Disable auto sleep
  services.logind.settings.Login = {
    "HandleSuspendKey" = "ignore";
    "HandleLidSwitch" = "ignore";
    "HandleLidSwitchDocked" = "ignore";
    "IdleAction" = "ignore";
  };

  # Install firefox.
  programs.firefox.enable = true;

  system.stateVersion = "24.11";
}
