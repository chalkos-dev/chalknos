---
title: "Route with OSPF"
description: "Run OSPFv2 and OSPFv3 per VRF on a router's links, in areas, with keys and BFD, announce other routes and a default route, and check the neighbours and the routes OSPF learns"
---

# Route with OSPF

This page shows how to run OSPF on a router: OSPFv2 for IPv4 and OSPFv3 for IPv6, an instance per
VRF. A router without an `OSPF` document runs no OSPF.

## Before you begin

You need a router set up as [Set up a router](set-up.md) describes and an operator client file.
FRR runs OSPF, so the image must carry FRR, as router images do unless their modules set
`chalkos.router.bgp.enable` to `false`. An image without FRR does not accept the kind: `chalkctl
validate` reports that it `does not accept kind "OSPF"`.

## Run OSPF on the router's links

A node has one `OSPF` document per VRF. This one runs in the default VRF, whose document has no
`vrf`:

```yaml
apiVersion: router.chalkos.dev/v1alpha1
kind: OSPF
metadata: {name: ospf}
spec:
  routerID: 192.0.2.1
  bfd: {receiveMs: 100, transmitMs: 100}
  interfaces:
    - name: "core*"
      pointToPoint: true
      cost: 10
      bfd: true
      authentication: {secretRef: {name: ospf, key: core}}
    - {name: area1, area: 0.0.0.1, pointToPoint: true}
    - {name: lan0, passive: true}
```

- `routerID` is an IPv4 address, which OSPFv3 takes too, so an IPv6-only router needs one.
- `families` defaults to both, `{ipv4: {}, ipv6: {}}`; `{ipv6: {}}` runs OSPFv3 alone.
- `interfaces` takes names and globs, such as `core*`. A glob matches the links of the
  document's VRF that the node's `Network` documents name in a `[Match]` section's `Name=`; a name
  stands for its link whether or not a `Network` names it. A link that two entries match is
  refused.
- `area` defaults to the backbone, `0.0.0.0`. An interface of another area, as `area1` here,
  makes the router an area border router.
- `pointToPoint` suits a link that joins two routers alone: they elect no designated router and
  form their adjacency sooner.
- `cost` sets the cost of the routes through the interface; without it, FRR derives it from the
  link's bandwidth.
- `passive` announces the interface's prefixes without forming adjacencies on it, as for a LAN of
  hosts.
- `bfd` checks the neighbours on the interface with BFD, at the document's `bfd` timers, and ends
  an adjacency when BFD finds it down.
- `maximumPaths`, 64 by default, caps the equal-cost paths the router installs for one prefix.

OSPF announces the prefixes of each interface's addresses, of a passive one's too. To announce a
loopback address, give it a `dummy` link with a `Network` and name the link here as passive. The
firewall accepts OSPF, IP protocol 89, and with `bfd` BFD's UDP ports 3784 and 3785, on the
interfaces that are not passive, in the document's VRF and families.

## Sign the packets with a key

`authentication` names a key of a `Secret`, which every router on the link shares:

```yaml
apiVersion: chalkos.dev/v1alpha1
kind: Secret
metadata: {name: ospf}
spec:
  data: {core: <key>}
```

`<key>` holds 1 to 16 printable characters without white space. OSPFv2 signs its packets with
MD5 and OSPFv3 with HMAC-SHA-256 (RFC 7166), each with key ID 1. Another key fails `frr.service`
when the config is delivered or the node boots. A new key in the `Secret` takes effect at the next
delivery; until every router on the link has it, the link's adjacencies are down. The name and key
of the `Secret` hold letters, digits, `.`, `_` and `-` alone.

## Announce other routes and a default route

Each family announces more than the interfaces' prefixes, as external routes of type 2:

```yaml
spec:
  families:
    ipv4:
      redistribute: [{from: kernel, policy: statics}]
      defaultOriginate: present
    ipv6: {defaultOriginate: present}
```

- `redistribute` takes `connected`, the prefixes of the VRF's links, `kernel`, the kernel's
  routes, such as a `Network`'s `[Route]` or those from DHCP or router advertisements, and `bgp`,
  the paths BGP installs.
- `policy` names a `RoutingPolicy` of the family, as [Route with BGP](bgp.md) describes. OSPF
  reads its terms' `prefixList` and `med`, which sets the route's metric, alone. The rules refuse a
  policy that matches communities or AS paths or sets local preference, communities or a prepend,
  as OSPF would match every route with such a term, and a `med` outside 1 to 16777214, the metrics
  OSPF announces.
- `defaultOriginate: always` announces a default route at all times, `present` while the VRF's
  table holds one. Only the default VRF takes `present`, as every other VRF's table ends in an
  unreachable default route.

A policy that lets one static route through, at a metric of 20:

```yaml
apiVersion: router.chalkos.dev/v1alpha1
kind: PrefixList
metadata: {name: statics}
spec:
  family: ipv4
  entries: [{prefix: 203.0.113.0/24}]
---
apiVersion: router.chalkos.dev/v1alpha1
kind: RoutingPolicy
metadata: {name: statics}
spec:
  terms: [{match: {prefixList: statics}, then: {action: accept, med: 20}}]
```

## Run OSPF in a VRF

A document with `vrf` runs its instance in that VRF, on links of that VRF:

```yaml
apiVersion: router.chalkos.dev/v1alpha1
kind: OSPF
metadata: {name: tenant}
spec:
  vrf: tenant
  routerID: 192.0.2.1
  families:
    ipv4: {defaultOriginate: always}
  interfaces: [{name: tenant0, pointToPoint: true}]
```

[Separate routing with VRFs](vrfs.md) creates the VRF and puts the link in it. FRR reads a VRF
called `all` as every VRF, so OSPF runs in no VRF of that name.

## Deliver and check

```sh
chalkctl validate
chalkctl config apply r1
```

A delivery reloads FRR, which applies the changes. A new `area`, `pointToPoint` or `passive` of an
interface restarts the adjacencies on it. `chalkctl status r1` lists the router's OSPF neighbours
under `ospf:`, with their VRF, family, router ID, interface and state, and marks the block as a
problem while a neighbour is in another state than Full or 2-Way. 2-Way is the state of two
routers on a broadcast link that are neither designated router.

`chalkctl router routes` lists the routes OSPF gave FRR's zebra in the default VRF as its third
table, and `--protocol ospf` narrows the kernel's table to those zebra installed:

```sh
chalkctl router routes --node r1 --protocol ospf
```

`INSTALLED` marks with `*` a route that zebra installed in the kernel; a route of another protocol
with a lower distance, such as a static route, wins over OSPF's. `METRIC` is the route's cost.
The diagnostics `ospf-neighbors` and `ospf6-neighbors` print FRR's view of one VRF's neighbours:

```sh
chalkctl node diag r1 ospf-neighbors vrf=tenant
```

## Upgrades hold OSPF too

Before a router reboots in an upgrade, it announces its OSPF links at the highest cost:
`max-metric router-lsa administrative` (RFC 6987) in OSPFv2 and the cost 65535 of each interface in
OSPFv3. Its neighbours route through it only while no other path is left, and another router's
neighbours must be Full or 2-Way. [Upgrade routers](../operate/upgrade.md) describes the run.
The hold moves the traffic that passes through the router. An external route the router announces,
a redistributed one or its default route, keeps its metric, so its neighbours keep preferring it
over another router's of the same metric until the reboot ends the adjacencies. In OSPFv3 the
prefixes of the router's own interfaces take the interface's cost, so those of a passive interface
are announced at 65535 too.

## Change the router ID

The rules refuse a delivery that changes the router ID of a VRF's instance, under any name of its
`OSPF` document:

```text
chalkctl: r1: the config is refused: OSPF: the router ID of the VRF default stays 192.0.2.1; to change it, deliver the config without the VRF's OSPF document, which ends its adjacencies, and then with the new router ID
```

FRR takes a new router ID only when the instance restarts. Deliver the config without the VRF's
`OSPF` document, then with the new router ID.

## Fix a refused delivery

The renderer of the output `frr` checks each interface's VRF:

| Message | Fix |
| --- | --- |
| `OSPF/ospf: spec.interfaces[1].name: interface tenant0 is in the VRF tenant, not in the instance's VRF default` | Name the interface in the `OSPF` document of its VRF. |
| `OSPF/tenant: spec.interfaces[0].name: eth* matches no link of VRF tenant, only links of other VRFs` | Narrow the glob to the VRF's links. |
| `OSPF/tenant: spec.interfaces[1].name: swp2 matches swp2, which spec.interfaces[0] names already; give each link one entry` | Drop one of the entries, or narrow the glob. |

## What OSPF does not do here

- No graceful restart: FRR needs a command before each restart for it, which the router does not
  send; the highest cost of an upgrade's hold moves the traffic instead.
- A default route only `always` or while the table holds one, not while a `PrefixList`'s route
  exists, as `defaultOriginateWhen` of BGP does: ospf6d cannot track one.
- No stub or NSSA areas and no area ranges.

## What next

- [`modules/router/ospf/kinds.nix`](https://github.com/chalkos-dev/chalkos-router/blob/main/modules/router/ospf/kinds.nix) describes each field.
- [Route with BGP](bgp.md) runs BGP beside OSPF, such as internal sessions between the loopback
  addresses OSPF announces.
- [Operations and diagnostics](../reference/operations.md) lists `chalkctl router routes` and the
  OSPF diagnostics.
