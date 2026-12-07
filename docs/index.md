---
title: "chalkos-router"
description: "chalkos-router, the router flavor of chalkos: what it adds to a node, the image options of its features, and where to start"
---

# chalkos-router

chalkos-router is the router flavor of [chalkos](https://chalkos.dev/). An image whose modules list
`chalkos-router.nixosModules.router` makes its nodes routers: they forward IPv4 and IPv6 between
their interfaces and accept the kinds of `router.chalkos.dev/v1alpha1`. A router installs, upgrades
and recovers like any chalkos node, as [Operate nodes](https://chalkos.dev/operate/) describes, and
its interfaces and addresses are networkd's `Network` documents as on any node.

A router's own documents set how it forwards, what its firewall lets through, whom it exchanges
routes with over BGP, which links share a routing table, how it translates IPv6 to IPv4 and
resolves names, which addresses it leases, which peers reach it through WireGuard, and whom it
serves time.

To see a router run first, the [quick start](get-started/quick-start.md) runs one with a client
on its LAN as virtual machines, from the template `router-lab`. The
[home lab guide](guides/home-lab.md) runs one on an amd64 machine between a home network and an
IPv6 fabric.

## Configure a router

Read these in order:

1. [Set up a router](configure/set-up.md) gives a node its router config.
2. [Filter and translate traffic](configure/firewall-and-nat.md) decides what passes.
3. [Route with BGP](configure/bgp.md) exchanges routes with the router's neighbours.
4. [Lease addresses with DHCP](configure/dhcp.md) leases addresses on the router's networks.

The other pages cover one feature each:

| Page | What it configures |
| --- | --- |
| [Separate routing with VRFs](configure/vrfs.md) | links in VRFs, a BGP instance per VRF and routes imported between them |
| [Route traffic by policy](configure/policy-routing.md) | traffic sent by source, port or DSCP into a VRF, a table or a next hop |
| [Translate to IPv4 and resolve names](configure/nat64-and-dns.md) | NAT64, DNS64 and local zones, also per VRF |
| [Run WireGuard](configure/wireguard.md) | WireGuard interfaces, their peers and keys |
| [Serve time with NTP](configure/time-server.md) | an NTP server for the router's networks |

## How it works

[How a router works](how-it-works/overview.md) explains what the flavor adds to a node. The pages
on [the firewall](how-it-works/firewall.md), [BGP](how-it-works/bgp.md),
[VRFs](how-it-works/vrfs.md), [policy routing](how-it-works/policy-routing.md),
[NAT64 and DNS64](how-it-works/nat64-and-dns.md) and [DHCP](how-it-works/dhcp.md) explain each
feature.

## Image options

Each feature but the firewall, VRFs and policy routing has an option of the image, on by default.
An image that turns one off carries none of the feature's software and refuses its kinds:

| Option | What images carry | Kinds an image accepts only with it |
| --- | --- | --- |
| `chalkos.router.bgp.enable` | FRR, which runs BGP and BFD | `BGP`, `BGPPeer`, `CommunityList`, `PrefixList`, `RoutingPolicy` |
| `chalkos.router.dhcp.enable` | the DHCP server, Kea, which chalkos-router builds from source | `DHCPSubnet` |
| `chalkos.router.dhcpRelay.enable` | the DHCP relay, dnsmasq | `DHCPRelay` |
| `chalkos.router.nat64.enable` | Jool, the kernel module and tool of the NAT64 instances | `NAT64` |
| `chalkos.router.ntp.enable` | an NTP server, the node's chrony | `TimeServer` |
| `chalkos.router.resolver.enable` | Unbound, the DNS resolvers of the router's VRFs | `Resolver` |
| `chalkos.router.wireguard.enable` | WireGuard, whose interfaces networkd runs, with wg from wireguard-tools for its diagnostic | `WireGuard`, `WireGuardPeer` |
