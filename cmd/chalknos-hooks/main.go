// Command chalknos-hooks is the router flavor's hook program, which chalkd runs in a transient unit
// per call:
//
//	chalknos-hooks [-vtysh PATH]
//
// -vtysh names FRR's vtysh on an image that runs FRR; without it the hooks ask FRR nothing.
package main

import (
	"flag"

	"github.com/chalkos-dev/chalknos/pkg/hooks"
	"github.com/chalkos-dev/chalkos/pkg/hook"
	"github.com/chalkos-dev/chalkos/pkg/tool"
)

func main() {
	vtysh := flag.String("vtysh", "", "FRR's vtysh; empty on an image without FRR")
	flag.Parse()
	hook.Serve(hooks.New(hooks.Options{Run: tool.ExecRunner{}, Vtysh: *vtysh}).Handlers()...)
}
