# chalknos-frr, which frr.service runs to fill the peers' passwords into FRR's config and to apply
# a changed config without a restart: chalknos's Go module built for cmd/chalknos-frr alone, so an
# image that runs FRR without the router flavor carries no more of chalknos.
{ callPackage }:
(callPackage ./chalknos.nix { }).overrideAttrs (old: {
  pname = "chalknos-frr";
  subPackages = [ "cmd/chalknos-frr" ];
  meta = old.meta // {
    mainProgram = "chalknos-frr";
  };
})
