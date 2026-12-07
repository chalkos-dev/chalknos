# DHCP relays on router images whose chalkos.router.dhcpRelay.enable is true, the default: dnsmasq
# in relay-only mode, from the configs the output dhcp-relay renders: dnsmasq-relay.conf for the
# default VRF (dnsmasq-relay.service), dnsmasq-relay-<vrf>.conf for a VRF
# (dnsmasq-relay@<vrf>.service, ../per-vrf.nix). router-dhcp-relays starts, restarts and stops them,
# as dnsmasq reads its relays at start alone. A relay keeps no state and finds its links' addresses
# as requests come, so it starts before its links exist.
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
  inherit (chalkosLib.sandbox) hardened;
  kinds = import ./kinds.nix { inherit chalkosLib lib routerTypes; };
  perVRF = import ../per-vrf.nix {
    inherit
      chalkos-router
      chalkosLib
      config
      lib
      ;
  };
  inherit (pkgs) dnsmasq;
  dir = config.chalkos.outputs.dhcp-relay.dir;
  # A relay's sandbox: the user dnsmasq, which dnsmasq stays as, with the capabilities it demands
  # of a relay: port 67 and 547, the ICMPv6 socket of DHCPv6 and the ARP entries of DHCPv4 clients
  # without an address. It writes no lease file and no pid file. conf is the config's stem:
  # dnsmasq-relay for the default VRF's relay, dnsmasq-relay-%I for a VRF's.
  serviceConfig =
    conf:
    hardened
    // {
      ExecStart = "${dnsmasq}/bin/dnsmasq --keep-in-foreground --log-facility=- --pid-file= --conf-file=${dir}/${conf}.conf";
      Restart = "on-failure";
      RestartSec = 5;
      User = "dnsmasq";
      Group = "dnsmasq";
      AmbientCapabilities = [
        "CAP_NET_BIND_SERVICE"
        "CAP_NET_RAW"
        "CAP_NET_ADMIN"
      ];
      CapabilityBoundingSet = [
        "CAP_NET_BIND_SERVICE"
        "CAP_NET_RAW"
        "CAP_NET_ADMIN"
      ];
      RuntimeDirectory = "dnsmasq-relay";
      RuntimeDirectoryPreserve = true;
      RestrictAddressFamilies = [
        "AF_UNIX"
        "AF_NETLINK"
        "AF_INET"
        "AF_INET6"
      ];
    };
  after = [
    "chalkos-config.service"
    "router-firewall.service"
    "systemd-networkd.service"
  ];
in
{
  options.chalkos.router.dhcpRelay.enable = lib.mkOption {
    type = lib.types.bool;
    default = true;
    description = "Whether the image carries dnsmasq, which relays DHCP requests, and accepts the kinds ${lib.concatStringsSep ", " (lib.attrNames kinds)}.";
  };

  config = lib.mkIf config.chalkos.router.dhcpRelay.enable {
    chalkos.kinds = kinds;

    # Pinned IDs, as FRR's (../../frr); 332 is free in NixOS's ids.nix.
    users.users.dnsmasq = {
      isSystemUser = true;
      uid = 332;
      group = "dnsmasq";
      description = "dnsmasq DHCP relays";
    };
    users.groups.dnsmasq.gid = 332;

    chalkos.outputs.dhcp-relay = {
      # The VRFs and the Networks tell each link's VRF and its addresses, the DHCPSubnets, on
      # images with DHCP, the VRFs whose families Kea serves, and the NAT64s, on images with
      # NAT64, the links no relay may name.
      inputs =
        lib.attrNames kinds
        ++ [
          "VRF"
          "Network"
        ]
        ++ lib.optional config.chalkos.router.dhcp.enable "DHCPSubnet"
        ++ lib.optional config.chalkos.router.nat64.enable "NAT64";
      render = "${lib.getExe chalkos-router} render dhcp-relay";
      check = chalkosLib.check.each "*.conf" [
        "${dnsmasq}/bin/dnsmasq"
        "--test"
        "--conf-file=$FILE"
      ];
    };
    # The firewall opens each relay's ports.
    chalkos.outputs.router-nftables.inputs = lib.attrNames kinds;
    # A relay added, changed or removed, and a VRF networkd creates anew.
    chalkos.effects.dhcp-relay = {
      outputs = [
        "dhcp-relay"
        "networkd"
      ];
      reload = [ "router-dhcp-relays.service" ];
      after = [
        "networkd"
        "router-nftables"
      ];
    };

    # A case of the DHCPRelay rules per document of tests/refusals.json.
    chalkos.tests = refusalTests "dhcp-relay" ./tests/refusals.json;

    systemd.services = {
      dnsmasq-relay = {
        description = "dnsmasq's DHCP relay of the default VRF";
        inherit after;
        unitConfig.ConditionPathExists = "${dir}/dnsmasq-relay.conf";
        serviceConfig = serviceConfig "dnsmasq-relay";
      };
      "dnsmasq-relay@" = perVRF.vrfService {
        name = "dnsmasq-relay";
        description = "dnsmasq's DHCP relay of the VRF %I";
        inherit after;
        conf = "${dir}/dnsmasq-relay-%I.conf";
        serviceConfig = serviceConfig "dnsmasq-relay-%I";
      };
      router-dhcp-relays = perVRF.reconciler {
        service = "relay";
        inherit dir;
        description = "Run the router's DHCP relays";
      };
    };
  };
}
