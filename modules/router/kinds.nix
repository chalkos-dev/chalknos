# How a router forwards: the families it forwards, its reverse-path filter, its multipath hash and
# its connection table, which the output router-sysctl renders (sysctl.nix). The firewall reads
# the reverse-path filter once the flavor has one.
{ lib }:
let
  inherit (lib) mkOption types;
in
{
  Router = {
    group = "nos.chalkos.dev";
    version = "v1alpha1";
    description = "How the router forwards: the families it forwards, its reverse-path filter, how it spreads flows over equal-cost routes and its connection table.";
    spec = {
      forwarding = {
        ipv4 = mkOption {
          type = types.bool;
          default = true;
          description = "Whether the router forwards IPv4 packets between its interfaces.";
        };
        ipv6 = mkOption {
          type = types.bool;
          default = true;
          description = "Whether the router forwards IPv6 packets between its interfaces.";
        };
      };
      rpFilter = mkOption {
        type = types.enum [
          "off"
          "loose"
          "strict"
        ];
        default = "loose";
        description = "Reverse-path filter of the packets the router receives, in both families: `strict` drops a packet whose source the router would not route back out of the interface it came in on, `loose` one whose source it has no route to, and `off` drops none. DHCPv4 between ports 67 and 68 passes.";
      };
      ecmpHash = mkOption {
        type = types.enum [
          "l3"
          "l4"
        ];
        default = "l4";
        description = "What the router hashes to pick one of several equal-cost routes for a flow, in both families: the addresses (`l3`), or the addresses, the protocol and the ports (`l4`).";
      };
      conntrackMax = mkOption {
        type = types.nullOr types.ints.positive;
        default = null;
        description = "Connections the router tracks at most, `net.netfilter.nf_conntrack_max`; null keeps the kernel's default, which follows the memory.";
      };
    };
  };
}
