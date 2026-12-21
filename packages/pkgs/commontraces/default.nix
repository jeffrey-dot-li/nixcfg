{
  lib,
  stdenvNoCC,
  fetchurl,
  makeWrapper,
  python3,
  uv,
}:
stdenvNoCC.mkDerivation (finalAttrs: {
  pname = "commontraces";
  version = "0.4.7";

  # One standard-library Python file. Keep the revision in sync with the skill
  # fetched by packages/wrapper-manager/pi/default.nix.
  src = fetchurl {
    url = "https://raw.githubusercontent.com/MonliH/commontraces/d8ea94a5847146c818b7f94368c9d64060bb722f/cli/commontraces.py";
    hash = "sha256-PjTcp/z0Sh4uCSO4KVmMwdPHwUl+ccxfTNT7YhDUKxg=";
  };

  dontUnpack = true;
  nativeBuildInputs = [makeWrapper];

  installPhase = ''
    runHook preInstall
    install -Dm644 "$src" "$out/lib/commontraces/commontraces.py"
    # `model install` uses uv when present; otherwise it needs a Python with
    # pip. Put both on the wrapper's PATH so the CLI's own cache/venv setup
    # works regardless of the surrounding shell.
    makeWrapper ${python3}/bin/python3 "$out/bin/commontraces" \
      --add-flags "$out/lib/commontraces/commontraces.py" \
      --prefix PATH : ${lib.makeBinPath [uv python3]}
    runHook postInstall
  '';

  # A store copy is read-only, so the CLI's self-update declines to run. Update
  # the pinned revision instead.
  doInstallCheck = true;
  installCheckPhase = ''
    runHook preInstallCheck
    test "$($out/bin/commontraces --version)" = "commontraces ${finalAttrs.version}"
    runHook postInstallCheck
  '';

  meta = {
    description = "Clean coding-agent sessions on your machine and share them on commontraces.org";
    homepage = "https://commontraces.org";
    license = lib.licenses.mit;
    mainProgram = "commontraces";
    platforms = lib.platforms.unix;
  };
})
