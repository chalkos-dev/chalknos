# tc alone, from iproute2, which router-shaper and the diagnostic shaper run: CAKE, the ingress
# queueing discipline and the matchall filter that redirects to an IFB device. As chalkos's
# iproute2-ip, it leaves iproute2's other tools and arpd's Berkeley DB out of the image.
{ lib, iproute2 }:
iproute2.overrideAttrs (old: {
  pname = "iproute2-tc";
  buildInputs = lib.filter (p: lib.getName p != "db") old.buildInputs;
  postInstall = old.postInstall + ''
    find $out/sbin -mindepth 1 ! -name tc -delete
    rm -r $out/share/bash-completion
  '';
  meta = old.meta // {
    mainProgram = "tc";
  };
})
