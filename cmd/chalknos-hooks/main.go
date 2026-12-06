// Command chalknos-hooks is the router flavor's hook program, which chalkd runs in a transient unit
// per call:
//
//	chalknos-hooks [-vtysh PATH] [-systemctl PATH] [-marker PATH]
//
// -vtysh names FRR's vtysh on an image that runs FRR; without it the hooks ask FRR nothing.
// -systemctl names systemctl, which reloads frr.service, and -marker the file of a graceful
// shutdown, which chalknos-frr fill reads.
package main

import (
	"flag"

	"github.com/chalkos-dev/chalknos/pkg/hooks"
	"github.com/chalkos-dev/chalkos/pkg/hook"
	"github.com/chalkos-dev/chalkos/pkg/tool"
)

func main() {
	vtysh := flag.String("vtysh", "", "FRR's vtysh; empty on an image without FRR")
	systemctl := flag.String("systemctl", "systemctl", "systemctl, which reloads frr.service")
	marker := flag.String("marker", hooks.DefaultMarker, "the file of a graceful shutdown")
	flag.Parse()
	hook.Serve(hooks.New(hooks.Options{Run: tool.ExecRunner{}, Vtysh: *vtysh, Systemctl: *systemctl, Marker: *marker}).Handlers()...)
}
