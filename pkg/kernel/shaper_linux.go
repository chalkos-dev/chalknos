package kernel

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
)

// ingress is the handle of a link's ingress queueing discipline, ffff:, which its filters take as
// their parent.
var ingress = netlink.MakeHandle(0xffff, 0)

// redirectPriority and redirectHandle mark the filter on a link's ingress that router-shaper owns:
// it finds, replaces and removes that filter alone, whatever its target, and leaves others'.
const (
	redirectPriority = 0xcafe
	redirectHandle   = 1
)

// Shaper sets and reads the redirects of shaped links to their IFB devices.
type Shaper struct{}

// Redirect gives the link an ingress queueing discipline and its owned matchall filter, whose
// mirred action redirects every packet to the device's egress, and does nothing while the link or
// the device is missing. A filter of another target, as of a device created again, is replaced:
// matchall takes no change of a filter in place.
func (Shaper) Redirect(link, device string) error {
	l, err := byName(link)
	if l == nil || err != nil {
		return err
	}
	d, err := byName(device)
	if d == nil || err != nil {
		return err
	}
	index := l.Attrs().Index
	// The ingress queueing discipline takes no change, so one that exists stays as it is.
	qdiscs, err := netlink.QdiscList(l)
	if err != nil {
		return fmt.Errorf("list the queueing disciplines: %w", err)
	}
	if !slices.ContainsFunc(qdiscs, func(q netlink.Qdisc) bool { return q.Type() == "ingress" }) {
		if err := netlink.QdiscAdd(&netlink.Ingress{QdiscAttrs: netlink.QdiscAttrs{LinkIndex: index, Handle: ingress, Parent: netlink.HANDLE_INGRESS}}); err != nil {
			return fmt.Errorf("add the ingress queueing discipline: %w", err)
		}
	}
	owned, target, err := ownedRedirect(l)
	if err != nil {
		return err
	}
	if owned != nil {
		if target == d.Attrs().Index {
			return nil
		}
		if err := netlink.FilterDel(owned); err != nil {
			return fmt.Errorf("remove the redirect to the device it had: %w", err)
		}
	}
	return netlink.FilterAdd(&netlink.MatchAll{
		FilterAttrs: netlink.FilterAttrs{LinkIndex: index, Parent: ingress, Priority: redirectPriority, Handle: redirectHandle, Protocol: unix.ETH_P_ALL},
		Actions:     []netlink.Action{netlink.NewMirredAction(d.Attrs().Index)},
	})
}

// Redirects are the links' owned redirects, by link, with the name of the device each redirects
// to, empty for one that is gone.
func (Shaper) Redirects() (map[string]string, error) {
	links, err := netlink.LinkList()
	if err != nil {
		return nil, fmt.Errorf("list the node's links: %w", err)
	}
	names := map[int]string{}
	for _, l := range links {
		names[l.Attrs().Index] = l.Attrs().Name
	}
	out := map[string]string{}
	for _, l := range links {
		owned, target, err := ownedRedirect(l)
		if err != nil {
			return nil, err
		}
		if owned != nil {
			out[l.Attrs().Name] = names[target]
		}
	}
	return out, nil
}

// Unredirect removes the link's owned redirect, and leaves its ingress queueing discipline, which
// networkd may have set too.
func (Shaper) Unredirect(link string) error {
	l, err := byName(link)
	if l == nil || err != nil {
		return err
	}
	owned, _, err := ownedRedirect(l)
	if owned == nil || err != nil {
		return err
	}
	return netlink.FilterDel(owned)
}

// ownedRedirect is the link's owned filter and the index of the device it redirects to; nil
// without one, as without an ingress queueing discipline.
func ownedRedirect(l netlink.Link) (*netlink.MatchAll, int, error) {
	filters, err := netlink.FilterList(l, ingress)
	if errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOENT) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, fmt.Errorf("list the filters of %s: %w", l.Attrs().Name, err)
	}
	for _, f := range filters {
		m, ok := f.(*netlink.MatchAll)
		if !ok || m.Priority != redirectPriority || m.Handle != redirectHandle {
			continue
		}
		for _, a := range m.Actions {
			if r, ok := a.(*netlink.MirredAction); ok && r.MirredAction == netlink.TCA_EGRESS_REDIR {
				return m, r.Ifindex, nil
			}
		}
		return m, 0, nil
	}
	return nil, 0, nil
}

// byName is the link of the name, nil while it is missing.
func byName(name string) (netlink.Link, error) {
	l, err := netlink.LinkByName(name)
	if _, ok := errors.AsType[netlink.LinkNotFoundError](err); ok {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the link %s: %w", name, err)
	}
	return l, nil
}

// WriteQdiscs prints the queueing disciplines of the links, with what each sent and dropped: a
// row per discipline, a link that is missing as such.
func WriteQdiscs(w io.Writer, names []string) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "LINK\tQDISC\tPARENT\tBYTES\tPACKETS\tDROPS\tOVERLIMITS\tBACKLOG")
	for _, name := range names {
		l, err := byName(name)
		if err != nil {
			return err
		}
		if l == nil {
			fmt.Fprintf(tw, "%s\t(missing)\n", name)
			continue
		}
		qdiscs, err := netlink.QdiscList(l)
		if err != nil {
			return fmt.Errorf("list the queueing disciplines of %s: %w", name, err)
		}
		for _, q := range qdiscs {
			a := q.Attrs()
			var bytes, packets uint64
			var drops, overlimits, backlog uint32
			if s := a.Statistics; s != nil {
				if s.Basic != nil {
					bytes, packets = s.Basic.Bytes, uint64(s.Basic.Packets)
				}
				if s.Queue != nil {
					drops, overlimits, backlog = s.Queue.Drops, s.Queue.Overlimits, s.Queue.Backlog
				}
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%d\t%d\t%d\t%d\n", name, q.Type(), strings.TrimSuffix(netlink.HandleStr(a.Parent), ":0"), bytes, packets, drops, overlimits, backlog)
		}
	}
	return tw.Flush()
}

// UnredirectTo removes the owned redirects of every link to the device, as before the device is
// deleted: a redirect to a deleted device drops every packet that arrives. A device that is
// missing has none.
func (Shaper) UnredirectTo(device string) error {
	d, err := byName(device)
	if d == nil || err != nil {
		return err
	}
	links, err := netlink.LinkList()
	if err != nil {
		return fmt.Errorf("list the node's links: %w", err)
	}
	for _, l := range links {
		owned, target, err := ownedRedirect(l)
		if err != nil {
			return err
		}
		if owned != nil && target == d.Attrs().Index {
			if err := netlink.FilterDel(owned); err != nil {
				return fmt.Errorf("remove the redirect of %s to %s: %w", l.Attrs().Name, device, err)
			}
		}
	}
	return nil
}
