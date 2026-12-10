# A chalkos-router router lab

A router and a client on its LAN, which `chalklab` runs as QEMU virtual machines on this machine,
each with Secure Boot and a TPM. The router takes its WAN address by DHCP from QEMU's user-mode
network. On the LAN it leases addresses, answers DNS queries, masquerades IPv4 traffic and filters
it with zones and a policy.

You need:

- an x86-64 Linux machine with Nix and flakes enabled;
- access to `/dev/kvm`, which on most distributions means membership in the `kvm` group (root is
  not needed);
- about 2 GiB of free memory: 1 GiB for the router and 768 MiB for the client.

The files:

| File | Holds |
| --- | --- |
| `flake.nix` | Pins chalkos-router, and through it chalkos. Builds the image `router-kvm` with the router flavor, which both nodes run. |
| `chalkos.yaml` | The cluster files: the cluster `router-lab` with its image and secrets file, and its nodes with their config files. |
| `nodes/router.yaml` | The router's interfaces, firewall, NAT, DHCP server and resolver. |
| `nodes/client.yaml` | The client's interfaces. |
| `chalklab.yaml` | The nodes chalklab runs and the MAC address of each. |

Create the lab:

```sh
# The flake sees the files git tracks.
git init && git add .
# A shell with chalklab and chalkctl of the chalkos that chalkos-router pins.
nix develop
# The cluster's secrets: router-lab.json, which stays out of git, and router-lab.pub.json, their
# public part. The image carries the cluster CA from it as its Bootstrap CA.
chalkctl gen secrets --cluster router-lab --plaintext
jq -r '.ca[0]' router-lab.pub.json > bootstrap-ca.pem
git add router-lab.pub.json bootstrap-ca.pem
# Build the image where chalkos.yaml points, and sync the secrets with the materials it declares.
nix build .#router-kvm -o images/router-kvm
chalkctl secrets sync
# Commit flake.lock with the rest, so the lab keeps the same versions.
git add . && git commit -m "A chalkos-router router lab"
# Check the nodes' config against their images.
chalkctl validate
# Start the VMs and install the nodes.
chalklab create
```

> [!NOTE]
> The lab keeps the secrets file, `router-lab.json`, in plain text for simplicity. The file holds
> the cluster's private keys, so a real deployment encrypts it with age or SOPS, as
> [Manage secrets](https://chalkos.dev/operate/secrets/) describes.

`chalklab create` registers the chalkctl context `router-lab` and makes it current. The
`chalkos.yaml` in this directory takes precedence over the current context, so run
`export CHALKOSCONTEXT=router-lab`; then `chalkctl status router` shows the router.
`chalklab destroy` removes the lab and its context; `unset CHALKOSCONTEXT` then clears it from the shell.

To change the router's config, edit `nodes/router.yaml`, check it, and deliver it on trial, so the
router rolls it back if chalkctl loses it:

```sh
chalkctl validate
chalkctl config apply router --try 2m
chalkctl config confirm router
```

To change an image, edit `flake.nix`, commit, build the image again, and upgrade the node with a
copy that `chalklab sign` signs with the lab's Secure Boot keys.
