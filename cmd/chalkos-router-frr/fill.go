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
// shutdown, as a router does before it reboots. While the file vrrpHold exists, which outlives the
// reboot, each virtual router stays shut down. An empty path names no file.
func fill(rendered, fallback, out, dir, marker, vrrpHold string) error {
	src := rendered
	if _, err := os.Stat(rendered); errors.Is(err, fs.ErrNotExist) {
		src = fallback
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	text := string(data)
	shutdown, err := exists(marker)
	if err != nil {
		return err
	}
	held, err := exists(vrrpHold)
	if err != nil {
		return err
	}
	if shutdown || held {
		text = gracefulShutdown(text, shutdown)
	}
	return credentials.FillText(text, out, dir)
}

// exists reports whether the file at path exists; an empty path names none.
func exists(path string) (bool, error) {
	if path == "" {
		return false, nil
	}
	_, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// ospf6MaxCost is an OSPFv3 interface's highest cost.
const ospf6MaxCost = " ipv6 ospf6 cost 65535\n"

// gracefulShutdown is the config with bgp graceful-shutdown in each BGP instance, which has its
// peers prefer other paths to the router's routes (RFC 8326) while the sessions stay up, and with
// the router's OSPF links at their highest cost, which its neighbours route through only while no
// other path is left: each OSPFv2 instance announces max-metric router-lsa administrative (RFC
// 6987), and each OSPFv3 interface takes the highest cost in place of its own. ospf6d's
// stub-router administrative would end the router's IPv6 transit at once, last resort or not.
// Each virtual router shuts down, so that another router of its link takes its addresses over at
// once. Without routing, only the virtual routers shut down.
func gracefulShutdown(text string, routing bool) string {
	var b strings.Builder
	for line := range strings.Lines(text) {
		// A fallback config may indent its commands as FRR's parser takes them.
		cmd := strings.Join(strings.Fields(line), " ")
		if routing && strings.HasPrefix(cmd, "ipv6 ospf6 cost ") {
			continue
		}
		b.WriteString(line)
		var hold string
		switch {
		case routing && strings.HasPrefix(cmd, "router bgp "):
			hold = " bgp graceful-shutdown\n"
		case routing && (cmd == "router ospf" || strings.HasPrefix(cmd, "router ospf vrf ")):
			hold = " max-metric router-lsa administrative\n"
		case routing && strings.HasPrefix(cmd, "ipv6 ospf6 area "):
			hold = ospf6MaxCost
		case strings.HasPrefix(cmd, "vrrp ") && strings.HasSuffix(cmd, " version 3"):
			hold = " vrrp " + strings.Fields(cmd)[1] + " shutdown\n"
		}
		// A fallback's last line may lack its newline, which has to end its command first.
		if hold != "" && !strings.HasSuffix(line, "\n") {
			b.WriteString("\n")
		}
		b.WriteString(hold)
	}
	return b.String()
}
