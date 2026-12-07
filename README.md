# chalknos

chalknos is the router flavor of [chalkos](https://github.com/chalkos-dev/chalkos): a network OS
built from NixOS modules, configured through chalkd's API. It runs on a stock chalkd and the stock
modules of chalkos, as an out-of-tree flavor. Its kinds are in the API group
`nos.chalkos.dev/v1alpha1`, and its images carry the flavor `router`.

## Status

The flavor is being rebuilt, one feature per pull request. This is what the repository holds now:

| Part | State |
| --- | --- |
| The `Router` kind and the output `router-sysctl` | rebuilt |
| The `traceroute` diagnostic | rebuilt |
| The zone firewall: `FirewallZone`, `FirewallPolicy`, `AddressSet`, `NATRule`, the Router's management interfaces | rebuilt |
| The image `router-kvm` and its tests | rebuilt |
| FRR as a module of its own: `nixosModules.frr`, the packages `frr` and `chalknos-frr` | rebuilt |
| `TestRouterPair`, the end-to-end test: forwarding through the firewall and a trial rollback | rebuilt |
| BGP: `BGP`, `BGPPeer`, `PrefixList`, `CommunityList`, `RoutingPolicy`, the output `frr` and the firewall's BGP and BFD ports, behind `chalknos.bgp.enable` | rebuilt |
| VRFs and policy routing: `VRF`, `PolicyRoute`, `NextHop`, zones of VRFs, a BGP instance per VRF with its imports, the output `networkd` through chalkos's networkd renderer, and `chalknos-vrf` | rebuilt |
| The resolver: `Resolver`, Unbound per VRF with DNS64 and local zones, the output `unbound` and its DNS ports, and the per-VRF services' units and `chalknos services` that runs them | rebuilt |
| NAT64: `NAT64`, Jool's instances in namespaces of their own through `chalknos-nat64`, the output `jool`, its firewall and networkd lines, the `nat64-sessions` diagnostic and the NAT64 block of the status | rebuilt |
| DHCP: `DHCPSubnet`, Kea's DHCPv4 and DHCPv6 servers of each VRF with `chalknos-dhcp`, the output `kea`, prefix delegation with `chalknos-dhcp6-pd` and `chalknos-dhcp6-routes`, the firewall's DHCPv6 port and the `dhcp-leases` diagnostic, behind `chalknos.dhcp.enable` | rebuilt |
| The time server: `TimeServer`, the node's chrony serving NTP, the output `chrony-server` and its NTP port, and the `ntp-clients` diagnostic, behind `chalknos.ntp.enable` | rebuilt |
| WireGuard: `WireGuard`, `WireGuardPeer`, their networkd units with the keys as `systemd-networkd`'s credentials, the firewall's WireGuard ports and the `wireguard` diagnostic, behind `chalknos.wireguard.enable` | rebuilt |
| The template `router-lab`, a router and a client that chalklab runs as VMs, and the home lab in `examples/homelab`, a router on real hardware | rebuilt |
| DHCP relays | still in `frozen/` |
| The hooks `facts`, `status`, `routes` and `routing` of `chalknos-hooks`: the router's section of `chalkctl status` and the console, and `chalkctl router routes --node <node>` | rebuilt |
| Holding BGP around reboots: the descriptor's order, health and phases, the hooks `peer-carries`, `bgp-shutdown` and `bgp-restore`, and their simulations in `sim/` | rebuilt |

`frozen/` holds the flavor as it was inside chalkos, at trevex/chalkos `c6cc34db`. It has a
`go.mod` of its own, so the root module leaves it out, and it does not build. Each port moves the
files it rebuilds out of `frozen/` with `git mv`, so `git log --follow` keeps their history. The
last port deletes what is left.

## FRR for other flavors

`nixosModules.frr` runs FRR on any chalkos image, without the router flavor: its daemons, each a
unit of its own, `frr.service`, which fills the peers' passwords in from its credentials with
`chalknos-frr fill` and applies a changed config without a restart with `chalknos-frr reload`,
and the `bgp-summary`, `bgp-neighbor`, `bgp-route` and `bfd-peers` diagnostics. The image renders
`frr.conf` with an output of its own and names it:

```nix
{ chalknos, ... }:   # chalknos is a flake input
{ config, ... }:
{
  imports = [ chalknos.nixosModules.frr ];
  chalknos.frr = {
    enable = true;
    rendered = "${config.chalkos.outputs.my-frr.dir}/frr.conf";
    # frr.conf of a node without a rendered one, as in maintenance mode.
    fallback = ./frr-fallback.conf;
  };
  # The output's check: vtysh parses the rendered config as the daemons take it.
  chalkos.outputs.my-frr.check = config.chalknos.frr.check;
  # The kinds whose secretRefs hold the peers' passwords, as frr.service's credentials.
  systemd.services.frr.chalkos.kinds = [ "MyPeer" ];
}
```

A peer group `peer-<name>`'s password line holds the placeholder `@secret_<secret>.<key>@`, which
the fill replaces with the credential of that name. The Go packages `pkg/frr` (config, diff and
reload), `pkg/frr/credentials`, `pkg/frr/status` (the sessions FRR runs) and `pkg/frr/render`
(what every frr.conf renderer shares: its head, peer groups, password placeholders, BFD profiles
and the check of AS path expressions) are public too.
`nix build .#vmChecks.frr` runs FRR's units in a VM: fills, reloads between configs in one pass,
and daemons that restart after a crash with their config.

## Try it

`nix flake init -t github:chalkos-dev/chalknos#router-lab` creates a lab of a router and a client
on its LAN, which chalklab runs as QEMU virtual machines; its README walks through it.
`examples/homelab` holds the files of a router on an amd64 machine between a home network and an
IPv6 fabric.

The [documentation](docs/index.md) explains how to configure a router, feature by feature, and how
each feature works. Its [quick start](docs/get-started/quick-start.md) and
[home lab guide](docs/guides/home-lab.md) walk through the template and the example.

## Build and test

```text
nix build .#router-kvm        # the router image for KVM
nix flake check               # the image's tests, the Go tests and the lint
nix develop -c go test ./...  # the Go tests alone
nix build .#vmChecks.dataplane  # forwarding, VRFs, NAT64 and the status hook, one VM; needs KVM
nix build .#e2e.router-pair   # the end-to-end test, two VMs; needs KVM
```

A pull request runs the checks that boot VMs when its labels name them: `e2e` runs every
end-to-end check of `nix/e2e.nix` and `e2e:<check>` one, such as `e2e:router-pair`; `vm` runs
every VM check of `nix/checks` and `vm:<check>` one, such as `vm:dataplane`.

`flake.nix` pins chalkos to a commit, and `go.mod` requires the same commit. The `lint` check
fails when they differ, so a change of the chalkos pin updates both files.


## Licence

chalknos is licensed under the [Apache License 2.0](LICENSE). Its images also contain third-party
software, each component under its own licence; [NOTICE](NOTICE) says where to get their source.

## Releases

release-please cuts the releases from the Conventional Commits on main. On each push to main, the
`release` workflow opens or updates a draft release pull request with the next version and its
changelog. A maintainer marks it ready for review and merges it, and release-please then tags the
release, `vX.Y.Z`, and creates its GitHub release. `version.nix` holds the version, which
release-please sets. Publishing images and assets with a release is not set up yet.
