# The router flavor: an image that imports this module forwards IPv4 and IPv6 packets between the
# node's interfaces and accepts the kinds of nos.chalkos.dev. Each part is a file or directory
# below; sysctl.nix renders the Router's kernel settings and diagnostics.nix adds the router's
# diagnostics.
{
  chalkosLib,
  lib,
  pkgs,
  ...
}:
let
  # chalknos's programs, built from the image's own nixpkgs, so an image of another architecture
  # gets binaries of its own.
  chalknos = pkgs.callPackage ../../nix/packages/chalknos.nix { };
  # The outputs of the flavor, which the examples' tests compare with golden files.
  outputs = [ "router-sysctl" ];
in
{
  imports = [
    ./sysctl.nix
    ./diagnostics.nix
  ];

  _module.args.chalknos = chalknos;

  chalkos.flavor = "router";
  chalkos.forwarding.enable = true;
  chalkos.kinds = import ./kinds.nix { inherit lib; };

  # The examples' tests run as the node r1 and compare each output with the golden files of
  # tests/<example>/<output>, or with no file where that directory is missing, as git keeps no
  # empty one.
  chalkos.tests = lib.mapAttrs (
    name: t:
    let
      dir = ./tests + "/${lib.removePrefix "router-" name}";
    in
    t
    // {
      node = "r1";
      outputs = lib.genAttrs outputs (
        output:
        let
          golden = dir + "/${output}";
        in
        if builtins.pathExists golden then golden else pkgs.emptyDirectory
      );
    }
  ) (chalkosLib.exampleTests "router" ../../examples);
}
