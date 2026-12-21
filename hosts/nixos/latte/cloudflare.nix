{
  config,
  pkgs,
  lib,
  inputs,
  ...
}: {
  services.openssh = {
    enable = true;
    hostKeys = [
      {
        path = "/etc/ssh/ssh_host_mldsa44_ed25519_key";
        type = "mldsa44-ed25519";
      }
      {
        path = "/etc/ssh/ssh_host_ed25519_key";
        type = "ed25519";
      }
    ];
    settings = {
      PasswordAuthentication = false;
      KbdInteractiveAuthentication = false;
      PermitRootLogin = "no";
      # Strict post-quantum hybrid key exchange only (no classical downgrade).
      KexAlgorithms = [
        "mlkem768x25519-sha256"
        "mlkem768nistp256-sha256"
        "sntrup761x25519-sha512"
        "sntrup761x25519-sha512@openssh.com"
      ];
      # 256-bit symmetric ciphers only (CNSA 2.0 floor).
      Ciphers = [
        "aes256-gcm@openssh.com"
        "chacha20-poly1305@openssh.com"
        "aes256-ctr"
      ];
      Macs = [
        "hmac-sha2-512-etm@openssh.com"
        "hmac-sha2-256-etm@openssh.com"
      ];
      # Prefer PQ hybrid user keys; keep ssh-ed25519 until all client keys migrate.
      PubkeyAcceptedAlgorithms = "ssh-mldsa44-ed25519,ssh-mldsa44-ed25519-cert,ssh-ed25519,ssh-ed25519-cert-v01@openssh.com,sk-ssh-ed25519@openssh.com";
    };
  };
  networking.firewall = {
    enable = true;
    allowedTCPPorts = [22];
  };
  users.users.cloudflared = {
    isSystemUser = true;
    group = "cloudflared";
    description = "Cloudflare Tunnel user";
    home = "/var/lib/cloudflared";
    createHome = true;
  };
  users.groups.cloudflared = {};
  systemd.services.cloudflared = {
    description = "Cloudflare Tunnel";
    after = ["network.target" "network-online.target"];
    wants = ["network.target" "network-online.target"];
    wantedBy = ["multi-user.target"];
    serviceConfig = {
      ExecStart = "${pkgs.cloudflared}/bin/cloudflared tunnel --no-autoupdate run --post-quantum";
      Restart = "always";
      EnvironmentFile = [config.age.secrets.cloudflared-environment.path];
      RestartSec = "5s";
      User = "cloudflared";
      Group = "cloudflared";
    };
  };
  environment.systemPackages = with pkgs; [
    inputs.agenix.packages.${system}.agenix
    age
    cloudflared
  ];
}
