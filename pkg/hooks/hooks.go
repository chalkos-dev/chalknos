// Package hooks holds the router flavor's hooks, which cmd/chalknos-hooks serves: the router's
// facts, its status in the display schema, its routes, and whether its BGP sessions are up. They
// read FRR through vtysh and the kernel through netlink, as the router's daemons hold the state,
// with no service of the flavor's own in between.
package hooks

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/chalkos-dev/chalknos/pkg/frr/status"
	"github.com/chalkos-dev/chalknos/pkg/kernel"
	"github.com/chalkos-dev/chalkos/pkg/hook"
	"github.com/chalkos-dev/chalkos/pkg/hook/display"
	"github.com/chalkos-dev/chalkos/pkg/tool"
)

// Options are where the hooks read the router's state.
type Options struct {
	// Run runs vtysh.
	Run tool.Runner
	// Vtysh is FRR's vtysh; empty on an image that runs no FRR, whose hooks ask FRR nothing.
	Vtysh string
	// KernelRoutes lists the kernel's routes the filter keeps, at most limit of them; nil reads
	// them through netlink.
	KernelRoutes func(f kernel.Filter, limit int) ([]*kernel.KernelRoute, error)
}

// Hooks are the router's hooks.
type Hooks struct{ o Options }

// New is the router's hooks of o.
func New(o Options) *Hooks {
	if o.KernelRoutes == nil {
		o.KernelRoutes = kernel.KernelRoutes
	}
	return &Hooks{o: o}
}

// Reasons a hook denies with.
const (
	// PeerDown: a BGP session is not established.
	PeerDown = "PEER_DOWN"
	// BadArgs: the arguments ask for what the router does not have.
	BadArgs = "BAD_ARGS"
)

// retryAfter is how long a caller waits before asking again when FRR did not answer.
const retryAfter = 2 * time.Second

// Handlers are the hooks, by name.
func (h *Hooks) Handlers() []hook.Handler {
	return []hook.Handler{
		hook.Read("facts", h.Facts),
		hook.Read("status", h.Status),
		hook.Read("routes", h.Routes, hook.Reasons(BadArgs)),
		hook.Read("routing", h.Routing, hook.Reasons(PeerDown)),
	}
}

// peers are the router's BGP sessions; nil without FRR.
func (h *Hooks) peers(ctx context.Context) ([]*status.Peer, error) {
	if h.o.Vtysh == "" {
		return nil, nil
	}
	return status.ReadPeers(ctx, h.o.Run, h.o.Vtysh)
}

// Facts are what the orchestration reads of a router.
type Facts struct {
	// BGP tells whether the image runs FRR.
	BGP bool `json:"bgp"`
	// Peers are the BGP sessions.
	Peers []PeerFact `json:"peers"`
}

// PeerFact is a BGP session as the facts give it.
type PeerFact struct {
	VRF         string `json:"vrf"`
	Name        string `json:"name"`
	Neighbor    string `json:"neighbor"`
	State       string `json:"state"`
	Established bool   `json:"established"`
}

// Facts reads the router's BGP sessions. While FRR does not answer, it answers RETRY.
func (h *Hooks) Facts(ctx context.Context, _ hook.Call, _ hook.None) hook.Result[Facts] {
	peers, err := h.peers(ctx)
	if err != nil {
		return hook.Retry[Facts](retryAfter, "FRR did not answer: %v", err)
	}
	f := Facts{BGP: h.o.Vtysh != "", Peers: []PeerFact{}}
	for _, p := range peers {
		f.Peers = append(f.Peers, PeerFact{VRF: p.VRF, Name: p.Name, Neighbor: p.Neighbor, State: p.State, Established: p.State == "Established"})
	}
	return hook.OK(f, "%d BGP sessions, %d established", len(f.Peers), established(peers))
}

func established(peers []*status.Peer) int {
	n := 0
	for _, p := range peers {
		if p.State == "Established" {
			n++
		}
	}
	return n
}

// Status is the router's section of a node's status: its BGP sessions, a problem while one is not
// established. An image without FRR, or a router without sessions, shows none.
func (h *Hooks) Status(ctx context.Context, _ hook.Call, _ hook.None) hook.Result[display.Status] {
	s := display.Status{Blocks: []display.Block{}}
	peers, err := h.peers(ctx)
	switch {
	case err != nil:
		s.Blocks = append(s.Blocks, display.Block{Line: "bgp: unknown: " + err.Error(), Problem: true})
	case len(peers) > 0:
		t := &display.Table{Columns: []string{"VRF", "PEER", "NEIGHBOR", "STATE", "UP", "RECEIVED", "SENT", "BFD"}}
		for _, p := range peers {
			up := "-"
			if p.State == "Established" {
				up = (time.Duration(p.UptimeSeconds) * time.Second).String()
			}
			t.Rows = append(t.Rows, []string{p.VRF, p.Name, p.Neighbor, p.State, up,
				strconv.FormatUint(uint64(p.PrefixesReceived), 10), strconv.FormatUint(uint64(p.PrefixesSent), 10), cmp.Or(p.BFD, "-")})
		}
		s.Blocks = append(s.Blocks, display.Block{Line: "bgp:", Table: t, Problem: established(peers) < len(peers)})
	}
	return hook.OK(s, "")
}

// RoutesArgs are what routes lists: the kernel's routes or BGP's selected paths, within a prefix,
// and for the kernel's of a protocol and a table.
type RoutesArgs struct {
	// Source is kernel, for the kernel's routing tables, or bgp, for the paths BGP selected.
	Source string `json:"source"`
	// Prefix keeps the routes within it; empty keeps all.
	Prefix string `json:"prefix"`
	// Protocol keeps the kernel's routes of the protocol, such as kernel, static, ra, dhcp or bgp;
	// empty keeps all.
	Protocol string `json:"protocol"`
	// Table is main, local, default, all or a table's number; empty for main.
	Table string `json:"table"`
}

// RoutesFacts are the routes, a row each, as an operation's table prints them.
type RoutesFacts struct {
	Routes []map[string]string `json:"routes"`
}

// routesLimit bounds the routes one call lists.
const routesLimit = 10000

// Routes lists the kernel's routes or BGP's selected paths that args keep, at most routesLimit of
// them; the message says when it cut the list.
func (h *Hooks) Routes(ctx context.Context, _ hook.Call, a RoutesArgs) hook.Result[RoutesFacts] {
	f, err := kernel.NewFilter(a.Prefix, a.Protocol, a.Table)
	if err != nil {
		return hook.Denied[RoutesFacts](BadArgs, "%v", err)
	}
	out := RoutesFacts{Routes: []map[string]string{}}
	switch a.Source {
	case "kernel":
		routes, err := h.o.KernelRoutes(f, routesLimit)
		if err != nil {
			return hook.Retry[RoutesFacts](retryAfter, "%v", err)
		}
		for _, r := range routes {
			var hops []string
			for _, n := range r.NextHops {
				hops = append(hops, nextHop(n))
			}
			out.Routes = append(out.Routes, map[string]string{
				"destination": r.Destination, "type": r.Type, "protocol": r.Protocol,
				"table": strconv.FormatUint(uint64(r.Table), 10), "metric": strconv.FormatUint(uint64(r.Metric), 10),
				"nextHops": cmp.Or(strings.Join(hops, ", "), "-"),
			})
		}
	case "bgp":
		if h.o.Vtysh == "" {
			return hook.OK(out, "the image runs no BGP")
		}
		paths, err := h.bgpRoutes(ctx, f)
		if err != nil {
			return hook.Retry[RoutesFacts](retryAfter, "FRR did not answer: %v", err)
		}
		for _, p := range paths {
			if len(out.Routes) == routesLimit {
				break
			}
			best, pref := "", "-"
			if p.Best {
				best = "*"
			}
			if p.LocalPref != nil {
				pref = strconv.FormatUint(uint64(*p.LocalPref), 10)
			}
			out.Routes = append(out.Routes, map[string]string{
				"prefix": p.Prefix, "best": best, "asPath": cmp.Or(p.ASPath, "-"), "peer": cmp.Or(p.Peer, "local"),
				"nextHops": cmp.Or(strings.Join(p.NextHops, ", "), "-"), "localPref": pref,
				"med": strconv.FormatUint(uint64(p.MED), 10), "communities": cmp.Or(strings.Join(p.Communities, " "), "-"),
			})
		}
	default:
		return hook.Denied[RoutesFacts](BadArgs, "source %q is neither kernel nor bgp", a.Source)
	}
	if len(out.Routes) == routesLimit {
		return hook.OK(out, "the first %d routes alone; give a narrower prefix to see the rest", routesLimit)
	}
	return hook.OK(out, "%d routes", len(out.Routes))
}

// bgpRoutes are BGP's selected paths of the default VRF within the filter's prefix, of each
// family the filter keeps.
func (h *Hooks) bgpRoutes(ctx context.Context, f kernel.Filter) ([]*status.BGPRoute, error) {
	var all []*status.BGPRoute
	for _, family := range f.Families() {
		out, err := status.Query(ctx, h.o.Run, h.o.Vtysh, status.RoutesCommand("", family, f.Prefix()))
		if err != nil {
			return nil, err
		}
		routes, err := status.ParseRoutes(out)
		if err != nil {
			return nil, err
		}
		for _, r := range routes {
			if f.Within(r.Prefix) {
				all = append(all, r)
			}
		}
	}
	return all, nil
}

// nextHop is a kernel route's next hop as routes prints it: the gateway on the interface, with
// its weight among several.
func nextHop(h *kernel.NextHop) string {
	s := h.Interface
	if h.Gateway != "" {
		s = h.Gateway + " on " + h.Interface
	}
	if h.Weight > 0 {
		s += fmt.Sprintf(" (weight %d)", h.Weight)
	}
	return s
}

// Routing answers OK while every BGP session of a named neighbour is established, and DENIED
// PEER_DOWN with those that are not. A router without FRR or sessions routes as its kernel does,
// and passes.
func (h *Hooks) Routing(ctx context.Context, _ hook.Call, _ hook.None) hook.Result[hook.None] {
	peers, err := h.peers(ctx)
	if err != nil {
		return hook.Retry[hook.None](retryAfter, "FRR did not answer: %v", err)
	}
	var down []string
	for _, p := range peers {
		if p.State != "Established" {
			down = append(down, fmt.Sprintf("%s (%s) %s", p.Name, p.Neighbor, p.State))
		}
	}
	slices.Sort(down)
	if len(down) > 0 {
		return hook.Denied[hook.None](PeerDown, "BGP sessions not established: %s", strings.Join(down, ", "))
	}
	return hook.OK(hook.None{}, "%d BGP sessions established", len(peers))
}
