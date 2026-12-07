# Test secrets

These keys and certificates are for chalkos-router's end-to-end tests alone. They are public: anyone
can read them here and in any Nix store that holds the test images. Never trust them, or anything
they sign, outside the test VMs.

- `secrets.json`: a version 4 secrets file, as `chalkctl gen secrets --plaintext` and
  `chalkctl secrets sync` write it for the fleet documents of `test/fixtures/lab`. It holds the
  OS CA, the recovery secret and the node CA of the cluster `routers`.
- `secrets.pub.json`: its public half, which the flake's images carry as their OS CA.

`generate.sh` writes both anew; run it with openssl and jq on the PATH to rotate them.
