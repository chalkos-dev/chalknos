---
title: "Build a home lab router"
description: "Run a chalkos-router router on an amd64 machine between a home network and an IPv6 fabric, with NAT64, DNS64, a time server, BGP from the fabric's machines and a WireGuard tunnel for the workstation"
---

# Build a home lab router

This tutorial installs the router of the
[home lab example](https://github.com/chalkos-dev/chalkos-router/tree/main/examples/homelab) on an
amd64 machine with two Ethernet ports. One port sits on your home network; the other sits on a
switch with the lab's machines, an IPv6 fabric that the router gives addresses, a resolver with
DNS64, a time server and a NAT64 to the IPv4 internet. The machines on the fabric may announce
their own addresses to the router over BGP, as the Kubernetes nodes of the
[chalkos-k8s home lab](https://k8s.chalkos.dev/guides/home-lab/) do. Your workstation
reaches the fabric through a WireGuard tunnel to the router. Plan an afternoon; most of it goes
into the first image build and the install.

The lab builds its own image with Nix, so that the image and the installer carry your cluster's
CA as their Bootstrap CA and can be signed for Secure Boot. To try a router in virtual machines first, run the
[quick start](../get-started/quick-start.md).

## What you build

```mermaid
flowchart TB
    ws["workstation"]
    home["home network: IPv4 by DHCP"]
    router["router: NAT64, DNS64, router advertisements, NTP, BGP, WireGuard"]
    fabric["fabric switch: IPv6"]
    machines["the lab's machines"]
    ws --- home
    home ---|wan| router
    ws -.->|WireGuard| router
    router ---|fabric| fabric
    fabric --- machines
```

Every address of the fabric comes from one unique local /48, `fdc8:a1b2:c3d4::/48` in the example.
You replace it with a random /48 of your own in [Prepare the files](#prepare-the-files).

| Use | Prefix or address |
| --- | --- |
| The fabric, which the router advertises | `fdc8:a1b2:c3d4:1::/64` |
| The router on the fabric: resolver, time server and BGP neighbour | `fdc8:a1b2:c3d4:1::1` |
| The router's second address on the fabric, the BGP neighbour of a machine's second port | `fdc8:a1b2:c3d4:1::2` |
| The machines' own addresses and VIPs, which the router accepts over BGP | `fdc8:a1b2:c3d4:ff::/64`, as /128 routes |
| The WireGuard tunnel: the router and the workstation | `fdc8:a1b2:c3d4:f0::1` and `::2`, in `fdc8:a1b2:c3d4:f0::/64` |
| NAT64 prefix | `64:ff9b::/96` |
| AS numbers | 65000 for the router, 65001 for the machines |
| The router on the home network | an address the home router reserves for the `wan` port, `192.168.246.2` in the example |

The fabric carries IPv6 alone. The router's advertisements give every port on the fabric an address
by SLAAC, a default gateway, the resolver and the NAT64 prefix. The resolver answers every name
with addresses in `64:ff9b::/96`, made from its IPv4 addresses, and the NAT64 carries connections
to them to the IPv4 internet, out of the router's `wan` port.

## Before you begin

You need:

- an amd64 machine for the router with UEFI firmware, a TPM 2.0, two Ethernet ports and a disk of
  at least 16 GiB; [Requirements](https://chalkos.dev/get-started/requirements/) lists the rest;
- an unmanaged switch for the fabric, a USB stick of at least 1 GiB, and a home router that hands
  out IPv4 addresses by DHCP and reserves an address for a MAC address;
- an x86-64 Linux workstation on the home network with [Nix](https://nixos.org/download/) and
  flakes enabled, git, and WireGuard's tools `wg` and `wg-quick`.

## Prepare the files

Copy the example into a repository of your own, and put it under git, because Nix reads a flake
from the files git tracks:

```sh
git clone https://github.com/chalkos-dev/chalkos-router
cp -r chalkos-router/examples/homelab homelab
cd homelab
git init && git add .
```

Run every later command in `homelab`. The example's files explain themselves in comments:

| File | Holds |
| --- | --- |
| `flake.nix` | Builds `router-metal` and the installer, with the chalkos that chalkos-router pins. |
| `chalkos.yaml` | The cluster files: the cluster `edge` with its image, files and secrets file, and the router with its address. |
| `router/router.yaml` | The router's ports, disk, firewall, resolver, time server, BGP and WireGuard. |
| `router/nat64.yaml` | The NAT64, the fabric's way to the IPv4 internet. A lab without internet access leaves it out. |
| `router/secrets.yaml` | The router's WireGuard key and BGP password. |

### Get the tools

The flake's shell holds chalkctl and chalkbuild of the chalkos that chalkos-router pins, jq and wg.
Lock the flake and enter the shell:

```sh
nix flake lock
nix develop
```

Run every later command of this tutorial in that shell, so that chalkctl and the image come from
the same release.

### Generate the cluster's secrets

Generate the secrets file of the cluster `edge` and its public part, and extract the cluster CA's
certificate from the public part:

```sh
chalkctl gen secrets --cluster edge --plaintext
jq -r '.ca[0]' edge.pub.json > bootstrap-ca.pem
git add edge.pub.json bootstrap-ca.pem
```

!!! info "The secrets file is in plain text"

    This guide keeps the secrets file, `edge.json`, in plain text for simplicity, and the example's
    `.gitignore` keeps it out of git. The file holds the cluster's private keys, so a real
    deployment encrypts it with age or SOPS, as
    [Manage secrets](https://chalkos.dev/operate/secrets/) describes.

`flake.nix` gives the image and the installer that certificate as their Bootstrap CA, so that a
machine waiting for its install accepts only your chalkctl. A rotation of the cluster CA then needs
the image and the installer built again; a Bootstrap CA of their own, from `chalkbuild bootstrap-ca
new`, avoids that, as
[The Bootstrap CA in the images](https://chalkos.dev/get-started/decisions/#the-bootstrap-ca-in-the-images)
explains. [Keep the secrets file in step with the images](https://chalkos.dev/operate/secrets/) describes
the file.

### Choose your own prefix

Generate the first 48 bits of a unique local prefix, and replace the example's in every file:

```sh
set -- $(od -An -N5 -tu1 /dev/urandom)
ula=$(printf 'fd%02x:%x:%x' "$1" $(($2 * 256 + $3)) $(($4 * 256 + $5)))
echo "$ula"
grep -rlF fdc8:a1b2:c3d4 --exclude-dir=.git . | xargs sed -i "s/fdc8:a1b2:c3d4/$ula/g"
```

The command prints a prefix such as `fd3b:99df:9be2`. The rest of this tutorial shows the example's
`fdc8:a1b2:c3d4`; read yours in its place.

### Make the WireGuard keys and the BGP password

Make a key pair for the router and one for the workstation. The example's `.gitignore` keeps the
private keys, `*.key`, out of git:

```sh
(umask 077 && wg genkey | tee router.key | wg pubkey > router.pub)
(umask 077 && wg genkey | tee workstation.key | wg pubkey > workstation.pub)
```

Replace the example's keys: the router's private key goes into `router/secrets.yaml`, and the
workstation's public key into the `WireGuardPeer` of `router/router.yaml`:

```sh
sed -i "s|uBjWXU2Bu/LvLVRo+dtAte3VHt75d9W7DPxsEhZrm24=|$(cat router.key)|" router/secrets.yaml
sed -i "s|cK0R7bvqvEfk07xvf9i71Jj0ATJEGaKZ3gs1zBXr1m0=|$(cat workstation.pub)|" router/router.yaml
```

Replace the example's BGP password with a random one, and give your fabric's machines the same:

```sh
sed -i "s/example-password/$(openssl rand -hex 16)/" router/secrets.yaml
```

`router/secrets.yaml` now holds real secrets in plain text. Keep the repository private, or keep
the file out of it.

## Build the image and the installer

Build the image where the cluster files expect it, and the installer:

```sh
git add .
nix build .#router-metal -o images/router-metal
nix build .#installer -o installer
```

The first build takes a while. The installer holds no config of a node: it takes addresses on
every Ethernet port, by DHCP and from router advertisements, and keeps the kernel's names for the
ports. Write its ISO, `installer/chalkos-installer.iso`, to the USB stick, as
[Install a node](https://chalkos.dev/operate/install/) describes.

With Secure Boot, create your keys in `keys/` and sign copies of both builds with the db key:

```sh
chalkctl secureboot new keys --name homelab
chalkbuild sign --key keys/db.key --cert keys/db.crt images/router-metal images/router-metal-signed
chalkbuild sign --key keys/db.key --cert keys/db.crt installer installer-signed
```

Then point the image of `chalkos.yaml` at `images/router-metal-signed`, and write the signed
installer to the stick. Keep a backup of `keys/` offline: whoever holds its keys decides what the
machine boots. [Secure Boot](https://chalkos.dev/operate/secure-boot/) describes the enrolment.

## Install the router

Cable one of the router's ports to the home network and the other to the switch, and boot the
router from the USB stick. The console shows chalkd's certificate fingerprint, 64 hex characters,
and the address the home router's DHCP server gave the installer.

### Adapt the files to the machine

`router/router.yaml` names the ports by their permanent MAC addresses in two `Link` documents,
which rename them to `wan` and `fabric` at the installed router's first boot, and selects the
system disk by its serial:

```yaml title="router/router.yaml"
apiVersion: networkd.chalkos.dev/v1alpha1
kind: Link
metadata: {name: 10-wan}
spec:
  match: {permanentMACAddress: "02:00:00:00:01:01"}
  link: {name: wan}
---
apiVersion: networkd.chalkos.dev/v1alpha1
kind: Link
metadata: {name: 10-fabric}
spec:
  match: {permanentMACAddress: "02:00:00:00:01:02"}
  link: {name: fabric}
---
apiVersion: storage.chalkos.dev/v1alpha1
kind: SystemDisk
metadata: {name: system}
spec:
  disk: {serial: chalkos-router}
```

Every other document names the ports `wan` and `fabric`. The diagnostic `addresses` lists the
machine's ports: the one with the installer's address is `wan`, the other one `fabric`. On a plain
port the current MAC address is the permanent one. `chalkctl disks` shows the disks with their
serials:

```sh
chalkctl node diag router --address=<address> --fingerprint=<fingerprint> addresses
chalkctl disks router --address=<address> --fingerprint=<fingerprint>
```

Put the two MAC addresses into the `Link` documents and the system disk's serial into the
`SystemDisk`. Reserve an IPv4 address for the `wan` port's MAC on the home router, and put it in
place of `192.168.246.2` in `chalkos.yaml`.

### Install

Check the files against the image, and install the router:

```sh
chalkctl validate
chalkctl install router --address=<address> --fingerprint=<fingerprint>
```

`chalkctl validate` names the document and field of each mistake. The router reboots into its
image, renames its ports and takes its reserved address on `wan`. Unplug the stick once the
console shows `chalkd: normal mode`. The installer refuses a disk that holds data; `--wipe-disk`
replaces it, as [Install a node](https://chalkos.dev/operate/install/) describes.

### Check the router

`chalkctl status` reaches the router at its address in the cluster files:

```sh
chalkctl status router
```

Its router section lists the NAT64. No machine runs BGP yet, so it shows no `bgp` block:

```text
nat64:
  NAME   SESSIONS  BINDINGS  TCP   UDP   ICMP
  nat64  0         0         4535  4535  4535
```

The diagnostic `addresses` shows the renamed ports, `wan` with its lease and `fabric` with its two
addresses, `fdc8:a1b2:c3d4:1::1` and `::2`, and `wg0` with `fdc8:a1b2:c3d4:f0::1`.

## Connect the workstation

The workstation reaches the fabric through the router's WireGuard interface `wg0`. Its config for
wg-quick holds the workstation's private key, so create the file readable by root alone first:

```sh
sudo install -m 600 /dev/null /etc/wireguard/homelab.conf
```

Then write the config into it, with the workstation's private key and the router's public key:

```ini title="/etc/wireguard/homelab.conf"
[Interface]
PrivateKey = <contents of workstation.key>
Address = fdc8:a1b2:c3d4:f0::2/64

[Peer]
PublicKey = <contents of router.pub>
Endpoint = 192.168.246.2:51820
AllowedIPs = fdc8:a1b2:c3d4::/48
PersistentKeepalive = 25
```

`Endpoint` is the router's reserved address. `AllowedIPs` sends the whole /48 through the tunnel,
and nothing else: the workstation reaches the internet as before. Keep `PersistentKeepalive`: every
config delivery to the router sets its WireGuard peers anew, and the router reaches the
workstation again only once the workstation sends a packet. Bring the tunnel up and ping the
router's fabric address:

```sh
sudo wg-quick up homelab
ping -c 3 fdc8:a1b2:c3d4:1::1
```

The diagnostic `wireguard` shows the router's side of the tunnel, with the workstation's latest
handshake. It prints the private key as `(hidden)`:

```sh
chalkctl node diag router wireguard interface=wg0
```

## Connect the fabric's machines

A machine on the fabric takes its addresses from the router's advertisements, as soon as its port
has a link. To check the fabric, plug a machine into the switch and ask the router's resolver and
NAT64 from the workstation, through the tunnel:

```sh
chalkctl node diag router dns-query name=example.org type=AAAA server=fdc8:a1b2:c3d4:1::1
```

The answer holds addresses in `64:ff9b::/96`. Once a machine connects to one, the diagnostic
`nat64-sessions` lists the connection, and the status's `nat64` block counts it:

```sh
chalkctl node diag router nat64-sessions instance=nat64
```

A machine that announces its addresses opens a BGP session from each port to one of the router's
fabric addresses, AS 65001, with the password of `router/secrets.yaml` and BFD. The router accepts
a session from every address of the fabric's prefix and takes only /128 routes of
`fdc8:a1b2:c3d4:ff::/64`. `chalkctl status router` then lists each session under the peer
`machines`, and `chalkctl router routes --node router --protocol bgp` the routes they gave.
[Route with BGP](../configure/bgp.md) describes both.

## Change things later

To change the router, change its files, validate them, and deliver them on trial, so that the
router rolls the change back when chalkctl loses it:

```sh
chalkctl validate
chalkctl config apply router --try 5m
chalkctl config confirm router
```

A delivery renames a router port at once when its `Link` document gives it a new name, so change
every document that names the port in the same delivery. New images reach the router as on any
node: build the image again, sign a copy of it when the router uses Secure Boot, and roll it out
with `chalkctl upgrade router`, as [Upgrade nodes](https://chalkos.dev/operate/upgrade/) describes.
While the router reboots, the fabric reaches nothing beyond it.

## Troubleshooting

### The router does not take its reserved address

The home router's reservation has to match the `wan` port's MAC; the router sends that MAC as its
DHCP client identifier. Check with the `addresses` diagnostic, at the address the console shows,
that the `wan` port has that MAC. A port that keeps its kernel name means the MAC of its `Link`
document is not the port's: correct it, and deliver it with `chalkctl config apply router --try 5m`.

### A machine's port gets no address of the fabric

The router's advertisements give the ports their addresses. Check that the router's `fabric` port
holds `fdc8:a1b2:c3d4:1::1` with the `addresses` diagnostic. When `fabric` is missing and a port of
the kernel's name shows instead, the MAC address of the router's `Link` document is not the port's.

### A BGP session does not come up

The router's `bgp:` block shows no line for a port that never connected. Check the machine's AS
number, 65001, the router's address it peers with, and the password: the kernel drops TCP segments
whose MD5 signature does not match, so neither side logs a refused session. The router's firewall
accepts BGP and BFD from the fabric's prefix by itself.

### A name does not resolve, or a connection to the internet fails

The diagnostics `dns-query` and `nat64-sessions` show the resolver's answers and the NAT64's
connections, as [Translate to IPv4 and resolve names](../configure/nat64-and-dns.md) describes. A
NAT64 connection needs the router's `wan` address and default route from the home network's DHCP
server.

### The tunnel has no handshake

The `wireguard` diagnostic shows no `latest handshake` for the workstation's peer. Check that the
`WireGuardPeer` holds the contents of `workstation.pub`, that the workstation's config holds the
router's public key from `router.pub`, and that its `Endpoint` is the router's address on the home
network. After a delivery to the router, the tunnel works again once the workstation sends;
`PersistentKeepalive` makes it send within 25 seconds.

## What next

- [Status and logs](https://chalkos.dev/operate/status-and-logs/) reads the rest of
  `chalkctl status`.
- [chalkos-router](../index.md) lists the router's features and their pages.
- [Run WireGuard](../configure/wireguard.md) adds more peers to the tunnel.
