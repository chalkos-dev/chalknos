// Package render holds the router flavor's renderers: each writes an output's files from the
// documents of its input.
package render

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/chalkos-dev/chalknos/pkg/derive"
)

// SysctlFile is the file RouterSysctl writes. systemd-sysctl reads /run/sysctl.d with
// /etc/sysctl.d by file name, so it sorts after the image's 60-nixos.conf and its settings win.
const SysctlFile = "90-chalknos-router.conf"

// RouterSysctl writes the Router's kernel settings to out/90-chalknos-router.conf: forwarding of
// each family, both multipath hashes, the connection table's size, and that the default VRF's
// sockets take no connections of a VRF's links. The firewall's reverse-path filter covers both
// families, so the kernel's IPv4 filter is off on every interface, also those that appear after
// systemd-sysctl ran.
func RouterSysctl(in derive.Input, out string) error {
	m, err := derive.Build(in)
	if err != nil {
		return err
	}
	r := m.Router()
	hash := map[derive.ECMPHash]int{"l3": 0, "l4": 1}[r.ECMPHash]
	var b strings.Builder
	b.WriteString("# The kernel settings of the node's Router, rendered by chalknos render router-sysctl.\n")
	fmt.Fprintf(&b, "net.ipv4.ip_forward = %d\n", boolInt(r.Forwarding.IPv4))
	fmt.Fprintf(&b, "net.ipv6.conf.all.forwarding = %d\n", boolInt(r.Forwarding.IPv6))
	fmt.Fprintf(&b, "net.ipv4.fib_multipath_hash_policy = %d\n", hash)
	fmt.Fprintf(&b, "net.ipv6.fib_multipath_hash_policy = %d\n", hash)
	for _, conf := range []string{"all", "default", "*"} {
		fmt.Fprintf(&b, "net.ipv4.conf.%s.rp_filter = 0\n", conf)
	}
	// A socket of the default VRF, such as chalkd's, never answers on a VRF's link; raw sockets
	// would by the kernel's default. The settings cover IPv6 as well.
	for _, proto := range []string{"tcp", "udp", "raw"} {
		fmt.Fprintf(&b, "net.ipv4.%s_l3mdev_accept = 0\n", proto)
	}
	if r.ConntrackMax != nil {
		fmt.Fprintf(&b, "net.netfilter.nf_conntrack_max = %d\n", *r.ConntrackMax)
	}
	return os.WriteFile(filepath.Join(out, SysctlFile), []byte(b.String()), 0o644)
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
