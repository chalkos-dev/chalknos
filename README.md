# chalknos

This repository holds the code of chalkos's router flavor, the network OS, as it was in
[github.com/trevex/chalkos](https://github.com/trevex/chalkos) at commit
`d6aed8cc5ac8a1e6306d3fddb57d957d6ad0b362`. It was split out with its git history and is kept as
a reference.

The router flavor is being rebuilt in this repository as an out-of-tree flavor, against the flavor
contract that chalkos defines.

The code here does not build on its own. It imports packages of `github.com/trevex/chalkos`, and
the files that the flavor shared with the rest of chalkos are not part of this repository.
