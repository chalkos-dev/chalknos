# VRFs on router images: the output networkd renders the VRF documents beside networkd's own, with
# chalkos-router render networkd, which hands them to chalkos's networkd renderer: a VRF device's
# units and VRF= on its members' Networks. networkd creates a VRF on reload but neither changes an
# existing VRF's table nor removes a VRF whose unit went, so router-vrf removes those before
# networkd creates them anew with their members. networkd keeps a WireGuard device whose unit went
# too, with its keys and peers, so router-vrf removes those as well.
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
  # The directories networkd reads its .netdev units from, in its order, the output networkd's
  # among them.
  netdevDirs = [
    "/etc/systemd/network"
    config.chalkos.outputs.networkd.dir
    "/usr/local/lib/systemd/network"
    "/usr/lib/systemd/network"
  ];
  # Removes each kernel VRF no .netdev declares with its table, after flushing the unreachable
  # defaults networkd put in the table, and each WireGuard device no .netdev declares.
  # The VRF example with the strict reverse-path filter in its Router, in place of the default
  # loose one: the config of the test router-vrf-strict.
  vrfStrict =
    let
      vrf = builtins.readFile ../../../examples/vrf.yaml;
      management = "  management: {interfaces: [eth0]}\n";
    in
    assert lib.assertMsg (lib.length (lib.splitString management vrf) == 2)
      "the VRF example's Router gives its management interfaces once, on the line `management: {interfaces: [eth0]}`, after which the test router-vrf-strict sets its rpFilter";
    pkgs.writeText "vrf-strict.yaml" (
      lib.replaceStrings [ management ] [ "${management}  rpFilter: strict\n" ] vrf
    );
  prune = lib.escapeShellArgs (
    [
      (lib.getExe chalkos-router)
      "vrf"
      "prune"
    ]
    ++ netdevDirs
  );
in
{
  chalkos.kinds = kinds;

  # The output is networkd's, whose directory networkd reads; the router flavor renders it with
  # the VRF documents.
  chalkos.outputs.networkd = {
    inputs = lib.attrNames kinds;
    render = "${lib.getExe chalkos-router} render networkd ${config.system.build.chalkosNetworkdSchemas}";
  };
  # The firewall and FRR read the VRFs, and the firewall the links each holds.
  chalkos.outputs.router-nftables.inputs = [
    "VRF"
    "Network"
  ];
  chalkos.outputs.frr = lib.mkIf config.chalkos.router.bgp.enable { inputs = [ "VRF" ]; };
  chalkos.effects.vrf = chalkosLib.reloadOn { outputs = [ "networkd" ]; } [ "router-vrf.service" ];

  # Both effects fire on the networkd output. Order the cleanup before networkd reloads,
  # including when recovery requires restarting the failed cleanup unit.
  chalkos.effects.networkd.after = [ "vrf" ];

  # The VRF example under the strict reverse-path filter, whose ruleset accepts the neighbour
  # discovery of link-local sources on the VRFs' devices before the fib check.
  # A case of the VRF kind's schema or rules per document of tests/refusals.json; an import, as
  # the tests below set chalkos.tests by attribute.
  imports = [ { chalkos.tests = refusalTests "vrf" ./tests/refusals.json; } ];

  chalkos.tests.router-vrf-strict = {
    node = "r1";
    config = vrfStrict;
    outputs.router-nftables = ../tests/vrf-strict/router-nftables;
  };

  # The VRF kinds' rules, and the model's refusal of a VRF's interface no Network reaches.
  chalkos.tests.vrf-refused = {
    node = "r1";
    config = ./tests/refused.yaml;
    refusals = [
      {
        kind = "FirewallZone";
        message = "FirewallZone empty: a FirewallZone names an interface or a VRF; give it interfaces, vrfs or both";
      }
      {
        kind = "VRF";
        message = "VRF main uses table 253, 254 or 255, which the kernel keeps for the default VRF; give it another number";
      }
    ];
  };
  chalkos.tests.vrf-unmatched = {
    node = "r1";
    config = ./tests/unmatched.yaml;
    refusals = [
      {
        kind = "VRF";
        name = "tenant";
        path = "spec.interfaces[0]";
        message = "VRF tenant names the interface eth9, which no Network document's [Match] Name= matches without other [Match] keys; VRF= reaches a link through its Network document, so give it one";
      }
    ];
  };

  # The same ordering applies at boot.
  systemd.services.router-vrf = {
    description = "Remove the VRFs, WireGuard devices and virtual routers' devices the config no longer declares";
    after = [ "chalkos-config.service" ];
    before = [ "systemd-networkd.service" ];
    wantedBy = [ "multi-user.target" ];
    unitConfig.DefaultDependencies = false;
    path = [ pkgs.chalkos.iproute2-ip ];
    serviceConfig = chalkosLib.sandbox.hardened // {
      Type = "oneshot";
      RemainAfterExit = true;
      ExecStart = prune;
      ExecReload = prune;
      CapabilityBoundingSet = [ "CAP_NET_ADMIN" ];
      RestrictAddressFamilies = [
        "AF_NETLINK"
        "AF_UNIX"
      ];
    };
  };
}
