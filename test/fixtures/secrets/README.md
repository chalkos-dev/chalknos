# Test secrets

These keys and certificates are for chalkos-router's end-to-end tests alone. They are public: anyone
can read them here and in any Nix store that holds the test images. Never trust them, or anything
they sign, outside the test VMs.

- `routers.json`: a version 5 secrets file, as `chalkctl gen secrets --cluster routers
  --plaintext` and `chalkctl secrets sync` write it for the cluster files of `test/fixtures/lab`.
  It holds the cluster `routers`, of the flavor `router`: its cluster CA, its node issuer and its
  recovery secret.
- `bootstrap-ca.pem`: the cluster CA's certificate, which the flake's images carry as their
  Bootstrap CA, so the admin certificate of `routers.json` installs them.

`generate.sh` writes both anew; run it with openssl and jq on the PATH to rotate them.
