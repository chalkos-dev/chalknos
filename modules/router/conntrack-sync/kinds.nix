# The synchronisation of the router's connection tracking with another router's on images whose
# chalkos.router.conntrackSync.enable is true: conntrackd, from the config the output conntrackd
# renders (default.nix).
{
  chalkosLib,
  lib,
  routerTypes,
}:
let
  inherit (lib) mkOption;
  inherit (routerTypes)
    address
    group
    interfaceName
    unicast
    ;
in
{
  ConntrackSync = group // {
    description = "The synchronisation of the router's connection tracking with another router's over a link of their own: each router sends the other the connections it tracks and writes those the other sends into its own table, so a connection that moves to the other router, as at a failover of a virtual router or a route, finds its state there.";
    spec = {
      interface = mkOption {
        type = interfaceName;
        example = "sync0";
        description = "Link to the other router, by name, in the default VRF, which carries the synchronisation alone, as conntrackd's manual wants; a Network document gives it an address in the other router's network.";
      };
      peer = chalkosLib.mkOption {
        type = address;
        example = "192.0.2.254";
        description = "The other router's address on the link.";
        rules = [
          {
            description = "The other router's address is a unicast address.";
            rule = unicast "self";
            messageExpression = ''"the address " + self + " is no unicast address of another router"'';
          }
        ];
      };
    };
  };
}
