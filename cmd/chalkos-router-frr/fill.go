package main

import (
	"errors"
	"io/fs"
	"os"
	"strings"

	"github.com/chalkos-dev/chalkos-router/pkg/frr/credentials"
)

// filled is the config frr.service fills in, which /etc/frr/frr.conf links to and the daemons
// load.
const filled = "/run/frr/frr.conf"

// fill writes out from the rendered config, or from fallback while there is none, as on a node in
// maintenance mode, with the peers' passwords filled in from the credentials directory dir, as
// credentials.Fill does. While the file marker exists, each BGP instance announces a graceful
// shutdown, as a router does before it reboots; an empty marker names none.
func fill(rendered, fallback, out, dir, marker string) error {
	src := rendered
	if _, err := os.Stat(rendered); errors.Is(err, fs.ErrNotExist) {
		src = fallback
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	text := string(data)
	if marker != "" {
		if _, err := os.Stat(marker); err == nil {
			text = gracefulShutdown(text)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return credentials.FillText(text, out, dir)
}

// gracefulShutdown is the config with bgp graceful-shutdown in each BGP instance, which has its
// peers prefer other paths to the router's routes (RFC 8326) while the sessions stay up.
func gracefulShutdown(text string) string {
	var b strings.Builder
	for line := range strings.Lines(text) {
		b.WriteString(line)
		if strings.HasPrefix(line, "router bgp ") {
			b.WriteString(" bgp graceful-shutdown\n")
		}
	}
	return b.String()
}
