# The formalization survey website (autoformalization-guide/survey/web), served from
# this machine through the PC_Nixos Cloudflare tunnel. Two services:
#   formalization-survey  the Next.js server on localhost:3100, running the `pi` agent
#   cloudflared-survey    the tunnel that sends the public hostnames to it
# The site must be built first: `npm run build` in survey/web. After a rebuild of the
# site, `sudo systemctl restart formalization-survey`.
{
  config,
  pkgs,
  ...
}: let
  user = "jeffreyli";
  port = 3100;
  siteDir = "/home/${user}/Documents/autoformalization-guide/survey/web";
  tunnelId = "0d01da71-ab20-467b-a72e-b2d89c22e09f"; # PC_Nixos
  hostnames = ["formalizationsurvey.com" "www.formalizationsurvey.com" "survey.jeffreydotli.me"];

  tunnelConfig = pkgs.writeText "survey-tunnel.yml" ''
    tunnel: ${tunnelId}
    credentials-file: ${config.age.secrets.survey-tunnel-credentials.path}
    ingress:
    ${builtins.concatStringsSep "\n" (map (h: "  - hostname: ${h}\n    service: http://127.0.0.1:${toString port}") hostnames)}
      - service: http_status:404
  '';
in {
  systemd.services.formalization-survey = {
    description = "Formalization survey website (Next.js, pi agent)";
    after = ["network-online.target"];
    wants = ["network-online.target"];
    wantedBy = ["multi-user.target"];
    # The agent's shell needs pi, git, gh, ripgrep and curl. pi and gh read their
    # logins from the user's home directory.
    path = with pkgs; [nodejs git gh ripgrep curl gnutar gzip bash coreutils findutils gnugrep gnused] ++ ["/run/current-system/sw"];
    environment = {
      NODE_ENV = "production";
      SURVEY_AGENT = "pi";
      HOME = "/home/${user}";
    };
    serviceConfig = {
      User = user;
      Group = "users";
      WorkingDirectory = siteDir;
      # next start reads .env.local (access code, keys) from the working directory.
      ExecStart = "${pkgs.nodejs}/bin/node node_modules/next/dist/bin/next start -p ${toString port} -H 127.0.0.1";
      Restart = "on-failure";
      RestartSec = "5s";
    };
  };

  systemd.services.cloudflared-survey = {
    description = "Cloudflare tunnel PC_Nixos for the formalization survey";
    after = ["network-online.target" "formalization-survey.service"];
    wants = ["network-online.target"];
    wantedBy = ["multi-user.target"];
    serviceConfig = {
      ExecStart = "${pkgs.cloudflared}/bin/cloudflared tunnel --no-autoupdate --config ${tunnelConfig} run --post-quantum";
      Restart = "always";
      RestartSec = "5s";
      User = "cloudflared";
      Group = "cloudflared";
    };
  };
}
