package render

import (
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/chalkos-dev/chalkos-router/pkg/derive"
	"github.com/chalkos-dev/chalkos/pkg/outputs/render"
	"github.com/chalkos-dev/chalkos/pkg/refusals"
)

// ConntrackdFile is the config file the output conntrackd renders.
const ConntrackdFile = "conntrackd.conf"

// conntrackdPort is the UDP port conntrackd synchronises over, which the firewall opens on the
// link from the other router.
const conntrackdPort = "3780"

// Conntrackd writes conntrackd's config of the ConntrackSync document to out/conntrackd.conf:
// FTFW over UDP on the link, from the link's address in the other router's network to the other
// router, which writes the connections into its kernel's table at once, as nothing tells it when it
// takes them over, and asks for the other's whole table when it starts. The connections whose
// original or reply source is one of the router's static or virtual addresses, a link-local, a
// multicast or the broadcast address stay out, as no other router takes them over or each router
// tracks them itself; those of an address from DHCP or router advertisements go along. Without a
// ConntrackSync it writes nothing.
func Conntrackd(in derive.Input, out string) error {
	d, err := derive.Build(in)
	if err != nil {
		return err
	}
	if len(d.ConntrackSyncs) == 0 {
		return nil
	}
	s := d.ConntrackSyncs[0]
	own, err := syncAddress(d, s)
	if err != nil {
		return err
	}
	family := "IPv4"
	if own.Is6() {
		family = "IPv6"
	}
	var b strings.Builder
	b.WriteString("# conntrackd's config, rendered by chalkos-router render conntrackd.\n")
	b.WriteString("Sync {\n\tMode FTFW {\n\t\tDisableExternalCache yes\n\t\tStartupResync yes\n\t}\n")
	fmt.Fprintf(&b, "\tUDP {\n\t\t%s_address %s\n\t\t%s_Destination_Address %s\n\t\tPort %s\n\t\tInterface %s\n\t\tChecksum yes\n\t}\n}\n",
		family, own, family, s.Spec.Peer, conntrackdPort, s.Spec.Interface)
	b.WriteString("General {\n\tSystemd yes\n\tSyslog yes\n\tLockFile /run/conntrackd/lock\n\tUNIX {\n\t\tPath /run/conntrackd/ctl\n\t}\n")
	b.WriteString("\tFilter From Kernelspace {\n\t\tAddress Ignore {\n")
	for _, p := range ignored(d) {
		f := "IPv4"
		if p.Addr().Is6() {
			f = "IPv6"
		}
		a := p.String()
		if p.IsSingleIP() {
			a = p.Addr().String()
		}
		fmt.Fprintf(&b, "\t\t\t%s_address %s\n", f, a)
	}
	b.WriteString("\t\t}\n\t}\n}\n")
	return os.WriteFile(filepath.Join(out, ConntrackdFile), []byte(b.String()), 0o644)
}

// syncAddress is the router's address on the ConntrackSync's link in the other router's network,
// from its link's Network, or from the WireGuard of the link's name. It refuses a link whose name conntrackd reads as another word, a link of
// a VRF, a link no Network picks or whose Network's other [Match] keys may not match it, one whose
// Network gives it no such address or more than one, which the kernel may send from, and a peer of
// a network's or broadcast address. It guards a link that is no interface name, which the config
// writes unquoted.
func syncAddress(d derive.Model, s derive.Named[derive.ConntrackSyncSpec]) (netip.Addr, error) {
	link, peer := s.Spec.Interface, s.Spec.Peer
	if !derive.PlainInterface.MatchString(link) {
		return netip.Addr{}, render.InternalErrorf("ConntrackSync %s: its interface %q is no interface name", s.Name, link)
	}
	if !conntrackdName(link) {
		return netip.Addr{}, refusals.Errorf("ConntrackSync", s.Name, "spec.interface", "conntrackd reads %s as another word than a link's name; synchronise over a link whose name starts with a letter, holds letters, digits, '.', '-' and '_' alone, and is no word of conntrackd's config", link)
	}
	vrf, err := d.Membership.LinkVRF(link)
	if err != nil {
		return netip.Addr{}, err
	}
	if vrf != derive.DefaultVRF {
		return netip.Addr{}, refusals.Errorf("ConntrackSync", s.Name, "spec.interface", "%s is a link of VRF %s, while conntrackd synchronises in the default VRF; give a link of the default VRF", link, vrf)
	}
	// A WireGuard's addresses are its own; a link's come from the Network networkd picks for it.
	var given, where string
	var addresses []netip.Prefix
	if i := slices.IndexFunc(d.WireGuards, func(w derive.Named[derive.WireGuardSpec]) bool { return w.Name == link }); i >= 0 {
		given, where, addresses = "WireGuard "+link, "has", d.WireGuards[i].Spec.Addresses
	} else {
		units, err := d.Units()
		if err != nil {
			return netip.Addr{}, err
		}
		cs := derive.Candidates(units, link)
		switch {
		case len(cs) == 0:
			return netip.Addr{}, refusals.Errorf("ConntrackSync", s.Name, "spec.interface", "no Network matches %s, whose Network gives it its address; give the link a Network", link)
		case cs[0].Narrowed:
			return netip.Addr{}, refusals.Errorf("Network", cs[0].Name, "spec.match", "networkd picks Network %s for %s, the link of ConntrackSync %s, only if its other [Match] keys match it; give the link a Network that matches it by Name= alone", cs[0].Name, link, s.Name)
		}
		given, where = "Network "+cs[0].Name, "gives "+link
		for _, a := range d.Addresses {
			if a.Network == cs[0].Name {
				addresses = append(addresses, a.Prefix)
			}
		}
	}
	var own []netip.Prefix
	for _, a := range addresses {
		if a.Contains(peer) && a.Addr() != peer {
			own = append(own, a)
		}
	}
	switch {
	case len(own) == 0:
		return netip.Addr{}, refusals.Errorf("ConntrackSync", s.Name, "spec.peer", "%s %s no address in the network of %s; give the link one", given, where, peer)
	case len(own) > 1:
		return netip.Addr{}, refusals.Errorf("ConntrackSync", s.Name, "spec.peer", "%s %s more than one address in the network of %s, and the kernel may send from another than conntrackd listens on; give the link one", given, where, peer)
	case !hostOf(own[0], peer):
		return netip.Addr{}, refusals.Errorf("ConntrackSync", s.Name, "spec.peer", "%s is the network or broadcast address of %s; give the other router's address", peer, own[0].Masked())
	}
	return own[0].Addr(), nil
}

// hostOf reports whether a is a host's address of the network p: neither an IPv4 network's
// address nor its broadcast address, which a network of 31 or 32 bits has none of.
func hostOf(p netip.Prefix, a netip.Addr) bool {
	if !a.Is4() || p.Bits() >= 31 {
		return true
	}
	b := a.As4()
	n := p.Masked().Addr().As4()
	host := uint32(1)<<(32-p.Bits()) - 1
	v := uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
	base := uint32(n[0])<<24 | uint32(n[1])<<16 | uint32(n[2])<<8 | uint32(n[3])
	return v != base && v != base|host
}

// ignoredRanges are the sources conntrackd leaves out besides the router's own addresses: IPv6
// link-local ones, such as OSPFv3's, VRRP's and BGP's unnumbered sessions, and multicast and
// IPv4 broadcast, whose flows each router of a link sees and tracks itself, as DHCP's.
var ignoredRanges = []netip.Prefix{
	netip.MustParsePrefix("224.0.0.0/4"),
	netip.MustParsePrefix("255.255.255.255/32"),
	netip.MustParsePrefix("fe80::/10"),
	netip.MustParsePrefix("ff00::/8"),
}

// ignored are the sources whose connections conntrackd leaves out, sorted, once each: the loopback
// addresses, the static addresses of the router's links and WireGuards, the virtual routers'
// addresses, which only the master holds, and ignoredRanges.
func ignored(d derive.Model) []netip.Prefix {
	out := append([]netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("::1/128")}, ignoredRanges...)
	for _, a := range d.Addresses {
		out = append(out, netip.PrefixFrom(a.Prefix.Addr(), a.Prefix.Addr().BitLen()))
	}
	for _, w := range d.WireGuards {
		for _, a := range w.Spec.Addresses {
			out = append(out, netip.PrefixFrom(a.Addr(), a.Addr().BitLen()))
		}
	}
	for _, v := range d.VRRP {
		for _, a := range v.Spec.Addresses {
			out = append(out, netip.PrefixFrom(a.Addr(), a.Addr().BitLen()))
		}
	}
	slices.SortFunc(out, func(a, b netip.Prefix) int {
		if c := a.Addr().Compare(b.Addr()); c != 0 {
			return c
		}
		return a.Bits() - b.Bits()
	})
	return slices.Compact(out)
}

// conntrackdWord matches a name of conntrackd's grammar: a letter, then letters, digits, '.', '-'
// and '_'.
var conntrackdWord = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._-]*$`)

// conntrackdHex matches what conntrackd's lexer reads as an IPv6 address before a name, its rule
// coming first: one to four hex digits.
var conntrackdHex = regexp.MustCompile(`^[0-9A-Fa-f]{1,4}$`)

// conntrackdKeywords are the words of conntrackd 1.4's lexer (read_config_lex.l) that it reads as
// no name: its keywords, and the values it reads in any case.
var conntrackdKeywords = strings.Fields(`UNIX IPv4_address IPv6_address IPv4_Destination_Address
	IPv6_Destination_Address IPv4_interface IPv6_interface Interface Multicast UDP TCP HashSize
	RefreshTime CacheTimeout CommitTimeout HashLimit Path Backlog Group Port LogFile Syslog LockFile
	General Sync Stats SocketBufferSize SocketBufferSizeMaxGrown SocketBufferSizeMaxGrowth
	NetlinkBufferSize NetlinkBufferSizeMaxGrowth Mode ResendQueueSize Checksum ACKWindowSize for
	SYN_SENT SYN_RECV ESTABLISHED FIN_WAIT CLOSE_WAIT LAST_ACK TIME_WAIT CLOSE CLOSED LISTEN
	SndSocketBuffer RcvSocketBuffer Filter Protocol Address State Accept Ignore PurgeTimeout From
	Userspace Kernelspace EventIterationLimit Default PollSecs NetlinkOverrunResync Nice Scheduler
	Type Priority NetlinkEventsReliable DisableInternalCache DisableExternalCache Options
	TCPWindowTracking ExpectationSync ErrorQueueLength Helper QueueNum QueueLen Policy ExpectMax
	ExpectTimeout Systemd StartupResync Setup`)

// conntrackdValues are the words conntrackd's lexer reads as values, whatever their case.
var conntrackdValues = []string{"on", "off", "yes", "no", "persistent", "nack", "alarm", "ftfw", "notrack"}

// conntrackdName reports whether conntrackd's config reads the link's name as a name.
func conntrackdName(link string) bool {
	return conntrackdWord.MatchString(link) && !conntrackdHex.MatchString(link) && !slices.Contains(conntrackdKeywords, link) &&
		!slices.Contains(conntrackdValues, strings.ToLower(link))
}
