# A chalkos-router home lab

This example runs a chalkos-router router on an amd64 machine with two Ethernet ports. Its port
`wan` sits on the home network; its port `fabric` sits on a switch with the lab's machines, an IPv6
network that the router gives:

- addresses, a resolver with DNS64 and a time server, through router advertisements and the
  router's own addresses;
- a NAT64 to the IPv4 internet;
- BGP sessions from the machines, which may announce their own addresses and VIPs, as chalkos-k8s's
  Kubernetes nodes do;
- a WireGuard tunnel for the workstation, through which chalkctl reaches the fabric.

The files change for your hardware only in the ports' MAC addresses, the disk's serial and the
router's address on the home network.

| File | Holds |
| --- | --- |
| `flake.nix` | Builds `router-metal` and the installer, with the chalkos that chalkos-router pins. |
| `chalkos.yaml` | The cluster files: the cluster edge with its image, files and secrets file, and the router with the address chalkctl reaches it at. |
| `router/router.yaml` | The router's ports, disk, firewall, resolver, time server, BGP and WireGuard. |
| `router/nat64.yaml` | The NAT64, the fabric's way to the IPv4 internet. A lab without internet access leaves it out. |
| `router/secrets.yaml` | The router's WireGuard key and BGP password, as example values. |

The values in `router/secrets.yaml` are public. Replace them before you use the files: generate
the router's key with `wg genkey`, and give the BGP password your machines use.

To try the router in VMs first, use the router lab template, `nix flake init -t
github:chalkos-dev/chalkos-router#router-lab`, which chalklab runs on one machine.
