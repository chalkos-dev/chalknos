# The router's firewall: the nftables table inet router, which the output router-nftables renders
# from the node's router documents, in place of NixOS's firewall. router-firewall loads it before
# the network comes up, and a fallback ruleset when the node has none rendered; the output's
# effect reloads it, in one transaction, when it changes.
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
  render = "${lib.getExe chalkos-router} render";
  nft = "${pkgs.nftables}/bin/nft";
  unshare = "${pkgs.util-linux}/bin/unshare";
  # chalkd's port, which modules/node/chalkd.nix opens in NixOS's firewall on other images.
  chalkdPort = "50000";
  ruleset = "${config.chalkos.outputs.router-nftables.dir}/ruleset.nft";
  # The ruleset of a node without a rendered one, as in maintenance mode or when its config did
  # not render: the protected rules and chalkd's port on every interface, and no forwarding.
  fallback = pkgs.runCommand "router-firewall-fallback.nft" { } ''
    mkdir out
    echo '{"node": {"name": ""}, "documents": {}}' | OUT=$PWD/out ${render} router-nftables-fallback ${chalkdPort}
    ${unshare} --map-root-user --net ${nft} --check --file out/ruleset.nft
    cp out/ruleset.nft $out
  '';
  # A rendered ruleset that nft refuses leaves the fallback in place and fails the unit.
  # chalkos-router runs nft from the unit's path.
  load = "${lib.getExe chalkos-router} firewall load ${ruleset} ${fallback}";
in
{
  config = {
    chalkos.kinds = kinds;

    # chalkos-firewall loads the one table the router filters with; NixOS's nftables service
    # would load nothing.
    networking.firewall.enable = false;
    networking.nftables.enable = lib.mkForce false;
    # What modules ask of NixOS's firewall reaches no rule, besides chalkd's port, which the
    # table accepts on the management interfaces.
    warnings =
      let
        fw = config.networking.firewall;
        ports =
          p:
          p.allowedTCPPorts != [ ]
          || p.allowedUDPPorts != [ ]
          || p.allowedTCPPortRanges != [ ]
          || p.allowedUDPPortRanges != [ ];
        ignored =
          lib.optional (lib.remove (lib.toInt chalkdPort) fw.allowedTCPPorts != [ ]) "allowedTCPPorts"
          ++ lib.optional (fw.allowedUDPPorts != [ ]) "allowedUDPPorts"
          ++ lib.optional (fw.allowedTCPPortRanges != [ ]) "allowedTCPPortRanges"
          ++ lib.optional (fw.allowedUDPPortRanges != [ ]) "allowedUDPPortRanges"
          ++ lib.optional (fw.extraInputRules != "") "extraInputRules"
          ++ lib.optional (fw.extraForwardRules != "") "extraForwardRules"
          ++ lib.optional (fw.trustedInterfaces != [ ]) "trustedInterfaces"
          ++ lib.mapAttrsToList (name: _: "interfaces.${name}") (lib.filterAttrs (_: ports) fw.interfaces);
      in
      lib.optional (ignored != [ ])
        "the router flavor filters with the table its router documents render and ignores ${
          lib.concatMapStringsSep ", " (o: "networking.firewall.${o}") ignored
        }; accept a port with a FirewallPolicy to local";
    # The modules of what the rulesets use: conntrack, fib, NAT, reject and log. The kernel would
    # load them on demand too; naming them makes the image's module check prove it holds them.
    boot.kernelModules = [
      "nf_tables"
      "nft_chain_nat"
      "nft_ct"
      "nft_fib_inet"
      "nft_fib_ipv4"
      "nft_fib_ipv6"
      "nft_log"
      "nft_masq"
      "nft_nat"
      "nft_reject_inet"
    ];

    chalkos.outputs.router-nftables = {
      # The Router and the firewall's kinds. The features that open ports of their own add their
      # kinds as they come.
      inputs = [ "Router" ] ++ lib.attrNames kinds;
      render = "${render} router-nftables ${chalkdPort}";
      # nft checks a ruleset with the kernel, which takes CAP_NET_ADMIN; the check has it in a
      # user and network namespace of its own.
      check = chalkosLib.check.run [
        unshare
        "--map-root-user"
        "--net"
        nft
        "--check"
        "--file"
        "$OUT/ruleset.nft"
      ];
    };
    chalkos.effects.router-nftables = {
      outputs = [ "router-nftables" ];
      reload = [ "router-firewall.service" ];
    };

    # Ordered as NixOS's nftables service, and after chalkos-config, which renders the ruleset.
    systemd.services.router-firewall = {
      description = "Load the router's firewall";
      after = [
        "sysinit.target"
        "chalkos-config.service"
      ];
      before = [
        "network-pre.target"
        "shutdown.target"
      ];
      conflicts = [ "shutdown.target" ];
      wants = [
        "network-pre.target"
        "sysinit.target"
      ];
      wantedBy = [ "multi-user.target" ];
      path = [ pkgs.nftables ];
      # nft loads the table through netlink, which takes CAP_NET_ADMIN; the unit writes nothing.
      serviceConfig = chalkosLib.sandbox.hardened // {
        CapabilityBoundingSet = [ "CAP_NET_ADMIN" ];
        RestrictAddressFamilies = [
          "AF_UNIX"
          "AF_NETLINK"
        ];
        Type = "oneshot";
        RemainAfterExit = true;
        ExecStart = load;
        # A ruleset nft refuses leaves the loaded one in place.
        ExecReload = "${nft} -f ${ruleset}";
      };
    };

    # The rules of the firewall's kinds and of the Router's management interfaces, and a case of the
    # kinds' rules per document of tests/refusals.json.
    chalkos.tests = refusalTests "firewall" ./tests/refusals.json // {
      firewall-management-kept = {
        before = ./tests/managed.yaml;
        config = ./tests/managed.yaml;
        node = "r1";
      };
      firewall-management-lost = {
        before = ./tests/managed.yaml;
        config = ./tests/unmanaged.yaml;
        node = "r1";
        refusals = [
          {
            kind = "Router";
            name = "router";
            path = "spec.management.interfaces";
            message = "the config leaves the management interfaces lan0 without a Network document that matches them, so the router would no longer configure them; keep a Network that matches each, or change spec.management.interfaces in the same delivery";
          }
        ];
      };
      firewall-local-zone = {
        config = ./tests/local-zone.yaml;
        node = "r1";
        refusals = [
          {
            message = "FirewallZone \"local\": - at '/metadata/name': the name \"local\" is reserved: fields that reference a FirewallZone use it for something other than a document";
          }
        ];
      };
      firewall-refused = {
        config = ./tests/refused.yaml;
        node = "r1";
        refusals = [
          {
            kind = "FirewallPolicy";
            message = "FirewallPolicy local-wan comes from local, the router itself, whose own connections the firewall accepts; a policy comes from a FirewallZone";
          }
          {
            kind = "NATRule";
            message = "NATRule masquerade: a masquerade or snat rule names out alone, a dnat rule in alone";
          }
        ];
      };
    };
  };
}
