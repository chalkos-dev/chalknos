---
title: "Image options"
description: "The options of a router image that turn its features off, the software each one carries and the kinds it accepts, and the images that releases publish"
---

# Image options

Each feature of the router flavor, but the firewall, VRFs and policy routing, has an option of
the image, on by default. An image that turns one off carries none of the feature's software and
refuses its kinds.

| Option | What images carry | Kinds an image accepts only with it |
| --- | --- | --- |
| `chalkos.router.bgp.enable` | FRR, which runs BGP, BFD, OSPF and VRRP | `BGP`, `BGPPeer`, `CommunityList`, `OSPF`, `PrefixList`, `RoutingPolicy`, `VRRP` |
| `chalkos.router.conntrackSync.enable` | conntrackd, which synchronises the connection tracking with another router | `ConntrackSync` |
| `chalkos.router.dhcp.enable` | the DHCP server, Kea, which chalkos-router builds from source | `DHCPSubnet` |
| `chalkos.router.dhcpRelay.enable` | the DHCP relay, dnsmasq | `DHCPRelay` |
| `chalkos.router.nat64.enable` | Jool, the kernel module and tool of the NAT64 instances | `NAT64` |
| `chalkos.router.ntp.enable` | an NTP server, the node's chrony | `TimeServer` |
| `chalkos.router.resolver.enable` | Unbound, the DNS resolvers of the router's VRFs | `Resolver` |
| `chalkos.router.shaper.enable` | CAKE on uplinks, with `router-shaper`, which redirects what arrives on them to their IFB devices | `Shaper` |
| `chalkos.router.vrrp.enable` | vrrpd, which FRR runs only with `chalkos.router.bgp.enable` | `VRRP` |
| `chalkos.router.wireguard.enable` | WireGuard, whose interfaces networkd runs, with wg from wireguard-tools for its diagnostic | `WireGuard`, `WireGuardPeer` |

An image sets them beside its modules. This router runs no DHCP server and no WireGuard:

```nix
images = chalkos.lib.mkImages {
  images = [
    {
      name = "router-kvm";
      platform = "kvm";
      modules = [
        chalkos-router.nixosModules.router
        {
          chalkos.router.dhcp.enable = false;
          chalkos.router.wireguard.enable = false;
        }
      ];
    }
  ];
};
```

A document of a kind the image refuses fails `chalkctl validate`, which names the kind, before
anything reaches the node. The diagnostics of a feature, such as `dhcp-leases` or `wireguard`, go
with it, as [Operations and diagnostics](operations.md) lists.

## Published images

Each release pushes three images to `ghcr.io/chalkos-dev/chalkos-router`:

| Image | What it is |
| --- | --- |
| `router-kvm` | the router image for KVM virtual machines, every feature on |
| `router-kvm-disk` | `router-kvm`'s raw disk as a KubeVirt containerDisk, for a virtual machine's DataVolume |
| `router-metal` | the router image for amd64 machines, every feature on |

cosign signs all three, and each carries a provenance attestation. `router-kvm` and
`router-metal` carry an SBOM attestation too. `router-kvm-disk` carries none of its own: it holds
the same image as `router-kvm`, whose SBOM describes it. The release notes list each image's
digest, and the release's assets hold the SBOMs of `router-kvm` and `router-metal` with their
checksums and signatures.

The published images carry no Bootstrap CA, so in maintenance mode they accept any client until
they are installed. They are not signed for Secure Boot either: whoever enrols Secure Boot keys
signs them with [`chalkbuild sign`](https://chalkos.dev/build/sign-images/). A site that wants its
own Bootstrap CA in the images builds them from `chalkos-router.nixosModules.router`, as the
[quick start](../get-started/quick-start.md) does.
