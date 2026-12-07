# The units of the router's per-VRF services, which any feature with a service of one instance per
# VRF builds its units from: the resolver's Unbound now, and later Kea's DHCP servers and the DHCP
# relays. A feature imports this file with { chalkos-router, config, lib, chalkosLib }.
{
  chalkos-router,
  chalkosLib,
  config,
  lib,
}:
{
  # The template unit <name>@ of a per-VRF service, whose sockets systemd binds to the device of the
  # VRF %I, as ip vrf exec would. systemd starts a unit whose interface it cannot find without
  # binding its sockets, so recordDevice fails it instead; without its rendered config conf, as in
  # maintenance mode, it does not start. A device that goes and comes back stops nothing: the
  # reconciler restarts the unit once the device is back. systemd may see the old device go only
  # after that, and BindsTo= would then stop the restarted unit, hence Requires=. Its ExecStartPre=,
  # chalkos-router vrf record-device, keeps the index of the VRF's device in
  # $RUNTIME_DIRECTORY/<name>-<vrf>.ifindex, where chalkos-router services reads it, and fails while
  # the VRF has no device, so that the instance does not start with its sockets bound to none.
  vrfService =
    {
      name,
      description,
      after,
      conf,
      serviceConfig,
    }:
    {
      inherit description;
      after = [ "sys-subsystem-net-devices-%i.device" ] ++ after;
      unitConfig = {
        Requires = "sys-subsystem-net-devices-%i.device";
        ConditionPathExists = conf;
      };
      serviceConfig = serviceConfig // {
        ExecStartPre = "${lib.getExe chalkos-router} vrf record-device ${name} %I";
        BindNetworkInterface = "%I";
      };
    };

  # The unit that runs `chalkos-router services <service> <dir>`, after router-vrf and networkd,
  # which remove and create the VRFs: it stops the service's units without a rendered config in dir,
  # the output's directory, starts those of the rendered configs that do not run, once their VRF's
  # device exists, and reloads the others; `stop` stops all. A VRF that router-vrf removed and
  # networkd created anew has a new ifindex, or no device yet, so its unit restarts on the new
  # device. systemctl reaches systemd over its socket, for which root needs no capability; groups
  # lets it read the records of vrf record-device. The service is one of pkg/services.Registry.
  reconciler =
    {
      service,
      dir,
      description,
      after ? [ ],
      groups ? [ ],
    }:
    let
      reconcile = "${lib.getExe chalkos-router} services ${service} ${dir}";
    in
    {
      inherit description;
      after = [
        "chalkos-config.service"
        "router-vrf.service"
        "systemd-networkd.service"
        "router-firewall.service"
      ]
      ++ after;
      wantedBy = [ "multi-user.target" ];
      path = [ config.systemd.package ];
      serviceConfig =
        chalkosLib.sandbox.hardened
        // {
          Type = "oneshot";
          RemainAfterExit = true;
          ExecStart = reconcile;
          ExecReload = reconcile;
          ExecStop = "${reconcile} stop";
        }
        // lib.optionalAttrs (groups != [ ]) { SupplementaryGroups = groups; };
    };
}
