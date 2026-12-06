# The end-to-end checks, which boot the router image in chalklab VMs with chalkos.lib.e2eCheck: a
# check per test, built from the test program of test/e2e. They need KVM, so they are no flake
# checks: CI builds them as the labels of a pull request name them, and
# nix build .#e2e.router-pair runs one by hand.
{
  pkgs,
  chalkos,
  chalknos,
  images,
}:
let
  # The test program of test/e2e, from chalknos's source and vendored modules.
  program = chalknos.overrideAttrs {
    pname = "chalknos-e2e";
    buildPhase = ''
      runHook preBuild
      go test -c -o chalknos-e2e ./test/e2e
      runHook postBuild
    '';
    installPhase = ''
      runHook preInstall
      install -Dm755 chalknos-e2e $out/bin/chalknos-e2e
      runHook postInstall
    '';
    meta.mainProgram = "chalknos-e2e";
  };
  e2e =
    name: run:
    chalkos.lib.e2eCheck {
      inherit pkgs program run;
      name = "chalknos-e2e-${name}";
      images.CHALKNOS_ROUTER_IMAGE_DIR = images.router-kvm;
      secrets = ../test/fixtures/secrets/secrets.json;
      fixtures = ../test/fixtures/lab;
    };
in
{
  # Two routers: forwarding through the zone firewall and a trial that rolls back.
  router-pair = e2e "router-pair" "^TestRouterPair$";
}
