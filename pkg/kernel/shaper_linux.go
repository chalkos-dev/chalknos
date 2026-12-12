package kernel

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
)

// ingress is the handle of a link's ingress queueing discipline, ffff:, which its filters take as
// their parent.
var ingress = netlink.MakeHandle(0xffff, 0)

// redirectPriority and redirectHandle name the filter of a shaped link's ingress, so a
// replacement finds it.
const (
	redirectPriority = 1
	redirectHandle   = 1
)

// Shaper sets and reads the redirects of shaped links to their IFB devices.
type Shaper struct{}

// Redirect gives the link an ingress queueing discipline and a matchall filter on it whose mirred
// action redirects every packet to the device's egress, and does nothing while the link or the
// device is missing.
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
	if err := netlink.QdiscReplace(&netlink.Ingress{QdiscAttrs: netlink.QdiscAttrs{LinkIndex: index, Handle: ingress, Parent: netlink.HANDLE_INGRESS}}); err != nil {
		return fmt.Errorf("add the ingress queueing discipline: %w", err)
	}
	return netlink.FilterReplace(&netlink.MatchAll{
		FilterAttrs: netlink.FilterAttrs{LinkIndex: index, Parent: ingress, Priority: redirectPriority, Handle: redirectHandle, Protocol: unix.ETH_P_ALL},
		Actions:     []netlink.Action{netlink.NewMirredAction(d.Attrs().Index)},
	})
}

// Redirects are the links' redirects of a matchall filter on their ingress to another device,
// by link.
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
		filters, err := netlink.FilterList(l, ingress)
		if err != nil {
			// A link without an ingress queueing discipline has no filters there.
			continue
		}
		for _, f := range filters {
			if m, ok := f.(*netlink.MatchAll); ok {
				for _, a := range m.Actions {
					if r, ok := a.(*netlink.MirredAction); ok && r.MirredAction == netlink.TCA_EGRESS_REDIR {
						out[l.Attrs().Name] = names[r.Ifindex]
					}
				}
			}
		}
	}
	return out, nil
}

// Unredirect removes the link's redirect, the filter Redirect sets, and leaves its ingress queueing
// discipline, which networkd may have set too.
func (Shaper) Unredirect(link, _ string) error {
	l, err := byName(link)
	if l == nil || err != nil {
		return err
	}
	return netlink.FilterDel(&netlink.MatchAll{FilterAttrs: netlink.FilterAttrs{LinkIndex: l.Attrs().Index, Parent: ingress, Priority: redirectPriority, Handle: redirectHandle, Protocol: unix.ETH_P_ALL}})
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
