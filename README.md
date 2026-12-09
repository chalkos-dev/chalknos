# chalkos-router

chalkos-router is the router flavor of [chalkos](https://github.com/chalkos-dev/chalkos), which
builds API-driven, immutable Linux distributions from NixOS modules. It runs on a stock chalkd and the
stock modules of chalkos, as an out-of-tree flavor. Its kinds are in the API group
`router.chalkos.dev/v1alpha1`, and its images carry the flavor `router`.

The documentation is at [router.chalkos.dev](https://router.chalkos.dev/), built from `docs/` with
`nix build .#docs`.

## Features

A router takes its config through chalkd's API, as kinds of the router flavor: a zone firewall with
NAT, BGP with BFD, VRFs and policy routing, a resolver with DNS64, NAT64, DHCP servers and relays,
a time server and WireGuard. Upgrades hold BGP around each router's reboot. The
[documentation](https://router.chalkos.dev/) describes each feature.

## FRR for other flavors

`nixosModules.frr` runs FRR on any chalkos image, without the router flavor: its daemons, each a
unit of its own, `frr.service`, which fills the peers' passwords in from its credentials with
`chalkos-router-frr fill` and applies a changed config without a restart with `chalkos-router-frr
reload`, and the `bgp-summary`, `bgp-neighbor`, `bgp-route` and `bfd-peers` diagnostics. The image
renders `frr.conf` with an output of its own and names it:

```nix
{ chalkos-router, ... }:   # chalkos-router is a flake input
{ config, ... }:
{
  imports = [ chalkos-router.nixosModules.frr ];
  chalkos.router.frr = {
    enable = true;
    rendered = "${config.chalkos.outputs.my-frr.dir}/frr.conf";
    # frr.conf of a node without a rendered one, as in maintenance mode.
    fallback = ./frr-fallback.conf;
  };
  # The output's check: vtysh parses the rendered config as the daemons take it.
  chalkos.outputs.my-frr.check = config.chalkos.router.frr.check;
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

`nix flake init -t github:chalkos-dev/chalkos-router#router-lab` creates a lab of a router and a
client on its LAN, which chalklab runs as QEMU virtual machines; its README walks through it.
`examples/homelab` holds the files of a router on an amd64 machine between a home network and an
IPv6 fabric.

The [documentation](docs/index.md) explains how to configure a router, feature by feature, and how
each feature works. Its [quick start](docs/get-started/quick-start.md) and
[home lab guide](docs/guides/home-lab.md) walk through the template and the example.

## Build and test

```text
nix build .#router-kvm        # the router image for KVM; .#router-metal for metal
nix flake check               # the image's tests, the Go tests and the lint
nix develop -c go test ./...  # the Go tests alone
nix build .#vmChecks.dataplane  # forwarding, VRFs, NAT64, WireGuard, the status hook; KVM
nix build .#e2e.router-pair   # the end-to-end test, two VMs; needs KVM
```

A pull request runs the checks that boot VMs when its labels name them: `e2e` runs every
end-to-end check of `nix/e2e.nix` and `e2e:<check>` one, such as `e2e:router-pair`; `vm` runs
every VM check of `nix/checks` and `vm:<check>` one, such as `vm:dataplane`.

`flake.nix` pins chalkos to a release, and `go.mod` requires the same release. The `lint` check
fails when they differ, so a change of the chalkos pin updates both files.

## Licence

chalkos-router is licensed under the [Apache License 2.0](LICENSE). Its images also contain
third-party software, each component under its own licence; [NOTICE](NOTICE) says where to get their
source.

## Releases

release-please cuts the releases from the Conventional Commits on main. On each push to main, the
`release` workflow opens or updates a draft release pull request with the next version and its
changelog. A maintainer marks it ready for review and merges it, and release-please then tags the
release, `vX.Y.Z`, and creates its GitHub release. `version.nix` holds the version, which
release-please sets. The same run pushes the images `router-kvm`, `router-kvm-disk` and
`router-metal` to `ghcr.io/chalkos-dev/chalkos-router`, signs them with cosign, attests their
provenance and SBOMs, and lists their digests in the release notes.
