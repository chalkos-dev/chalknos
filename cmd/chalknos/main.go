// chalknos runs the router flavor's commands on a node: `chalknos render <output>` renders an
// output from the documents on standard input into the directory $OUT.
package main

import (
	"fmt"
	"os"

	"github.com/chalkos-dev/chalknos/pkg/derive"
	"github.com/chalkos-dev/chalknos/pkg/render"
)

const usage = "usage: chalknos render router-sysctl"

// renderers are the outputs chalknos render writes, by name.
var renderers = map[string]func(derive.Input, string) error{
	"router-sysctl": render.RouterSysctl,
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "chalknos:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 2 || args[0] != "render" {
		return fmt.Errorf("%s", usage)
	}
	renderer, ok := renderers[args[1]]
	if !ok {
		return fmt.Errorf("no output %s; %s", args[1], usage)
	}
	out := os.Getenv("OUT")
	if out == "" {
		return fmt.Errorf("OUT names no directory to render into")
	}
	in, err := derive.Read(os.Stdin)
	if err != nil {
		return err
	}
	return renderer(in, out)
}
