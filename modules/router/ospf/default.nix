# OSPF on router images whose chalkos.router.bgp.enable is true: the FRR of the BGP feature runs
# ospfd and ospf6d, the output frr renders the OSPF documents beside the BGP ones, and the firewall
# accepts OSPF, and BFD with bfd, on their interfaces that are not passive.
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
  config = lib.mkIf config.chalkos.router.bgp.enable {
    chalkos.kinds = kinds;
    chalkos.router.frr.ospf = true;
    chalkos.outputs.frr.inputs = lib.attrNames kinds;
    chalkos.outputs.router-nftables.inputs = [ "OSPF" ];
    # chalkd loads the values the interfaces' authentication fields name as frr.service's
    # credentials.
    systemd.services.frr.chalkos.kinds = [ "OSPF" ];

    # The rules of the kind, refusals of the output frr's renderer, and a case of the kind's schema
    # or rules per document of tests/refusals.json.
    chalkos.tests = refusalTests "ospf" ./tests/refusals.json // {
      ospf-kept = {
        before = ./tests/base.yaml;
        config = ./tests/base.yaml;
        node = "r1";
      };
      ospf-router-id-changed = {
        before = ./tests/base.yaml;
        config = ./tests/router-id-changed.yaml;
        node = "r1";
        refusals = [
          {
            kind = "OSPF";
            message = "the router ID of the VRF default stays 192.0.2.1; to change it, deliver the config without the VRF's OSPF document, which ends its adjacencies, and then with the new router ID";
          }
        ];
      };
      ospf-refused = {
        config = ./tests/refused.yaml;
        node = "r1";
        refusals = [
          {
            kind = "OSPF";
            name = "ospf";
            path = "spec.interfaces[1].name";
            message = "interface tenant0 is in the VRF tenant, not in the instance's VRF default";
          }
        ];
      };
    };
  };
}
