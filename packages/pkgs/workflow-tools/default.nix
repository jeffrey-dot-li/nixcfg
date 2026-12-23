{
  lib,
  buildGoModule,
  gitMinimal,
}: let
  librarianSkill = ../../wrapper-manager/pi/skills/librarian/SKILL.md;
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
      "cmd/library"
      "cmd/beside"
    ];
    # Without git the tests of wt and review skip themselves.
    nativeCheckInputs = [gitMinimal];
    ldflags = [
      "-s"
      "-w"
      "-X main.librarianSkill=${librarianSkill}"
    ];
    meta = {
      description = "Zero-Python Go workflow CLIs (board, board-tui, wt, review) for Rex + Pi + Nvim";
      platforms = lib.platforms.unix;
    };
  }
