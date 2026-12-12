# VRRP on router images whose chalkos.router.vrrp.enable is true, the default, and whose
# chalkos.router.bgp.enable is true as well: the FRR of the BGP feature runs vrrpd, the output frr
# renders each VRRP document's virtual router on its link, the output networkd a macvlan device per
# family of it with its virtual MAC address and its addresses, which vrrpd holds down on a backup,
# the firewall accepts VRRP on the link and takes the devices into the link's zone, and the kernel
# settings keep the link from answering ARP for the virtual addresses and a backup from routing
# through its devices. With DHCP, the output kea gates the DHCP servers of
# a VRF whose virtual router has dhcp on its master, and router-vrrp-roles has router-dhcp look
# again whenever vrrpd holds the devices down or lets them up.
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
  kinds = import ./kinds.nix { inherit chalkosLib lib routerTypes; };
in
{
  options.chalkos.router.vrrp.enable = lib.mkOption {
    type = lib.types.bool;
    default = true;
    description = "Whether the image's FRR runs vrrpd and the image accepts the kind VRRP. FRR runs VRRP, so this takes effect only where chalkos.router.bgp.enable is true too.";
  };

  config = lib.mkIf (config.chalkos.router.bgp.enable && config.chalkos.router.vrrp.enable) (
    lib.mkMerge [
      {
        chalkos.kinds = kinds;
        chalkos.router.frr.vrrp = true;
        # bgp-shutdown writes it before a reboot, which keeps it, and bgp-restore removes it once
        # the router routes again (hooks.nix).
        chalkos.router.frr.vrrpHold = "/var/lib/router/vrrp-hold";
        chalkos.outputs.frr.inputs = lib.attrNames kinds;
        chalkos.outputs.networkd.inputs = lib.attrNames kinds;
        chalkos.outputs.router-nftables.inputs = lib.attrNames kinds;
        chalkos.outputs.router-sysctl.inputs = lib.attrNames kinds;

        # frr.service's fill lowers the priority of each virtual router of the output frr's
        # vrrp-track.json one of whose tracked links or routes is down, and router-vrrp-track
        # reloads frr.service whenever a link or a tracked route changes. It reads the file when it starts, and restarts
        # when the output changes.
        chalkos.router.frr.vrrpTrack = "${config.chalkos.outputs.frr.dir}/vrrp-track.json";
        # The fill judges a route by its next hops' flags, which the kernel's dumps of zebra's
        # routes of nexthop objects carry only in this mode, the kernel's default.
        boot.kernel.sysctl."net.ipv4.nexthop_compat_mode" = 1;
        systemd.services.router-vrrp-track = {
          description = "Reload FRR whenever a link or a virtual router's tracked route changes";
          after = [ "frr.service" ];
          wantedBy = [ "multi-user.target" ];
          path = [ config.systemd.package ];
          serviceConfig = chalkosLib.sandbox.hardened // {
            ExecStart = "${lib.getExe chalkos-router} vrrp track ${config.chalkos.router.frr.vrrpTrack}";
            Restart = "on-failure";
            RestartSec = 5;
            RestrictAddressFamilies = [
              "AF_UNIX"
              "AF_NETLINK"
            ];
          };
        };
        # The tracker ends at once while nothing is tracked, so a delivery that brings tracking
        # starts it.
        chalkos.effects.router-vrrp-track = {
          outputs = [ "frr" ];
          restart = [ "router-vrrp-track.service" ];
          start = true;
          after = [ "frr" ];
        };

        # networkd brings a device up once udev initialized it, so a virtual router's device starts
        # held down: no router holds the virtual addresses, and no gated server runs, before vrrpd
        # made it master.
        services.udev.extraRules = ''
          ACTION=="add", SUBSYSTEM=="net", KERNEL=="vrrp[46]-*", RUN+="${lib.getExe pkgs.chalkos.iproute2-ip} link set %k protodown on"
        '';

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
      }
      (lib.mkIf config.chalkos.router.dhcp.enable {
        chalkos.outputs.kea.inputs = lib.attrNames kinds;
        # router-dhcp starts a gated server only while one of its gate's devices is up, as vrrpd
        # keeps a master's, and stops it otherwise; this unit has it look again on each change.
        systemd.services.router-vrrp-roles = {
          description = "Run the DHCP servers of the virtual routers with dhcp on their masters";
          after = [ "router-dhcp.service" ];
          wantedBy = [ "multi-user.target" ];
          path = [ config.systemd.package ];
          serviceConfig = chalkosLib.sandbox.hardened // {
            ExecStart = "${lib.getExe chalkos-router} vrrp watch ${config.chalkos.outputs.kea.dir} router-dhcp.service";
            Restart = "always";
            RestartSec = 5;
            RestrictAddressFamilies = [
              "AF_UNIX"
              "AF_NETLINK"
            ];
          };
        };
      })
    ]
  );
}
