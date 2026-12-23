{
  lib,
  python3,
  buildGoModule,
  runCommand,
}: let
  board-tui = buildGoModule {
    pname = "board-tui";
    version = "0.1.0";
    src = ./board-tui;
    vendorHash = "sha256-RNbS40G+8rtwlSJgYLN1puTCytGfXdagQTEs6sIXwnM=";
  };
  managerSkill = ../../wrapper-manager/pi/skills/board-manager/SKILL.md;
in
  runCommand "workflow-tools" {
    meta = {
      description = "Self-owned workflow CLIs (review, wt, board, board-tui) for Rex + Pi + Nvim";
      platforms = lib.platforms.unix;
    };
  } ''
    mkdir -p $out/bin
    install -Dm755 ${./review.py} $out/bin/review
    install -Dm755 ${./wt.py} $out/bin/wt
    install -Dm755 ${./board.py} $out/bin/board
    install -Dm755 ${board-tui}/bin/board-tui $out/bin/board-tui
    substituteInPlace $out/bin/review $out/bin/wt $out/bin/board \
      --replace-fail "#!/usr/bin/env python3" "#!${python3}/bin/python3"
    substituteInPlace $out/bin/board \
      --replace-fail "@boardManagerSkill@" "${managerSkill}"
  ''
