# The VM check dhcp: Kea's DHCPv4 and DHCPv6 servers on the configs the dhcp and dhcp6 examples
# render (modules/router/tests), those of the default VRF and those of the VRFs guest and access,
# with their sockets bound to their VRF's device as their units bind them, behind the dhcp6
# example's firewall. Clients run in network namespaces: busybox's udhcpc on lan0 and on vlan20,
# in guest, and dhcpcd on lan0 and, as a home router, on cust0, in access. The clients get their
# pools' addresses, reservations, options and boot files; the home router's delegated prefix is
# recorded by chalknos-dhcp6-pd and routed in access's table by chalknos dhcp6 routes, and its
# release removes both; chalknos diag dhcp-leases lists the leases of every VRF, which a restart of
# the servers keeps; and the firewall without DHCPv6's opening answers no DHCPv6 client.
{
  pkgs,
  lib,
}:
let
  kea = pkgs.callPackage ../../packages/kea.nix { };
  chalknos = pkgs.callPackage ../../packages/chalknos.nix { };
  tests = ../../../modules/router/tests;
  # The hook as the image links it: chalknos under the name it runs the hook by.
  pdHook = pkgs.runCommand "chalknos-dhcp6-pd" { } ''
    mkdir -p $out/bin
    ln -s ${lib.getExe chalknos} $out/bin/chalknos-dhcp6-pd
  '';
  # The configs' directory, as the output kea's.
  dir = "/run/kea-test";
  records = "/var/lib/chalknos-dhcp6-pd/records";
  # The dhcp6 example's configs with the hook of this check in place of the golden files', whose
  # store path has its hash written as e's.
  kea6Configs = pkgs.runCommand "kea-dhcp6" { nativeBuildInputs = [ pkgs.jq ]; } ''
    mkdir $out
    for f in ${tests}/dhcp6/kea/*.json; do
      jq --arg hook ${pdHook}/bin/chalknos-dhcp6-pd \
        '(.Dhcp6["hooks-libraries"][] | select(.library == "libdhcp_run_script.so") | .parameters.name) = $hook' \
        "$f" >$out/$(basename "$f")
    done
  '';
  # What udhcpc got: its address, gateway, DNS server, domain, search domain, host name, boot
  # server and boot file.
  bound4 = pkgs.writeShellScript "bound4" ''
    [ "$1" = bound ] || exit 0
    echo "ip=$ip router=$router dns=$dns domain=$domain search=$search hostname=$hostname siaddr=$siaddr boot_file=$boot_file"
  '';
  # What dhcpcd got: its DNS servers and search domains.
  bound6 = pkgs.writeShellScript "bound6" ''
    case $reason in BOUND6 | REBIND6 | RENEW6) ;; *) exit 0 ;; esac
    echo "dns=$new_dhcp6_name_servers search=$new_dhcp6_domain_search" >/tmp/bound6
  '';
  # The DHCPv6 servers' hook path, as their units set it.
  hookPath = "-E KEA_HOOK_SCRIPTS_PATH=${pdHook}/bin";
in
pkgs.testers.runNixOSTest {
  name = "chalknos-dhcp";
  nodes.machine = {
    environment.systemPackages = [
      chalknos
      pkgs.dhcpcd
      pkgs.nftables
    ];
    networking.dhcpcd.enable = false;
    # The router's own firewall in place of NixOS's.
    networking.firewall.enable = false;
    # No network of the test driver's, whose eth1 would hold an address of the dhcp6 example's
    # 2001:db8:1::/64.
    virtualisation.vlans = [ ];
  };
  testScript = ''
    def ns(name, command):
        return f"ip netns exec {name} {command}"

    # start_kea starts the server of the config <stem>.json, bound to the VRF's device as
    # kea-<family>@<vrf>.service is, and waits for its control socket.
    def start_kea(stem, vrf=None, env=""):
        family = stem.split("-")[1]
        bind = f"-p BindNetworkInterface={vrf}" if vrf else ""
        machine.succeed(f"systemd-run --unit {stem} {bind} -E KEA_LOCKFILE_DIR=none {env} ${kea}/bin/kea-{family} -c ${dir}/{stem}.json")
        machine.wait_until_succeeds(f"test -S /run/kea/{stem.removeprefix('kea-')}.sock", timeout=30)

    def start_all_kea():
        start_kea("kea-dhcp4")
        start_kea("kea-dhcp4-guest", "guest")
        start_kea("kea-dhcp6", env="${hookPath}")
        start_kea("kea-dhcp6-access", "access", "${hookPath}")

    def lease4(link, mac, options=""):
        machine.succeed(ns("pc", f"ip link set eth0 address {mac}"))
        return machine.succeed(ns("pc", f"${pkgs.busybox}/bin/busybox udhcpc -i {link} -n -q -f -s ${bound4} -t 5 -T 1 -O search {options} 2>/dev/null")).strip()

    def lease6():
        machine.execute(ns("pc", "timeout 15 dhcpcd -f /tmp/pc.conf -c ${bound6} -B -1 -6 eth0"))

    def got(value, want, what):
        assert value == want, f"{what}: got '{value}', not '{want}'"

    machine.wait_for_unit("multi-user.target")

    with subtest("the links, the VRFs, the configs and the firewall"):
        machine.succeed(
            "ip netns add pc",
            "ip netns add cpe",
            "ip link add guest type vrf table 300",
            "ip link add access type vrf table 500",
            "ip link add lan0 type veth peer name eth0 netns pc",
            "ip link add cust0 type veth peer name eth0 netns cpe",
            "ip link add link lan0 name vlan20 type vlan id 20",
            "ip link set vlan20 master guest",
            "ip link set cust0 master access",
            "ip addr add 192.0.2.1/24 dev lan0",
            "ip addr add 2001:db8:1::1/64 dev lan0 nodad",
            "ip addr add 198.51.100.1/24 dev vlan20",
            "ip addr add 2001:db8:2::1/64 dev cust0 nodad",
            "for l in guest access lan0 vlan20 cust0; do ip link set $l up; done",
            ns("pc", "ip link add link eth0 name eth0.20 type vlan id 20"),
            ns("pc", "sh -c 'for l in lo eth0 eth0.20; do ip link set $l up; done'"),
            ns("cpe", "sh -c 'for l in lo eth0; do ip link set $l up; done'"),
            "mkdir -p ${dir} /run/kea /var/lib/kea ${records} ${records}.new /var/run/dhcpcd /var/db/dhcpcd /var/lib/dhcpcd",
            "chmod 0750 /run/kea /var/lib/kea",
            "chmod 0700 ${records}.new",
            "install -m 644 ${tests}/dhcp/kea/*.json ${kea6Configs}/*.json ${dir}",
            "nft -f ${tests}/dhcp6/router-nftables/ruleset.nft",
            "printf 'ipv6only\\nnoipv6rs\\npersistent\\nduid ll\\noption dhcp6_name_servers, dhcp6_domain_search\\ninterface eth0\\n  ia_na 1\\n' >/tmp/pc.conf",
            "printf 'ipv6only\\nnoipv6rs\\npersistent\\nduid ll\\ninterface eth0\\n  ia_pd 2 -\\n' >/tmp/cpe.conf",
        )
        # The DHCPv6 servers bind the links' link-local addresses, once they are no longer
        # tentative.
        machine.wait_until_succeeds("test -z \"$(ip -6 addr show tentative)\"", timeout=30)
        start_all_kea()

    pool = "ip=192.0.2.100 router=192.0.2.1 dns=192.0.2.1 domain=lan.example.org search=lan.example.org"

    with subtest("DHCPv4: a pool, a reservation, boot files and the VRF guest's subnet"):
        got(lease4("eth0", "52:54:00:aa:bb:cc"), f"{pool} hostname= siaddr= boot_file=", "a client of the pool")
        got(lease4("eth0", "52:54:00:12:34:56"), "ip=192.0.2.10 router=192.0.2.1 dns=192.0.2.1 domain=lan.example.org search=lan.example.org hostname=printer siaddr= boot_file=", "the printer")
        got(lease4("eth0", "52:54:00:aa:bb:cc", "-x 0x5d:0000"), f"{pool} hostname= siaddr=192.0.2.5 boot_file=undionly.kpxe", "a BIOS client")
        got(lease4("eth0", "52:54:00:aa:bb:cc", "-x 0x5d:0007"), f"{pool} hostname= siaddr=192.0.2.5 boot_file=ipxe.efi", "a UEFI client")
        got(lease4("eth0", "52:54:00:aa:bb:cc", "-x 0x5d:0007 -x 0x4d:69505845"), f"{pool} hostname= siaddr=192.0.2.5 boot_file=http://192.0.2.5/boot.ipxe", "iPXE on UEFI")
        got(lease4("eth0.20", "52:54:00:aa:bb:cc").split(" hostname=")[0], "ip=198.51.100.10 router=198.51.100.1 dns=198.51.100.1 domain= search=", "a client of the guests' VLAN")

    with subtest("DHCPv6: a reservation and its options"):
        machine.succeed(ns("pc", "ip link set eth0 address 52:54:00:12:34:56"))
        lease6()
        machine.succeed(ns("pc", "ip -6 addr show dev eth0 | grep -q 'inet6 2001:db8:1::10/128'"))
        got(machine.succeed("cat /tmp/bound6").strip(), "dns=2001:db8:1::1 search=lan.example.org", "the printer's options")

    with subtest("a delegated prefix is recorded and routed in its VRF until its release"):
        machine.succeed("rm -f /var/lib/dhcpcd/*")
        machine.succeed("systemd-run --unit cpe -p NetworkNamespacePath=/run/netns/cpe dhcpcd -f /tmp/cpe.conf -B -6 eth0")
        record = "${records}/cust0_2001:db8:100::_56"
        machine.wait_until_succeeds(f"test -e {record}", timeout=30)
        cpe = machine.succeed(ns("cpe", "ip -6 -o addr show dev eth0 scope link | awk '{print $4}' | cut -d/ -f1")).strip()
        got(machine.succeed(f"cut -d' ' -f1 {record}").strip(), cpe, "the record's next hop")
        machine.succeed("chalknos dhcp6 routes ${dir}")
        machine.succeed(f"ip -6 route show table 500 proto 65 | grep -q '^2001:db8:100::/56 via {cpe} dev cust0 '")
        machine.succeed(ns("cpe", "dhcpcd -6 -k eth0"))
        machine.wait_until_succeeds(f"test ! -e {record}", timeout=30)
        machine.succeed("chalknos dhcp6 routes ${dir}")
        got(machine.succeed("ip -6 route show table 500 proto 65").strip(), "", "the routes after the release")

    printer4 = "default\toffice\t192.0.2.10\t52:54:00:12:34:56\tprinter"
    guest4 = "guest\tguests\t198.51.100.10\t52:54:00:aa:bb:cc\t-"
    printer6 = "default\toffice6\t2001:db8:1::10\t52:54:00:12:34:56\tprinter"

    def listed(args):
        return machine.succeed(f"chalknos diag dhcp-leases {args} | tail -n +2 | cut -f 1-5").strip()

    def leases_listed(when):
        got(listed("--subnet=office --mac=52:54:00:12:34:56"), printer4, f"the printer's DHCPv4 lease {when}")
        got(listed("--subnet=guests"), guest4, f"the guest's DHCPv4 lease {when}")
        got(listed("--subnet=office6"), printer6, f"the printer's DHCPv6 lease {when}")

    with subtest("chalknos diag dhcp-leases lists every VRF's leases, which a restart keeps"):
        leases_listed("")
        machine.succeed("systemctl stop kea-dhcp4 kea-dhcp4-guest kea-dhcp6 kea-dhcp6-access")
        start_all_kea()
        leases_listed("after a restart")

    with subtest("the firewall without DHCPv6's opening answers no DHCPv6 client"):
        machine.succeed("nft -f ${tests}/dhcp/router-nftables/ruleset.nft")
        machine.succeed(ns("pc", "ip -6 addr flush dev eth0 scope global"), "rm -f /var/lib/dhcpcd/*")
        lease6()
        machine.fail(ns("pc", "ip -6 addr show dev eth0 | grep -q 'inet6 2001:db8:'"))
  '';
}
