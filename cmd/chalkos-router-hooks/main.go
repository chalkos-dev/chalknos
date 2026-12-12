// Command chalkos-router-hooks is the router flavor's hook program, which chalkd runs in a
// transient unit per call:
//
//	chalkos-router-hooks [-vtysh PATH [-ospf] [-vrrp [-vrrp-hold PATH]]] [-systemctl PATH]
//		[-marker PATH] [-jool PATH -nsenter PATH -nat64-dir DIR] [-networkctl PATH]
//
// -vtysh names FRR's vtysh on an image that runs FRR; without it the hooks ask FRR nothing. -ospf
// tells that FRR runs ospfd and ospf6d, whose neighbours the hooks ask about, and -vrrp that it
// runs vrrpd, whose virtual routers they ask about.
// -systemctl names systemctl, which reloads frr.service, -marker the file of a graceful shutdown,
// which chalkos-router-frr fill reads, and -vrrp-hold the file that keeps the virtual routers shut
// down through the reboot until bgp-restore. -jool, -nsenter and -nat64-dir name Jool's tool,
// nsenter and the output jool's directory on an image with NAT64, whose instances the status
// shows. -networkctl names networkctl, whose LLDP neighbours the status shows.
package main

import (
	"flag"

	"github.com/chalkos-dev/chalkos-router/pkg/hooks"
	"github.com/chalkos-dev/chalkos/pkg/hook"
	"github.com/chalkos-dev/chalkos/pkg/tool"
)

func main() {
	vtysh := flag.String("vtysh", "", "FRR's vtysh; empty on an image without FRR")
	systemctl := flag.String("systemctl", "systemctl", "systemctl, which reloads frr.service and tells the relays' states")
	marker := flag.String("marker", hooks.DefaultMarker, "the file of a graceful shutdown")
	jool := flag.String("jool", "", "Jool's tool; empty on an image without NAT64")
	nsenter := flag.String("nsenter", "nsenter", "nsenter, which runs jool in a NAT64's namespace")
	nat64Dir := flag.String("nat64-dir", "", "the output jool's directory; empty on an image without NAT64")
	keaDir := flag.String("kea-dir", "", "the output kea's directory; empty on an image without DHCP")
	relayDir := flag.String("relay-dir", "", "the output dhcp-relay's directory; empty on an image without DHCP relays")
	networkctl := flag.String("networkctl", "", "networkctl, which lists the LLDP neighbours; empty shows none")
	ospf := flag.Bool("ospf", false, "FRR runs ospfd and ospf6d")
	vrrp := flag.Bool("vrrp", false, "FRR runs vrrpd")
	vrrpHold := flag.String("vrrp-hold", "", "the file that keeps the virtual routers shut down through a reboot; empty without vrrpd")
	flag.Parse()
	hook.Serve(hooks.New(hooks.Options{Run: tool.ExecRunner{}, Vtysh: *vtysh, Systemctl: *systemctl, Marker: *marker,
		Jool: *jool, Nsenter: *nsenter, NAT64Dir: *nat64Dir, KeaDir: *keaDir, RelayDir: *relayDir, Networkctl: *networkctl, OSPF: *ospf, VRRP: *vrrp, VRRPHold: *vrrpHold}).Handlers()...)
}
