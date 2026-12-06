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
| BGP, VRFs, policy routing, NAT64, resolver, DHCP, DHCP relays, WireGuard, time server | still in `frozen/` |
| Status, routes and holding BGP around reboots | not built yet |

`frozen/` holds the flavor as it was inside chalkos, at trevex/chalkos `c6cc34db`. It has a
`go.mod` of its own, so the root module leaves it out, and it does not build. Each port moves the
files it rebuilds out of `frozen/` with `git mv`, so `git log --follow` keeps their history. The
last port deletes what is left.

## Build and test

```text
nix build .#router-kvm        # the router image for KVM
nix flake check               # the image's tests, the Go tests and the lint
nix develop -c go test ./...  # the Go tests alone
```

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
