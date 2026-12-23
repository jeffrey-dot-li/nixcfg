{
  lib,
  buildGoModule,
  gitMinimal,
}: let
  managerSkill = ../../wrapper-manager/pi/skills/board-manager/SKILL.md;
in
  buildGoModule {
    pname = "workflow-tools";
    version = "0.2.0";
    src = ./board-tui;
    vendorHash = "sha256-RNbS40G+8rtwlSJgYLN1puTCytGfXdagQTEs6sIXwnM=";
    subPackages = [
      "."
      "cmd/board"
      "cmd/wt"
      "cmd/review"
    ];
    # Without git the tests of wt and review skip themselves.
    nativeCheckInputs = [gitMinimal];
    ldflags = [
      "-s"
      "-w"
      "-X main.boardManagerSkill=${managerSkill}"
    ];
    meta = {
      description = "Zero-Python Go workflow CLIs (board, board-tui, wt, review) for Rex + Pi + Nvim";
      platforms = lib.platforms.unix;
    };
  }
