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

The uplink's `Network` sets no `cake` or `qDisc` of its own.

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

`router-shaper.service` runs tc: it creates an IFB device `ifb-<name>`, puts CAKE at the upload
rate on the uplink and CAKE at the download rate on the device, in CAKE's ingress mode, which
counts what it drops towards the rate, and redirects what arrives on the uplink to the device,
whose CAKE sends it on into the router. Both CAKEs tell the LAN's hosts apart by their addresses
before NAT, so each host gets its share of the line. It runs at boot and after each delivery that
changes a `Shaper`, and undoes the shaping of a link whose `Shaper` a delivery removes.

## Deliver and check

```sh
chalkctl validate
chalkctl config apply r1
chalkctl node diag r1 shaper
```

The diagnostic `shaper` prints `tc -s qdisc show`: CAKE on the uplink and on its device, with each
tin's rate, delays, drops and marks.

## Fix a refused delivery

| Refusal | Fix |
| --- | --- |
| `Network/20-wan0: spec.cake: Network 20-wan0 sets a cake of wan0, whose queueing disciplines Shaper wan sets; drop it from the Network` | Drop `cake` or `qDisc` from the `Network`. |
| `Shaper/wan, Shaper/wan2: spec.interface "wan0" is not unique; give each link one Shaper` | Shape each link once. |

## What the Shaper does not do here

- A link that the kernel creates again, as a USB modem or a PPP link, loses its CAKE and redirect
  until the next delivery or reboot.
- A rate CAKE learns from the line, as LTE needs, and per-host or per-port limits.
