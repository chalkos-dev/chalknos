package main

import (
	"errors"
	"io/fs"
	"os"

	"github.com/chalkos-dev/chalknos/pkg/frr/credentials"
)

// filled is the config frr.service fills in, which /etc/frr/frr.conf links to and the daemons
// load.
const filled = "/run/frr/frr.conf"

// fill writes out from the rendered config, or from fallback while there is none, as on a node in
// maintenance mode, with the peers' passwords filled in from the credentials directory dir, as
// credentials.Fill does.
func fill(rendered, fallback, out, dir string) error {
	src := rendered
	if _, err := os.Stat(rendered); errors.Is(err, fs.ErrNotExist) {
		src = fallback
	}
	return credentials.Fill(src, out, dir)
}
