# chalknos

This repository holds the code of chalkos's router flavor, the network OS, as it was in
[github.com/trevex/chalkos](https://github.com/trevex/chalkos) at commit
`c6cc34db269f326537716b59de0513544d133b51`. It was split out with its git history and is kept as
a reference.

The router flavor is being rebuilt in this repository as an out-of-tree flavor, against the flavor
contract that chalkos defines.

The code here does not build on its own. It imports packages of `github.com/trevex/chalkos`, and
the files that the flavor shared with the rest of chalkos are not part of this repository.
