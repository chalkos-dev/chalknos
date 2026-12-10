package derive

import (
	"errors"
	"fmt"

	"github.com/chalkos-dev/chalkos/pkg/outputs/render"
	"github.com/chalkos-dev/chalkos/pkg/refusals"
)

// OSPFLink is a link an OSPF instance runs on, with the settings of the interfaces' entry that
// names it.
type OSPFLink struct {
	Link string
	OSPFInterface
}

// OSPFLinks returns each OSPF document's links by name, in the order of its interfaces: a name,
// which stands for the link whether or not a Network names it, and the links of the document's VRF
// that a glob matches among those the Network documents name. It refuses each document at its
// first fault: an interface that matches a VRF's device, a name of another VRF's link, a glob that
// matches links of other VRFs alone, and a link that two entries match. It guards an interface
// that is no name or glob, which frr.conf and the firewall write unquoted.
func (d Model) OSPFLinks() (map[string][]OSPFLink, error) {
	out := map[string][]OSPFLink{}
	devices := d.Devices()
	var errs []error
	for _, o := range d.OSPF {
		links, err := d.ospfLinks(o, devices)
		if render.IsInternal(err) {
			return nil, render.Within("OSPF "+o.Name, err)
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		out[o.Name] = links
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return out, nil
}

// ospfLinks are the links of the OSPF document o, whose interfaces devices, the VRFs' devices,
// may not match: OSPF runs on no VRF's device, and the input hook sees it as the iifname of every
// packet from the VRF's links, so router-nftables would accept OSPF on all of them.
func (d Model) ospfLinks(o Named[OSPFSpec], devices []string) ([]OSPFLink, error) {
	vrf := VRFOf(o.Spec.VRF)
	var out []OSPFLink
	entryOf := map[string]int{}
	for i, in := range o.Spec.Interfaces {
		field := fmt.Sprintf("spec.interfaces[%d].name", i)
		if !InterfaceName.MatchString(in.Name) {
			return nil, render.InternalErrorf("interfaces: %q is no interface name or glob", in.Name)
		}
		if dev, ok := deviceMatch(in.Name, devices); ok {
			return nil, refusals.Errorf("OSPF", o.Name, field, "%s matches %s, the device of VRF %s", in.Name, dev, dev)
		}
		var links []string
		if isLiteral(in.Name) {
			linkIn, err := d.Membership.LinkVRF(in.Name)
			if err != nil {
				return nil, err
			}
			if linkIn != vrf {
				return nil, refusals.Errorf("OSPF", o.Name, field, "interface %s is in the VRF %s, not in the instance's VRF %s", in.Name, linkIn, vrf)
			}
			links = []string{in.Name}
		} else {
			other := 0
			for _, link := range d.Links {
				if !matchesGlob(in.Name, link) {
					continue
				}
				linkIn, err := d.Membership.LinkVRF(link)
				if err != nil {
					return nil, err
				}
				if linkIn != vrf {
					other++
					continue
				}
				links = append(links, link)
			}
			if len(links) == 0 && other > 0 {
				return nil, refusals.Errorf("OSPF", o.Name, field, "%s matches no link of VRF %s, only links of other VRFs", in.Name, vrf)
			}
		}
		for _, link := range links {
			if j, ok := entryOf[link]; ok {
				return nil, refusals.Errorf("OSPF", o.Name, field, "%s matches %s, which spec.interfaces[%d] names already; give each link one entry", in.Name, link, j)
			}
			entryOf[link] = i
			out = append(out, OSPFLink{Link: link, OSPFInterface: in})
		}
	}
	return out, nil
}
