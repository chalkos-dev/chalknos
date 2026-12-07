# chalkos-router-hooks, the router flavor's hook program, which chalkd runs in a transient unit per
# call: chalkos-router's Go module built for cmd/chalkos-router-hooks alone.
{ callPackage }:
(callPackage ./chalkos-router.nix { }).overrideAttrs (old: {
  pname = "chalkos-router-hooks";
  subPackages = [ "cmd/chalkos-router-hooks" ];
  meta = old.meta // {
    mainProgram = "chalkos-router-hooks";
  };
})
