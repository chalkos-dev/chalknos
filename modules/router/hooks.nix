# The router's hooks and its part of the orchestration descriptor: the facts the orchestration
# reads, the router's section of chalkctl status and the console, its routes as the operation
# chalkctl router routes, and whether its BGP sessions are up. chalknos-hooks reads FRR through
# vtysh, as a member of frrvty, the group of FRR's sockets, and the kernel through netlink.
{
  chalkosLib,
  config,
  lib,
  pkgs,
  ...
}:
let
  chalknos-hooks = pkgs.callPackage ../../nix/packages/chalknos-hooks.nix { };
  frr = config.chalknos.frr.enable;
  program = [
    (lib.getExe chalknos-hooks)
  ]
  ++ lib.optionals frr [
    "-vtysh"
    "${config.chalknos.frr.package}/bin/vtysh"
  ];
  # Netlink for the kernel's routes, and FRR's sockets on an image that runs FRR.
  sandbox =
    chalkosLib.sandbox.hardened
    // {
      RestrictAddressFamilies = [
        "AF_UNIX"
        "AF_NETLINK"
      ];
    }
    // lib.optionalAttrs frr { SupplementaryGroups = [ "frrvty" ]; };
  reader = chalkosLib.hook {
    inherit program sandbox;
    role = "reader";
  };
in
{
  chalkos.hooks = {
    facts = reader;
    status = reader;
    routes = reader;
    routing = reader;
  };

  chalkos.orchestration = {
    status.hook = config.chalkos.hooks.status;
    commands.names = [ "router" ];
    # chalkctl router routes --node r1: the kernel's routes of the main table, then the paths BGP
    # selected, each a table.
    operations.routes = chalkosLib.operation {
      help = "List a router's routes: the kernel's and the paths BGP selected";
      args = {
        node = lib.mkOption {
          type = lib.types.str;
          description = "The router, by its name.";
        };
        prefix = lib.mkOption {
          type = lib.types.str;
          default = "";
          description = "Only the routes within this address range, such as 2001:db8::/32.";
        };
        protocol = lib.mkOption {
          type = lib.types.str;
          default = "";
          description = "Only the kernel's routes of this protocol, such as kernel, static, ra, dhcp or bgp.";
        };
        table = lib.mkOption {
          type = lib.types.str;
          default = "";
          description = "The kernel's routing table: main, local, default, all or a number; empty for main.";
        };
      };
      steps =
        map
          (
            source:
            config.chalkos.hooks.routes.on (chalkosLib.on.anyOf (chalkosLib.cel "node.name == args.node")) {
              name = source;
              args = {
                inherit source;
                prefix = chalkosLib.cel "args.prefix";
                protocol = chalkosLib.cel "args.protocol";
                table = chalkosLib.cel "args.table";
              };
              output = {
                name = source;
                type = "table";
              };
            }
          )
          [
            "kernel"
            "bgp"
          ];
    };
  };
}
