# DHCP on router images whose chalknos.dhcp.enable is true, the default: Kea's DHCPv4 and DHCPv6
# servers of the default VRF, kea-dhcp4.service and kea-dhcp6.service, from the configs the output
# kea renders, kea-dhcp4.json and kea-dhcp6.json. The renderer refuses a subnet of another VRF's
# links until the router runs a server per VRF. Kea refuses a config naming a link that does not
# exist, so the effect dhcp restarts the servers once networkd has made the links. A restart keeps
# the leases, which Kea keeps in /var/lib/kea.
#
# Kea routes no prefix its DHCPv6 server delegates: its run_script hook, chalknos-dhcp6-pd, records
# each in /var/lib/chalknos-dhcp6-pd/records as kea, and chalknos-dhcp6-routes, which a change
# there starts, routes each to the link-local address that asked for it. kea owns the records'
# directory but cannot write its parent, so it cannot put another directory in its place;
# chalknos-dhcp6-routes reads the records as root and removes none.
{
  chalknos,
  chalkosLib,
  config,
  lib,
  pkgs,
  routerTypes,
  ...
}:
let
  inherit (chalkosLib.sandbox) hardened;
  kinds = import ./kinds.nix { inherit chalkosLib lib routerTypes; };
  kea = pkgs.callPackage ../../../nix/packages/kea.nix { };
  dir = config.chalkos.outputs.kea.dir;
  # The records and their staging directory share a parent, which root owns so that kea cannot
  # put another directory in place of either, and which the DHCPv6 server's sandbox binds whole:
  # the hook writes each record in pdRecordsNew first and renames it into pdRecords, which must
  # stay on one mount, so that the path unit sees a record once it is whole.
  pdState = "/var/lib/chalknos-dhcp6-pd";
  pdRecords = "${pdState}/records";
  pdRecordsNew = "${pdRecords}.new";
  # Kea's run_script hook, which Kea runs with the hook point's name and the leases' variables
  # alone: chalknos, through a link whose name gives the command. A file per delegated prefix,
  # <link>_<prefix>_<length>, readable by every user, holds the link-local address that asked for
  # it and when its lease ends; release, decline or expiry removes it. Values reach a file name only
  # once they match the patterns of a link, an IPv6 address and a length; chalknos-dhcp6-routes
  # checks them again.
  pdHook = pkgs.runCommand "chalknos-dhcp6-pd" { meta.mainProgram = "chalknos-dhcp6-pd"; } ''
    mkdir -p $out/bin
    ln -s ${lib.getExe chalknos} $out/bin/chalknos-dhcp6-pd
  '';
  # The server of a family, dhcp4 or dhcp6: user kea, port 67 or 547, sockets in /run/kea and
  # leases in /var/lib/kea, which the servers share and which outlive them. DHCPv4 uses raw
  # sockets; DHCPv6 uses UDP and runs pdHook, which Kea runs only from KEA_HOOK_SCRIPTS_PATH. A
  # server that stops by itself, as when a link it serves goes away, starts again every 5 seconds.
  # Without a rendered config of its family, as in maintenance mode, it does not run.
  server =
    family:
    let
      v4 = family == "dhcp4";
      capabilities = [ "CAP_NET_BIND_SERVICE" ] ++ lib.optional v4 "CAP_NET_RAW";
    in
    {
      description = "Kea's DHCPv${lib.removePrefix "dhcp" family} server of the default VRF";
      after = [
        "chalkos-config.service"
        "chalknos-firewall.service"
        "systemd-networkd.service"
      ];
      wantedBy = [ "multi-user.target" ];
      unitConfig.ConditionPathExists = "${dir}/kea-${family}.json";
      serviceConfig = hardened // {
        ExecStart = "${kea}/bin/kea-${family} -c ${dir}/kea-${family}.json";
        Restart = "on-failure";
        RestartSec = 5;
        User = "kea";
        Group = "kea";
        AmbientCapabilities = capabilities;
        CapabilityBoundingSet = capabilities;
        # Kea logs to the journal and needs no lock of a log file.
        Environment = [
          "KEA_LOCKFILE_DIR=none"
        ]
        ++ lib.optional (!v4) "KEA_HOOK_SCRIPTS_PATH=${pdHook}/bin";
        RuntimeDirectory = "kea";
        RuntimeDirectoryMode = "0750";
        RuntimeDirectoryPreserve = true;
        StateDirectory = "kea";
        StateDirectoryMode = "0750";
        ReadWritePaths = lib.optional (!v4) "-${pdState}";
        UMask = "0027";
        RestrictAddressFamilies = [
          "AF_UNIX"
          "AF_NETLINK"
          "AF_INET"
          "AF_INET6"
        ]
        ++ lib.optional v4 "AF_PACKET";
      };
    };
in
{
  imports = [ ./diagnostics.nix ];

  options.chalknos.dhcp.enable = lib.mkOption {
    type = lib.types.bool;
    default = true;
    description = "Whether the image carries Kea's DHCP servers, which chalknos builds from source, and accepts the kinds ${lib.concatStringsSep ", " (lib.attrNames kinds)}.";
  };

  config = lib.mkIf config.chalknos.dhcp.enable {
    chalkos.kinds = kinds;

    # Pinned IDs, as FRR's (../../frr); 328 is free in NixOS's ids.nix.
    users.users.kea = {
      isSystemUser = true;
      uid = 328;
      group = "kea";
      description = "Kea DHCP servers";
    };
    users.groups.kea.gid = 328;

    chalkos.outputs.kea = {
      # The VRFs and the Networks tell each link's VRF, its addresses and its router
      # advertisements, and the NAT64s, on images with NAT64, the links no subnet may name and the
      # prefixes no delegated range may hold.
      inputs =
        lib.attrNames kinds
        ++ [
          "VRF"
          "Network"
        ]
        ++ lib.optional config.chalknos.nat64.enable "NAT64";
      render = "${lib.getExe chalknos} render kea ${lib.getExe pdHook}";
      # kea-dhcp4 -t and kea-dhcp6 -t refuse a config of links the check's network namespace
      # lacks, so it checks each config without them.
      check = "${lib.getExe chalknos} check kea ${kea}/bin/kea-dhcp4 ${kea}/bin/kea-dhcp6";
    };
    # The firewall opens the DHCPv6 server's port on an IPv6 subnet's links.
    chalkos.outputs.router-nftables.inputs = [ "DHCPSubnet" ];
    # A subnet added, changed or removed, and a link networkd creates anew: the servers restart
    # once networkd has made their links and the firewall opened their ports, and start when a
    # config of their family comes; one whose config went stays stopped.
    chalkos.effects.dhcp = {
      outputs = [
        "kea"
        "networkd"
      ];
      restart = [
        "kea-dhcp4.service"
        "kea-dhcp6.service"
      ];
      start = true;
      after = [
        "networkd"
        "router-nftables"
      ];
    };

    # The renderer's refusal of a subnet of another VRF's links.
    chalkos.tests.dhcp-vrf-refused = {
      config = ./tests/vrf.yaml;
      node = "r1";
      refusals = [
        {
          kind = "DHCPSubnet";
          name = "guests";
          path = "spec.interfaces";
          message = "its links are in VRF guest; the router's DHCP servers serve the default VRF's links alone until it runs a DHCP server per VRF";
        }
      ];
    };

    systemd.services = {
      kea-dhcp4 = server "dhcp4";
      kea-dhcp6 = server "dhcp6";
      # Runs at boot after kea-dhcp6, and whenever chalknos-dhcp6-pd records or removes a prefix.
      # Root with CAP_NET_ADMIN alone; it only reads the records, which every user may. The
      # kernel removes a route whose lease ended without a renewal. A run takes 30 seconds at
      # most; a burst of leases starts it as often as it comes, without systemd's start limit.
      chalknos-dhcp6-routes = {
        description = "Route the prefixes the router's DHCPv6 server delegates";
        after = [ "kea-dhcp6.service" ];
        unitConfig.StartLimitIntervalSec = 0;
        wantedBy = [ "multi-user.target" ];
        path = [ pkgs.chalkos.iproute2-ip ];
        serviceConfig = hardened // {
          Type = "oneshot";
          ExecStart = "${lib.getExe chalknos} dhcp6 routes ${dir}";
          CapabilityBoundingSet = [ "CAP_NET_ADMIN" ];
          RestrictAddressFamilies = [
            "AF_UNIX"
            "AF_NETLINK"
          ];
          TimeoutStartSec = "30s";
        };
      };
    };
    systemd.paths.chalknos-dhcp6-routes = {
      description = "Watch the prefixes the router's DHCPv6 server delegates";
      wantedBy = [ "multi-user.target" ];
      pathConfig = {
        PathChanged = pdRecords;
        # A burst of leases triggers it as often as it comes.
        TriggerLimitIntervalSec = 0;
      };
    };
    # The kernel drops the routes of a link that goes down, and nothing records a change when it
    # comes up again, so the routes are made again every minute as well.
    systemd.timers.chalknos-dhcp6-routes = {
      description = "Route the prefixes the router's DHCPv6 server delegates again";
      wantedBy = [ "timers.target" ];
      timerConfig = {
        OnBootSec = "1min";
        OnUnitActiveSec = "1min";
      };
    };
    # The records' directory exists before the server or the path unit looks at it.
    systemd.tmpfiles.rules = [
      "d /var/lib/kea 0750 kea kea - -"
      "d ${pdState} 0755 root root - -"
      "d ${pdRecords} 0755 kea kea - -"
      "d ${pdRecordsNew} 0700 kea kea - -"
    ];
  };
}
