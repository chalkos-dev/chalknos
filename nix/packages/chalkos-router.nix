# chalkos-router's programs, built with the Go toolchain of the pinned chalkos, which names the Go
# release of chalkos's go.mod: `chalkos-router`, which renders the outputs. Its Go tests run in the
# check go-test, which builds the same source.
{
  lib,
  buildGoModule,
  chalkos,
}:
(buildGoModule.override { inherit (chalkos) go; }) {
  pname = "chalkos-router";
  version = import ../../version.nix;
  src = lib.fileset.toSource {
    root = ../..;
    fileset = lib.fileset.unions [
      ../../go.mod
      ../../go.sum
      ../../cmd
      ../../pkg
      # The golden files of the image tests, which the renderers' tests compare with.
      ../../modules/router/tests
      # The end-to-end tests, which nix/e2e.nix builds from the same source and vendored modules.
      ../../test/e2e
    ];
  };
  vendorHash = "sha256-o1dt33GF29cTfdw9BTcJxU6k0IRLa8SUzRa9tmGTYCk=";
  subPackages = [ "cmd/chalkos-router" ];
  doCheck = false;
  env.CGO_ENABLED = 0;
  ldflags = [ "-s" ];
  meta.mainProgram = "chalkos-router";
}
