{
  lib,
  python3,
  runCommand,
}:
runCommand "workflow-tools" {
  meta = {
    description = "Self-owned workflow CLIs (review, wt, board) for Rex + Pi + Nvim";
    platforms = lib.platforms.unix;
  };
} ''
  mkdir -p $out/bin
  install -Dm755 ${./review.py} $out/bin/review
  install -Dm755 ${./wt.py} $out/bin/wt
  install -Dm755 ${./board.py} $out/bin/board
  substituteInPlace $out/bin/review $out/bin/wt $out/bin/board \
    --replace-fail "#!/usr/bin/env python3" "#!${python3}/bin/python3"
''
