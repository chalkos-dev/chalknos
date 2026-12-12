# Traffic shaping on images whose chalkos.router.shaper.enable is true, the default: a Shaper
# document puts CAKE on an uplink in both directions. router-shaper runs tc on the links the output
# router-shaper lists: it creates each link's IFB device ifb-<name>, puts CAKE at the upload rate
# on the link and at the download rate on the device, and redirects what arrives on the link to
# the device; it undoes that for the links it shaped before and shapes no longer, which
# /run/router-shaper/applied.json records. The diagnostic shaper prints tc -s qdisc show.
{
  chalkos-router,
  chalkosLib,
  config,
  lib,
  pkgs,
  refusalTests,
  routerTypes,
  ...
}:
let
  cfg = config.chalkos.router.shaper;
  kinds = import ./kinds.nix { inherit chalkosLib lib routerTypes; };
  tc = pkgs.callPackage ../../../nix/packages/iproute2-tc.nix { };
in
{
  options.chalkos.router.shaper.enable = lib.mkOption {
    type = lib.types.bool;
    default = true;
    description = "Whether the image shapes uplinks with CAKE, with tc, and accepts the kinds ${lib.concatStringsSep ", " (lib.attrNames kinds)}.";
  };

  config = lib.mkIf cfg.enable {
    chalkos.kinds = kinds;
    chalkos.outputs.router-shaper = {
      # The Networks and the VRFs' units decide the Network networkd picks for a shaped link.
      inputs = lib.attrNames kinds ++ [
        "Network"
        "VRF"
      ];
      render = "${lib.getExe chalkos-router} render router-shaper";
    };
    # The links exist once networkd configured them. A node without a Shaper runs router-shaper
    # too, so it undoes what a delivery takes away.
    chalkos.effects.router-shaper = {
      outputs = [ "router-shaper" ];
      restart = [ "router-shaper.service" ];
      start = true;
      after = [ "networkd" ];
    };
    systemd.services.router-shaper = {
      description = "Shape the uplinks with CAKE both ways";
      after = [ "systemd-networkd.service" ];
      wantedBy = [ "multi-user.target" ];
      path = [
        pkgs.chalkos.iproute2-ip
        tc
      ];
      serviceConfig = chalkosLib.sandbox.hardened // {
        Type = "oneshot";
        RemainAfterExit = true;
        ExecStart = "${lib.getExe chalkos-router} shaper apply ${config.chalkos.outputs.router-shaper.dir}/shaper.json /run/router-shaper/applied.json";
        RuntimeDirectory = "router-shaper";
        RuntimeDirectoryPreserve = true;
        CapabilityBoundingSet = [ "CAP_NET_ADMIN" ];
        RestrictAddressFamilies = [
          "AF_UNIX"
          "AF_NETLINK"
        ];
      };
    };
    chalkos.diagnostics.shaper = {
      description = "The queueing disciplines of every link, as tc -s qdisc show prints them: CAKE on the shaped links and their IFB devices, with its tins, rates, delays, drops and marks.";
      command = [
        (lib.getExe tc)
        "-s"
        "qdisc"
        "show"
      ];
      role = "reader";
      timeout = "10s";
    };
    chalkos.tests = refusalTests "shaper" ./tests/refusals.json;
  };
}
