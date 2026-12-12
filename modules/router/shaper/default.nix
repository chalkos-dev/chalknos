# Traffic shaping on images whose chalkos.router.shaper.enable is true, the default: a Shaper
# document puts CAKE on an uplink in both directions. The output networkd renders CAKE at the
# upload rate into the link's Network and an IFB device ifb-<name> with CAKE at the download rate;
# router-shaper redirects what arrives on the link to the device, which networkd cannot, and
# removes the redirects of links no longer shaped. The output router-shaper lists the links and
# devices, which the diagnostic shaper shows the queueing disciplines of.
{
  chalkos-router,
  chalkosLib,
  config,
  lib,
  refusalTests,
  routerTypes,
  ...
}:
let
  cfg = config.chalkos.router.shaper;
  kinds = import ./kinds.nix { inherit chalkosLib lib routerTypes; };
  file = "${config.chalkos.outputs.router-shaper.dir}/shaper.json";
in
{
  options.chalkos.router.shaper.enable = lib.mkOption {
    type = lib.types.bool;
    default = true;
    description = "Whether the image shapes uplinks with CAKE and accepts the kinds ${lib.concatStringsSep ", " (lib.attrNames kinds)}.";
  };

  config = lib.mkIf cfg.enable {
    chalkos.kinds = kinds;
    chalkos.outputs.networkd.inputs = lib.attrNames kinds;
    chalkos.outputs.router-shaper = {
      # The Networks and the VRFs' units decide the Network networkd picks for a shaped link.
      inputs = lib.attrNames kinds ++ [
        "Network"
        "VRF"
      ];
      render = "${lib.getExe chalkos-router} render router-shaper";
    };
    # router-shaper restarts before router-vrf removes a device no unit declares, as a redirect to a
    # deleted device drops every packet that arrives; it redirects to a new device once networkd
    # created it. A node without a Shaper ends router-shaper at once, so a delivery that brings one
    # starts it.
    chalkos.effects.router-shaper = {
      outputs = [ "router-shaper" ];
      restart = [ "router-shaper.service" ];
      start = true;
    };
    chalkos.effects.vrf.after = [ "router-shaper" ];
    systemd.services.router-shaper = {
      description = "Redirect what arrives on the shaped links to their IFB devices";
      after = [ "systemd-networkd.service" ];
      wantedBy = [ "multi-user.target" ];
      serviceConfig = chalkosLib.sandbox.hardened // {
        # Started once the first pass removed the redirects of links no longer shaped.
        Type = "notify";
        ExecStart = "${lib.getExe chalkos-router} shaper watch ${file}";
        CapabilityBoundingSet = [ "CAP_NET_ADMIN" ];
        RestrictAddressFamilies = [
          "AF_UNIX"
          "AF_NETLINK"
        ];
        Restart = "on-failure";
        RestartSec = 5;
      };
    };
    chalkos.diagnostics.shaper = {
      description = "The queueing disciplines of the shaped links and their IFB devices, CAKE on each, with the bytes and packets each sent, dropped and held back.";
      command = [
        (lib.getExe chalkos-router)
        "diag"
        "shaper"
        file
      ];
      role = "reader";
      timeout = "10s";
    };
    chalkos.tests = refusalTests "shaper" ./tests/refusals.json;
  };
}
