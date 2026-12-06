// chalknos runs the router flavor's commands on a node:
//
//	chalknos render router-sysctl
//	chalknos render router-nftables PORT
//	chalknos render router-nftables-fallback PORT
//	chalknos render frr
//	chalknos render networkd SCHEMAS
//	chalknos render unbound TRUSTANCHOR ZONEFILE
//	chalknos firewall load RULESET FALLBACK
//	chalknos vrf prune NETDEVDIR...
//	chalknos vrf record-device SERVICE VRF
//	chalknos services NAME DIR [stop]
//	chalknos resolver vrfs-ready RESOLVERDIR NETWORKDDIR
//	chalknos render jool
//	chalknos nat64 apply DIR [stop]
//	chalknos diag nat64-sessions JOOL INSTANCE
//
// render renders an output from the documents on standard input into the directory $OUT; PORT is
// chalkd's TCP port, which the firewall accepts on the management interfaces. firewall load loads
// the rendered ruleset, or the fallback when there is none or nft refuses it. render networkd
// renders the networkd units with the VRFs' and the policy routes' own, with the networkd schemas
// of the directory SCHEMAS. vrf prune removes the VRFs and WireGuard devices that no .netdev of
// the NETDEVDIRs, in networkd's order, declares. vrf record-device keeps the index of the VRF's
// device in the unit's $RUNTIME_DIRECTORY, as a per-VRF service's ExecStartPre=. services runs the
// instances of the per-VRF service NAME, one per VRF of the configs its output rendered into DIR,
// and stops them all with stop. resolver vrfs-ready exits with 75 while a VRF of a resolver of
// RESOLVERDIR lacks the table its .netdev of NETWORKDDIR gives. nat64 apply brings Jool's
// instances, their namespaces and links and the routes to them to the output jool's files in DIR,
// and removes them all with stop. diag nat64-sessions prints a NAT64 instance's sessions.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/chalkos-dev/chalknos/pkg/derive"
	"github.com/chalkos-dev/chalknos/pkg/firewall"
	"github.com/chalkos-dev/chalknos/pkg/kernel"
	"github.com/chalkos-dev/chalknos/pkg/nat64"
	"github.com/chalkos-dev/chalknos/pkg/render"
	"github.com/chalkos-dev/chalknos/pkg/services"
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
  chalknos render unbound TRUSTANCHOR ZONEFILE
  chalknos firewall load RULESET FALLBACK
  chalknos vrf prune NETDEVDIR...
  chalknos vrf record-device SERVICE VRF
  chalknos services NAME DIR [stop]
  chalknos resolver vrfs-ready RESOLVERDIR NETWORKDDIR
  chalknos render jool
  chalknos nat64 apply DIR [stop]
  chalknos diag nat64-sessions JOOL INSTANCE`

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
	"unbound": func(args []string, in derive.Input, out string) error {
		if len(args) != 2 {
			return fmt.Errorf("%s", usage)
		}
		return render.Unbound(args[0], args[1], in, out)
	},
	"jool": func(args []string, in derive.Input, out string) error {
		if len(args) != 0 {
			return fmt.Errorf("%s", usage)
		}
		return render.Jool(in, out)
	},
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
// netDir holds the node's network devices, by name, each with its ifindex.
const netDir = "/sys/class/net"

func main() {
	err := run(os.Args[1:])
	if errors.Is(err, services.ErrNotReady) {
		os.Exit(services.NotReady)
	}
	if err != nil {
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
	case len(args) == 4 && args[0] == "vrf" && args[1] == "record-device":
		return services.RecordDevice(netDir, args[2], args[3], os.Getenv("RUNTIME_DIRECTORY"))
	case len(args) == 4 && args[0] == "resolver" && args[1] == "vrfs-ready":
		return services.ResolverVRFsReady(args[2], args[3], kernel.Links)
	case (len(args) == 3 || len(args) == 4 && args[3] == "stop") && args[0] == "nat64" && args[1] == "apply":
		h := &nat64.Host{Run: tool.ExecRunner{}, Dir: args[2], NetnsDir: "/run/netns", Links: kernel.Links, IPv4Addrs: kernel.IPv4Addrs, ProtocolRoutes: kernel.ProtocolRoutes}
		return h.Apply(context.Background(), len(args) == 4, os.Stderr)
	case len(args) == 4 && args[0] == "diag" && args[1] == "nat64-sessions":
		return nat64.Sessions(context.Background(), tool.ExecRunner{}, args[2], args[3], os.Stdout)
	case (len(args) == 3 || len(args) == 4 && args[3] == "stop") && args[0] == "services":
		s, ok := services.Registry[args[1]]
		if !ok {
			return fmt.Errorf("no per-VRF service %s\n%s", args[1], usage)
		}
		s.Dir = args[2]
		h := &services.Host{Run: tool.ExecRunner{}, NetDir: netDir, RunDir: "/run"}
		return h.RunServices(context.Background(), s, len(args) == 4)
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
