package derive

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"

	frrrender "github.com/chalkos-dev/chalknos/pkg/frr/render"
	"github.com/chalkos-dev/chalkos/pkg/outputs/render"
	"github.com/chalkos-dev/chalkos/pkg/refusals"
)

// PeerGroupPrefix starts the name of the peer group frr.conf gives each BGPPeer document, by
// which frr.service fills in its password and the router's hooks find the document of a session
// FRR reports.
const PeerGroupPrefix = frrrender.PeerGroupPrefix

// Session is a BGP session of a BGPPeer document: its neighbour as bgpd names it, the peer's
// address or, for a session on a link, the link's name.
type Session struct {
	Neighbour string
	OnLink    bool
}

// Sessions returns each BGPPeer's sessions by name: its address, its interface, or the links
// its globs match among those the Network documents name. A listen-range peer has none; its
// neighbours open them. It refuses each peer at its first fault, then any session or listen range
// that two peers share. It guards an interface that is none, which frr.conf and the firewall write
// unquoted.
func (m Model) Sessions() (map[string][]Session, error) {
	out := map[string][]Session{}
	var errs []error
	for _, p := range m.Peers {
		ss, err := m.sessions(p)
		if render.IsInternal(err) {
			return nil, render.Within("BGPPeer "+p.Name, err)
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		out[p.Name] = ss
	}
	// The peer that names each session, so two peers never name one.
	owner := map[string]string{}
	for _, p := range m.Peers {
		for _, s := range out[p.Name] {
			if other, ok := owner[s.Neighbour]; ok {
				errs = append(errs, refusals.Errorf("BGPPeer", p.Name, peerField(p.Spec), "BGPPeer %s and BGPPeer %s both name %s; give each session one peer", other, p.Name, s.Neighbour))
				continue
			}
			owner[s.Neighbour] = p.Name
		}
	}
	// bgpd refuses a listen range that overlaps another of its instance, which would fail the
	// whole config at the reload; the renderer refuses it first, at the field of the later peer.
	for i, p := range m.Peers {
		if p.Spec.Listen == nil {
			continue
		}
		r := p.Spec.Listen.Range.Masked()
		for _, q := range m.Peers[:i] {
			if q.Spec.Listen == nil || !q.Spec.Listen.Range.Overlaps(r) {
				continue
			}
			errs = append(errs, refusals.Errorf("BGPPeer", p.Name, "spec.listen.range", "the listen range %s of BGPPeer %s overlaps %s of BGPPeer %s; give each neighbour one peer", r, p.Name, q.Spec.Listen.Range.Masked(), q.Name))
			break
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return out, nil
}

// sessions are the sessions of the peer p.
func (m Model) sessions(p Named[PeerSpec]) ([]Session, error) {
	s := p.Spec
	switch {
	case s.Listen != nil:
		return nil, nil
	case s.Address != nil:
		return []Session{{Neighbour: s.Address.String()}}, nil
	case s.Interface != nil:
		if !PlainInterface.MatchString(*s.Interface) {
			return nil, render.InternalErrorf("interface %q is no interface name", *s.Interface)
		}
		return []Session{{Neighbour: *s.Interface, OnLink: true}}, nil
	}
	if len(s.Interfaces) == 0 {
		return nil, render.InternalErrorf("interfaces names no interface")
	}
	for _, glob := range s.Interfaces {
		if !InterfaceName.MatchString(glob) {
			return nil, render.InternalErrorf("interfaces: %q is no interface name or glob", glob)
		}
	}
	var out []Session
	for _, link := range m.Links {
		i := slices.IndexFunc(s.Interfaces, func(glob string) bool { return matchesGlob(glob, link) })
		if i < 0 {
			continue
		}
		// bgpd names a session on a link after its interface, and a line naming a link named like
		// an address would name either. The BGPPeer's rules refuse an interface named like an
		// address that the peer writes out; a glob's links are the model's to see.
		if _, err := netip.ParseAddr(link); err == nil {
			return nil, refusals.Errorf("BGPPeer", p.Name, fmt.Sprintf("spec.interfaces[%d]", i), "interface %q is an address, which FRR cannot tell from a neighbour's", link)
		}
		out = append(out, Session{Neighbour: link, OnLink: true})
	}
	return out, nil
}

// peerField is the field of a BGPPeer that names its sessions: address, interface or interfaces.
func peerField(s PeerSpec) string {
	switch {
	case s.Address != nil:
		return "spec.address"
	case s.Interface != nil:
		return "spec.interface"
	}
	return "spec.interfaces"
}
