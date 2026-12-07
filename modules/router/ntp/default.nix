# The router's time server: the chronyd every chalkos node runs answers NTP from the clients of
# the TimeServer. The output chrony-server renders its allow lines, a rate limit and its local
# reference into a fragment that chrony's confdir reads when chronyd starts, so a change restarts
# chronyd. A node without a TimeServer has no fragment, and chrony answers no one.
#
# chrony binds one address per family, so it answers on every address of the default VRF; the
# firewall accepts NTP from allow to the addresses of listen alone, as for a Resolver.
{
  chalkos-router,
  chalkosLib,
  config,
  lib,
  routerTypes,
  ...
}:
let
  cfg = config.chalkos.router.ntp;
  kinds = import ./kinds.nix { inherit chalkosLib lib routerTypes; };
  chrony = config.services.chrony.package;
  dir = config.chalkos.outputs.chrony-server.dir;
in
{
  options.chalkos.router.ntp.enable = lib.mkOption {
    type = lib.types.bool;
    default = true;
    description = "Whether the image carries an NTP server, the node's chrony, and accepts the kinds ${lib.concatStringsSep ", " (lib.attrNames kinds)}.";
  };

  config = lib.mkIf cfg.enable {
    chalkos.kinds = kinds;

    services.chrony.extraConfig = ''
      confdir ${dir}
      # The diagnostic ntp-clients runs chronyc in a sandbox whose /run is read-only, where it
      # cannot bind the socket chronyd's own socket answers; chronyd answers the commands below on
      # 127.0.0.1 and ::1 as well, the default ones and clients and serverstats.
      opencommands activity manual rtcdata smoothing sourcename sources sourcestats tracking clients serverstats
    '';

    chalkos.outputs.chrony-server = {
      # The VRFs and the Networks tell whether a listen address is the default VRF's.
      inputs = lib.attrNames kinds ++ [
        "VRF"
        "Network"
      ];
      render = "${lib.getExe chalkos-router} render chrony-server";
      # chronyd -p parses the directives of the files in the confdir, but takes any subnet of
      # allow, so the check also refuses a line of a form the renderer does not write.
      check = chalkosLib.check.run [
        (lib.getExe chalkos-router)
        "check"
        "chrony-server"
        "${chrony}/bin/chronyd"
        "$OUT"
      ];
    };
    # The firewall opens the time server's port.
    chalkos.outputs.router-nftables.inputs = lib.attrNames kinds;
    # chronyd reads its config when it starts. A new port is open before chrony answers on it.
    chalkos.effects.chrony-server = {
      outputs = [ "chrony-server" ];
      restart = [ "chronyd.service" ];
      after = [ "router-nftables" ];
    };

    # The clients that chrony answered lately, and how many requests it served and dropped.
    chalkos.diagnostics.ntp-clients = {
      description = "The NTP clients the router's time server answered, as chronyc -n clients prints them, and its counts of requests, as chronyc serverstats prints them.";
      # chalkos-router runs chronyc -h 127.0.0.1,::1 -n clients, prints an empty line, and runs
      # chronyc serverstats, whose failure it takes.
      command = [
        (lib.getExe chalkos-router)
        "diag"
        "ntp-clients"
        "${chrony}/bin/chronyc"
      ];
      role = "reader";
      timeout = "10s";
    };

    # The TimeServer kind's rules, and the renderer's refusal of a listen address of a VRF.
    chalkos.tests.time-server-refused = {
      node = "r1";
      config = ./tests/refused.yaml;
      refusals = [
        {
          kind = "TimeServer";
          message = "TimeServer ntp listens on no address of a family its clients' ranges are of, so it would answer no one; give listen and allow a family in common";
        }
        {
          kind = "TimeServer";
          name = "ntp";
          path = "spec.listen";
          message = "the address fe80::1 is no unicast address the time server can listen on";
        }
      ];
    };
    chalkos.tests.time-server-vrf = {
      node = "r1";
      config = ./tests/vrf.yaml;
      refusals = [
        {
          kind = "TimeServer";
          name = "ntp";
          path = "spec.listen[0]";
          message = "the address 2001:db8:3::1 of listen belongs to links of Network 20-guest in VRF guest alone, so the time server of VRF default never receives its queries; listen on an address of the VRF's links";
        }
      ];
    };
  };
}
