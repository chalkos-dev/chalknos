---
title: "Set up a router"
description: "Configure a router node's interfaces, its Router document and the interfaces of its node API, deliver the config and check the result"
---

# Set up a router

This page shows how to configure a node of a router image: its interfaces, the LLDP neighbours it
learns, its `Router` document and the interfaces on which it answers the node API.
The [quick start](../get-started/quick-start.md) runs a configured router as a virtual machine
first, from the template whose flake builds the router image.

In short:

```sh
chalkctl validate
chalkctl config apply r1 --try 2m
chalkctl node diag r1 nft-ruleset
chalkctl node diag r1 traceroute address=2001:db8:2::1
```

## Before you begin

You need a router image, an operator client file and a node installed as
[Install a node](https://chalkos.dev/operate/install/) describes. A router image lists
`chalkos-router.nixosModules.router` in its modules:

```nix
images = chalkos.lib.mkImages {
  bootstrapCA = ./bootstrap-ca.pem;
  images = [
    {
      name = "router-metal";
      platform = "metal";
      modules = [ chalkos-router.nixosModules.router ];
    }
  ];
};
```

[Images and platforms](https://chalkos.dev/build/images-and-platforms/) describes image builds.
The cluster of the router's nodes names the flavor `router` in its cluster files. The examples
use the router `r1`.

## Configure the interfaces

A router's interfaces, addresses and static routes are networkd documents, as on any node.
[Write a node's config](https://chalkos.dev/operate/node-config/#configure-the-interfaces)
describes them. A router `r1` with its uplink on `eth0` and a LAN on `eth1`:

```yaml
apiVersion: networkd.chalkos.dev/v1alpha1
kind: Network
metadata: {name: 10-wan}
spec:
  match: {name: eth0}
  network: {address: [203.0.113.2/24, "2001:db8:ffff::2/64"], gateway: [203.0.113.1, "2001:db8:ffff::1"]}
---
apiVersion: networkd.chalkos.dev/v1alpha1
kind: Network
metadata: {name: 20-lan}
spec:
  match: {name: eth1}
  network: {address: [192.0.2.1/24, "2001:db8:1::1/64"]}
```

## Learn the neighbours over LLDP

networkd learns the LLDP neighbours of an interface whose `Network` sets `lldp: true`, and
announces the router on one that sets `emitLLDP: true`. On the LAN:

```yaml
apiVersion: networkd.chalkos.dev/v1alpha1
kind: Network
metadata: {name: 20-lan}
spec:
  match: {name: eth1}
  network: {address: [192.0.2.1/24, "2001:db8:1::1/64"], lldp: true, emitLLDP: true}
```

Without `lldp`, networkd keeps the neighbours that announce a router, bridge or access point alone.
Without `emitLLDP`, the router announces nothing. An announcement carries the router's host name,
the interface and a chassis ID that networkd derives from the machine ID, the same across reboots.
Every device on the link up to the nearest bridge sees it, and the bridge does not forward it. Set
`emitLLDP` on links whose devices you trust; `lldp` alone learns the neighbours.

`chalkctl status` lists the neighbours in the router's section:

```text
lldp:
  INTERFACE  SYSTEM  PORT  CHASSIS
  eth1       sw1     swp7  52:54:00:12:34:56
```

`-` stands for what a neighbour does not announce. A router that learned no neighbour shows no
`lldp:` block, and `lldp: unknown:` gives networkctl's error when the `status` hook could not ask
networkd.

## Write the Router document

A router without a `Router` document forwards both families and answers the node API on every
interface. Add one to the node's file to answer it on the LAN alone:

```yaml
apiVersion: router.chalkos.dev/v1alpha1
kind: Router
metadata: {name: router}
spec:
  management: {interfaces: [eth1]}
```

The firewall then accepts chalkd's port 50000 on `eth1` alone. Name the interface that your
workstation reaches the router through, or chalkctl loses the router once the delivery is
applied. A glob, a prefix followed by `*` such as `mgmt*`, names several interfaces.

Deliver a change of `spec.management.interfaces` on trial, so that the router rolls it back if
chalkctl cannot reach it any more:

```sh
chalkctl config apply r1 --try 2m
```

chalkctl confirms the config over a new connection, which the firewall accepts only on a
management interface. When the interfaces leave out the one you reach the router through, the
confirmation fails, and the router rolls the config back at the deadline.
[Try a config change](https://chalkos.dev/operate/change-config/#try-a-config-change) describes
trials.

The other fields keep their defaults here:

| Field | Default | Sets |
| --- | --- | --- |
| `forwarding.ipv4`, `forwarding.ipv6` | `true` | Whether the router forwards the family. |
| `rpFilter` | `loose` | The reverse-path filter: `strict`, `loose` or `off`. |
| `ecmpHash` | `l4` | What picks one of several equal-cost routes: `l3`, the addresses, or `l4`, also the protocol and the ports. |
| `conntrackMax` | null | The size of the connection table; null keeps the kernel's. |

[`modules/router/kinds.nix`](https://github.com/chalkos-dev/chalkos-router/blob/main/modules/router/kinds.nix) describes each field.

## Deliver and check the config

Validate the files and deliver them as for any node:

```sh
chalkctl validate
chalkctl config apply r1
```

Show the ruleset the router loaded, and the path to an address:

```sh
chalkctl node diag r1 nft-ruleset
chalkctl node diag r1 traceroute address=2001:db8:2::1
```

`nft-ruleset` prints the table `inet router`, whose chains
[The router's firewall](../how-it-works/firewall.md) explains. `traceroute` prints a line for
each router on the path, 30 at most. Both need an operator client.

## Move the node API to another interface

chalkctl refuses a delivery that removes the last `Network` of a management interface, because
the router would stop configuring the interface that you reach it through. The refusal reads:

```text
chalkctl: r1: the config is refused: Router/router: spec.management.interfaces: the config leaves the management interfaces eth1 without a Network document that matches them, so the router would no longer configure them; keep a Network that matches each, or change spec.management.interfaces in the same delivery
```

To move the node API, change `spec.management.interfaces` in the delivery that changes the
`Network` documents. The connection of that delivery stays up, because the firewall accepts
established connections. The commands after it reach the router through the new interface alone.
Deliver the change with `--try`, so that the router rolls it back unless chalkctl reaches it again
over a new connection.

The guard compares the names in each `Network`'s `[Match]` with the management interfaces, and a
`Network` glob such as `eth*` covers `eth1`. It catches a removed `Network`. It cannot tell
whether the interface you reach the router through is among the management interfaces, so check
that before the delivery.

## What next

- [Filter and translate traffic](firewall-and-nat.md) adds zones, policies and NAT.
- [Route with BGP](bgp.md) peers with the router's neighbours.
- [How a router works](../how-it-works/overview.md) explains the outputs and the boot order.
- [Operations and diagnostics](../reference/operations.md) lists `chalkctl router routes` and every
  diagnostic of a router.
