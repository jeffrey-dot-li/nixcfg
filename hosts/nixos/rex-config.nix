# Points ~/.config/rex/init.lua at the shared Rex config (packages/pkgs/rex-config)
# on every activation, so a rebuild is the whole update: no link command to run.
# Machine-specific settings stay in the unmanaged ~/.config/rex/local.lua.
user: {
  config,
  pkgs,
  self',
  ...
}: let
  home = config.users.users.${user}.home;
  initLua = "${self'.packages.rex-config}/share/rex/init.lua";
in {
  system.activationScripts.rexConfig = {
    deps = ["users"];
    text = ''
      dir=${home}/.config/rex
      install -d -o ${user} -m 755 "$dir"
      if [ -e "$dir/init.lua" ] && [ ! -L "$dir/init.lua" ]; then
        mv "$dir/init.lua" "$dir/init.lua.bak-$(date +%s)"
      fi
      ln -sfn ${initLua} "$dir/init.lua"
      chown -h ${user} "$dir/init.lua"
      # Apply it to a running Rex server; never start one, never fail the switch.
      ${pkgs.util-linux}/bin/runuser -u ${user} -- env HOME=${home} \
        XDG_RUNTIME_DIR="/run/user/$(id -u ${user})" \
        ${self'.packages.rex-config}/bin/rex-config-reload || true
    '';
  };
}
