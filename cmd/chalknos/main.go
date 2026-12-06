// chalknos runs the router flavor's commands on a node:
//
//	chalknos render router-sysctl
//	chalknos render router-nftables PORT
//	chalknos render router-nftables-fallback PORT
//	chalknos render frr
//	chalknos render networkd SCHEMAS
//	chalknos firewall load RULESET FALLBACK
//	chalknos vrf prune NETDEVDIR...
//
// render renders an output from the documents on standard input into the directory $OUT; PORT is
// chalkd's TCP port, which the firewall accepts on the management interfaces. firewall load loads
// the rendered ruleset, or the fallback when there is none or nft refuses it. render networkd
// renders the networkd units with the VRFs' and the policy routes' own, with the networkd schemas
// of the directory SCHEMAS. vrf prune removes the VRFs and WireGuard devices that no .netdev of
// the NETDEVDIRs, in networkd's order, declares.
package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/chalkos-dev/chalknos/pkg/derive"
	"github.com/chalkos-dev/chalknos/pkg/firewall"
	"github.com/chalkos-dev/chalknos/pkg/kernel"
	"github.com/chalkos-dev/chalknos/pkg/render"
	"github.com/chalkos-dev/chalknos/pkg/vrf"
	"github.com/chalkos-dev/chalkos/pkg/refusals"
	"github.com/chalkos-dev/chalkos/pkg/tool"
)

const usage = `usage:
  chalknos render router-sysctl
  chalknos render router-nftables PORT
  chalknos render router-nftables-fallback PORT
  chalknos render frr
  chalknos render networkd SCHEMAS
  chalknos firewall load RULESET FALLBACK
  chalknos vrf prune NETDEVDIR...`

// renderers are the outputs chalknos render writes, by name, with their arguments.
var renderers = map[string]func(args []string, in derive.Input, out string) error{
	"router-sysctl": func(args []string, in derive.Input, out string) error {
		if len(args) != 0 {
			return fmt.Errorf("%s", usage)
		}
		return render.RouterSysctl(in, out)
	},
	"router-nftables": nftables(false),
	"frr": func(args []string, in derive.Input, out string) error {
		if len(args) != 0 {
			return fmt.Errorf("%s", usage)
		}
		return render.FRR(in, out)
	},
	"router-nftables-fallback": nftables(true),
	"networkd": func(args []string, in derive.Input, out string) error {
		if len(args) != 1 {
			return fmt.Errorf("%s", usage)
		}
		return render.RouterNetworkd(args[0], in, out)
	},
}

// nftables renders the ruleset, closed for the fallback, which forwards nothing.
func nftables(closed bool) func([]string, derive.Input, string) error {
	return func(args []string, in derive.Input, out string) error {
		if len(args) != 1 {
			return fmt.Errorf("%s", usage)
		}
		return render.RouterNftables(args[0], closed, in, out)
	}
}

// main prints the refusals of a refused config as a report on standard output, which chalkd reads,
// and every error on standard error, which only the journal sees, since it can echo the documents.
// Either fails the command, and so the output.
func main() {
	if err := run(os.Args[1:]); err != nil {
		printRefusals(os.Stdout, err)
		fmt.Fprintln(os.Stderr, "chalknos:", err)
		os.Exit(1)
	}
}

// printRefusals prints the refusals of err to w as a report, with the runes
// refusals.Unprintable reports, line breaks among them, as spaces; nothing when err holds none.
// A refusal outside the report's format is printed nowhere: main prints it on standard error.
func printRefusals(w io.Writer, err error) {
	var report []refusals.Refusal
	rs, _ := refusals.Split(err)
	for _, r := range rs {
		r.Message = refusals.Printable(r.Message)
		if r.Check() == nil {
			report = append(report, r)
		}
	}
	if len(report) == 0 {
		return
	}
	if data, err := refusals.Encode(report); err == nil {
		_, _ = w.Write(data)
	}
}

func run(args []string) error {
	switch {
	case len(args) >= 2 && args[0] == "render":
		return renderOutput(args[1], args[2:])
	case len(args) == 4 && args[0] == "firewall" && args[1] == "load":
		return firewall.Load(context.Background(), tool.ExecRunner{}, args[2], args[3], os.Stderr)
	case len(args) >= 3 && args[0] == "vrf" && args[1] == "prune":
		return vrf.Prune(context.Background(), tool.ExecRunner{}, kernel.Links, args[2:], os.Stderr)
	}
	return fmt.Errorf("%s", usage)
}

func renderOutput(name string, args []string) error {
	renderer, ok := renderers[name]
	if !ok {
		return fmt.Errorf("no output %s\n%s", name, usage)
	}
	out := os.Getenv("OUT")
	if out == "" {
		return fmt.Errorf("OUT names no directory to render into")
	}
	in, err := derive.Read(os.Stdin)
	if err != nil {
		return err
	}
	return renderer(args, in, out)
}
