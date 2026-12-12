---
title: "Shape an uplink with CAKE"
description: "Shape an uplink's upload and download with CAKE below the line's rates, with the line's framing and DSCP tins, so the queues build up on the router and not in the modem, and check what CAKE sent and dropped"
---

# Shape an uplink with CAKE

This page shows how the router shapes an uplink in both directions with CAKE: it sends out of the
link a little below the line's upload rate and takes what arrives a little below its download
rate, so the queues build up on the router, where CAKE keeps them short and shares the line fairly
between the LAN's hosts, and not in the modem, whose queue adds latency under load. A router
without a `Shaper` document shapes nothing.

## Before you begin

You need a router set up as [Set up a router](set-up.md) describes, and the line's rates, as the
provider states them or as a speed test without other traffic measures them. Router images shape
unless their modules set `chalkos.router.shaper.enable` to `false`; an image without it does not
accept the kind: `chalkctl validate` reports that it `does not accept kind "Shaper"`.

The uplink needs a `Network` document that names it alone, by its name, and sets no `cake` or
`qDisc` of its own.

## Shape the uplink

```yaml
apiVersion: router.chalkos.dev/v1alpha1
kind: Shaper
metadata: {name: wan}
spec:
  interface: wan0
  upload: 40M
  download: 250M
  overhead: docsis
  diffserv: diffserv4
```

- `interface` is the uplink, by its name.
- `upload` and `download` are the rates in bits per second with the suffix `K`, `M` or `G`, of 1000
  each. Give about 90 % of the line's upload, and 85 to 90 % of its download, whose queue in the
  line fills before the router drops.
- `overhead` is the line's framing, which CAKE adds to each packet before it counts the rate:
  `ethernet`, `docsis` for cable, `pppoe-ptm` and `bridged-ptm` for VDSL2 with and without PPPoE,
  and `conservative` for a line of unknown framing. Without it CAKE counts the packets as the kernel
  sends them.
- `diffserv`, `diffserv3` by default, sorts packets by their DSCP marks into tins: `besteffort`,
  `diffserv3`, `diffserv4`, `diffserv8` or `precedence`.
- The `Shaper`'s name is the IFB device's, `ifb-<name>`, and has 11 characters at most.

The router renders CAKE at the upload rate into the uplink's `Network`, and an IFB device
`ifb-<name>`, which networkd creates, with CAKE at the download rate. `router-shaper.service`
redirects what arrives on the uplink to the device, whose CAKE sends it on into the router, and
keeps the redirect when the link comes back or networkd creates the device again. Both CAKEs tell
the LAN's hosts apart by their addresses before NAT, so each host gets its share of the line.

A delivery without the `Shaper` unshapes the link: `router-shaper` removes the link's CAKE, which
networkd keeps once `[CAKE]` goes from the unit, and the redirect. The CAKEs' handles, `cafe:` on
the link and `caff:` on the device, mark them as the `Shaper`'s: `router-vrf` removes an IFB device
`ifb-<name>` that no unit declares and that has the `Shaper`'s CAKE, once it unshaped the links
that redirect to it, as a redirect to a deleted device drops every packet that arrives. Another
IFB device stays. The priority `0xcafe` of a filter on a link's ingress and the handles `cafe:` and
`caff:` of a CAKE are the `Shaper`'s: give no queueing discipline or filter of your own one of them.

## Deliver and check

```sh
chalkctl validate
chalkctl config apply r1
chalkctl node diag r1 shaper
```

The diagnostic `shaper` prints the CAKE of the uplink and of its device, with the bytes and packets
each sent, dropped and held back:

```text
LINK     QDISC  PARENT  BYTES     PACKETS  DROPS  OVERLIMITS  BACKLOG
wan0     cake   root    18273411  14872    3      0           0
ifb-wan  cake   root    91827364  70211    41     0           0
```

## Fix a refused delivery

| Refusal | Fix |
| --- | --- |
| `Shaper/wan: spec.interface: no Network matches wan0, whose Network takes the upload's CAKE; give the link a Network` | Give the uplink a `Network` that names it. |
| `Network/20-wan: spec.match: Network 20-wan may match other links than wan0, the link of Shaper wan, and networkd would shape each; give wan0 a Network of its own` | Give the uplink a `Network` of its own. |
| `Network/20-wan0: spec.cake: Network 20-wan0 sets a cake of wan0, whose queueing disciplines Shaper wan sets; drop it from the Network` | Drop `cake` or `qDisc` from the `Network`. |
| `Network/20-wan0: spec.link.unmanaged: Network 20-wan0 leaves wan0, the link of Shaper wan, unmanaged, so networkd sets none of its CAKE; give the link a Network that networkd manages` | Let networkd manage the uplink. |
| `Shaper/wan: metadata.name: the Shaper's device ifb-wan takes the name of a VRF or WireGuard ifb-wan; give the Shaper another name or the other device another` | Rename the `Shaper` or the other device. |
| `Shaper/wan, Shaper/wan2: spec.interface "wan0" is not unique; give each link one Shaper` | Shape each link once. |

## What the Shaper does not do here

- CAKE's ingress mode, which counts the packets CAKE drops towards the download rate, is no key
  of networkd's, so the download's CAKE runs without it.
- A rate CAKE learns from the line, as LTE needs, and per-host or per-port limits.
