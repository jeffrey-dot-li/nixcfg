{pkgs, ...}: {
  wrappers.terraform = {
    basePackage = pkgs.terraform.overrideAttrs (prev: {
      version = "1.14.0";

      src = pkgs.fetchFromGitHub {
        owner = "hashicorp";
        repo = "terraform";
        rev = "v1.14.0";
        hash = "sha256-G9GyrwELOuzQqTMimC+z2GJUjq+c5YJDoE313JSsX5w=";
      };

      # Upstream nixpkgs' stty.patch targets terraform >=1.17 and drops the
      # speakeasy v0.1.0 go.sum entry still required by hashicorp/cli in 1.14.0.
      patches =
        builtins.filter
        (p: !(pkgs.lib.hasSuffix "stty.patch" (toString p)))
        (prev.patches or []);

      vendorHash = "sha256-n+AORvD3T6NHaN9Rlbj9kH2TOLhk9ExMgaQ24PPtvok=";
    });
  };
}
