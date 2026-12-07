# chalkos-router-frr, which frr.service runs to fill the peers' passwords into FRR's config and to
# apply a changed config without a restart: chalkos-router's Go module built for
# cmd/chalkos-router-frr alone, so an image that runs FRR without the router flavor carries no more
# of chalkos-router.
{ callPackage }:
(callPackage ./chalkos-router.nix { }).overrideAttrs (old: {
  pname = "chalkos-router-frr";
  subPackages = [ "cmd/chalkos-router-frr" ];
  meta = old.meta // {
    mainProgram = "chalkos-router-frr";
  };
})
