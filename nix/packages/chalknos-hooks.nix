# chalknos-hooks, the router flavor's hook program, which chalkd runs in a transient unit per call:
# chalknos's Go module built for cmd/chalknos-hooks alone.
{ callPackage }:
(callPackage ./chalknos.nix { }).overrideAttrs (old: {
  pname = "chalknos-hooks";
  subPackages = [ "cmd/chalknos-hooks" ];
  meta = old.meta // {
    mainProgram = "chalknos-hooks";
  };
})
