# VRRP on router images whose chalkos.router.vrrp.enable is true, the default, and whose
# chalkos.router.bgp.enable is true as well: the FRR of the BGP feature runs vrrpd, the output frr
# renders each VRRP document's virtual router on its link, the output networkd a macvlan device per
# family of it with its virtual MAC address and its addresses, which vrrpd holds down on a backup,
# the firewall accepts VRRP on the link and takes the devices into the link's zone, and the kernel
# settings keep the link from answering ARP for the virtual addresses and a backup from routing
# through its devices.
{
  chalkosLib,
  config,
  lib,
  refusalTests,
  routerTypes,
  ...
}:
let
  kinds = import ./kinds.nix { inherit chalkosLib lib routerTypes; };
in
{
  options.chalkos.router.vrrp.enable = lib.mkOption {
    type = lib.types.bool;
    default = true;
    description = "Whether the image's FRR runs vrrpd and the image accepts the kind VRRP. FRR runs VRRP, so this takes effect only where chalkos.router.bgp.enable is true too.";
  };

  config = lib.mkIf (config.chalkos.router.bgp.enable && config.chalkos.router.vrrp.enable) {
    chalkos.kinds = kinds;
    chalkos.router.frr.vrrp = true;
    # bgp-shutdown writes it before a reboot, which keeps it, and bgp-restore removes it once the
    # router routes again (hooks.nix).
    chalkos.router.frr.vrrpHold = "/var/lib/router/vrrp-hold";
    chalkos.outputs.frr.inputs = lib.attrNames kinds;
    chalkos.outputs.networkd.inputs = lib.attrNames kinds;
    chalkos.outputs.router-nftables.inputs = lib.attrNames kinds;
    chalkos.outputs.router-sysctl.inputs = lib.attrNames kinds;

    # The rules of the kind, refusals of the renderers, and a case of the kind's schema or rules
    # per document of tests/refusals.json.
    chalkos.tests = refusalTests "vrrp" ./tests/refusals.json // {
      vrrp-kept = {
        before = ./tests/base.yaml;
        config = ./tests/base.yaml;
        node = "r1";
      };
      vrrp-interface-changed = {
        before = ./tests/base.yaml;
        config = ./tests/interface-changed.yaml;
        node = "r1";
        refusals = [
          {
            kind = "VRRP";
            message = "the virtual router 1 stays on lan0, as networkd moves its devices to no other link; to move it, deliver the config without it and then with the new interface";
          }
        ];
      };
    };
  };
}
