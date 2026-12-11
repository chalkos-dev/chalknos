package render

import (
	"fmt"
	"slices"
	"strings"

	"github.com/chalkos-dev/chalkos-router/pkg/derive"
	frrrender "github.com/chalkos-dev/chalkos-router/pkg/frr/render"
	"github.com/chalkos-dev/chalkos/pkg/outputs/render"
)

const (
	// ospfKeyID is the key ID of an interface's key, in OSPFv2 and OSPFv3 alike.
	ospfKeyID = 1
	// ospfProfile holds the BFD timers of the default VRF's OSPF document; another VRF's profile
	// is ospfProfile-<vrf>, beside BGP's bfdProfile.
	ospfProfile = "ospf"
	// ospfMaximumPaths is the paths ospfd and ospf6d install at most by default, as FRR's build
	// does, which they leave out of their config.
	ospfMaximumPaths = 64
)

// An ospfDaemon is the daemon of one family and the words of its commands.
type ospfDaemon struct {
	family derive.Family
	// iface starts its interface commands, router enters its instance, and id starts its router
	// ID's command.
	iface, router, id string
}

// ospfDaemons are ospfd, OSPFv2 for IPv4, and ospf6d, OSPFv3 for IPv6, in the order frr.conf takes
// them.
var ospfDaemons = []ospfDaemon{
	{derive.IPv4, "ip ospf", "router ospf", "ospf"},
	{derive.IPv6, "ipv6 ospf6", "router ospf6", "ospf6"},
}

// family is what the instance carries of the daemon's family, nil for nothing.
func (in *ospfInstance) family(d ospfDaemon) *derive.OSPFFamily {
	if d.family == derive.IPv4 {
		return in.spec.Families.IPv4
	}
	return in.spec.Families.IPv6
}

// An ospfInstance is an OSPF document: the instance of one VRF and the links it runs on.
type ospfInstance struct {
	name, vrf string
	spec      derive.OSPFSpec
	links     []derive.OSPFLink
}

// profile is the BFD profile of the instance's timers.
func (in *ospfInstance) profile() string {
	if in.vrf == derive.DefaultVRF {
		return ospfProfile
	}
	return ospfProfile + "-" + in.vrf
}

// usesBFD reports whether a link of the instance has bfd.
func (in *ospfInstance) usesBFD() bool {
	return slices.ContainsFunc(in.links, func(l derive.OSPFLink) bool { return l.BFD })
}

// newOSPF takes the OSPF documents, the default VRF's first and the others by VRF, with the links
// Model.OSPFLinks expands. It trusts what chalkd checked before it renders, and guards with an
// internal error what frr.conf writes unquoted, which a value could add a command to: the VRF,
// the router ID, the areas, the keys' Secrets, and the sources and policies of the
// redistributions.
func newOSPF(m derive.Model, c *frr) ([]*ospfInstance, error) {
	links, err := m.OSPFLinks()
	if err != nil {
		return nil, err
	}
	var out []*ospfInstance
	for _, o := range m.OSPF {
		in := &ospfInstance{name: o.Name, vrf: derive.VRFOf(o.Spec.VRF), spec: o.Spec, links: links[o.Name]}
		if err := in.check(m, c); err != nil {
			return nil, render.Within("OSPF "+o.Name, err)
		}
		out = append(out, in)
	}
	slices.SortStableFunc(out, func(a, b *ospfInstance) int { return derive.CompareVRFs(a.vrf, b.vrf) })
	return out, nil
}

// redistributable are the sources a redistribution takes.
var redistributable = []string{"connected", "kernel", "bgp"}

func (in *ospfInstance) check(m derive.Model, c *frr) error {
	if in.vrf != derive.DefaultVRF {
		if _, err := render.MustGet(render.ByName(m.VRFs), "VRF", in.vrf); err != nil {
			return err
		}
	}
	if !in.spec.RouterID.Is4() {
		return render.InternalErrorf("routerID %s is no IPv4 address", in.spec.RouterID)
	}
	if p := in.spec.MaximumPaths; p < 1 || p > ospfMaximumPaths {
		return render.InternalErrorf("maximumPaths %d lies outside 1 to %d", p, ospfMaximumPaths)
	}
	for _, l := range in.links {
		if !derive.PlainInterface.MatchString(l.Link) {
			return render.InternalErrorf("interface %q is no interface name", l.Link)
		}
		if !l.Area.Is4() {
			return render.InternalErrorf("interface %s: area %s is no IPv4 address", l.Link, l.Area)
		}
		if l.Authentication != nil {
			if _, err := password(*l.Authentication); err != nil {
				return render.Within("interface "+l.Link, err)
			}
		}
	}
	for _, d := range ospfDaemons {
		f := in.family(d)
		if f == nil {
			continue
		}
		for _, r := range f.Redistribute {
			if !slices.Contains(redistributable, r.From) {
				return render.InternalErrorf("families.%s: redistribute from %q, which is none of %s", d.family, r.From, strings.Join(redistributable, ", "))
			}
			if r.Policy != nil {
				if err := c.policy(*r.Policy); err != nil {
					return render.Within(fmt.Sprintf("families.%s: redistribute from %s", d.family, r.From), err)
				}
			}
		}
		if o := f.DefaultOriginate; o != nil && *o != "always" && *o != "present" {
			return render.InternalErrorf("families.%s: defaultOriginate %q is neither always nor present", d.family, *o)
		}
	}
	return nil
}

// write renders the instance: per link its area, cost, network type, passivity, BFD and key in
// each family the instance carries, then the instance of each family with its router ID, its
// paths, its redistributions and its default route. A key is a placeholder,
// @secret_<secret>.<key>@, that frr.service fills in from its credentials.
func (in *ospfInstance) write(b *strings.Builder) {
	for _, l := range in.links {
		var key string
		if l.Authentication != nil {
			// check checked the credential.
			key, _ = password(*l.Authentication)
		}
		fmt.Fprintf(b, "interface %s\n", l.Link)
		for _, d := range ospfDaemons {
			if in.family(d) == nil {
				continue
			}
			fmt.Fprintf(b, " %s area %s\n", d.iface, l.Area)
			if l.Cost != nil {
				fmt.Fprintf(b, " %s cost %d\n", d.iface, *l.Cost)
			}
			if l.PointToPoint {
				fmt.Fprintf(b, " %s network point-to-point\n", d.iface)
			}
			if l.Passive {
				fmt.Fprintf(b, " %s passive\n", d.iface)
			}
			if l.BFD {
				fmt.Fprintf(b, " %s bfd\n %s bfd profile %s\n", d.iface, d.iface, in.profile())
			}
			switch {
			case key == "":
			case d.family == derive.IPv4:
				fmt.Fprintf(b, " ip ospf authentication message-digest\n ip ospf message-digest-key %d md5 %s\n", ospfKeyID, key)
			default:
				fmt.Fprintf(b, " ipv6 ospf6 authentication key-id %d hash-algo hmac-sha-256 key %s\n", ospfKeyID, key)
			}
		}
		b.WriteString("exit\n!\n")
	}
	for _, d := range ospfDaemons {
		f := in.family(d)
		if f == nil {
			continue
		}
		b.WriteString(d.router)
		if in.vrf != derive.DefaultVRF {
			b.WriteString(" vrf " + in.vrf)
		}
		fmt.Fprintf(b, "\n %s router-id %s\n", d.id, in.spec.RouterID)
		if in.spec.MaximumPaths != ospfMaximumPaths {
			fmt.Fprintf(b, " maximum-paths %d\n", in.spec.MaximumPaths)
		}
		for _, r := range f.Redistribute {
			line := " redistribute " + r.From
			if r.Policy != nil {
				line += " route-map " + policyPrefix + *r.Policy
			}
			b.WriteString(line + "\n")
		}
		switch o := f.DefaultOriginate; {
		case o == nil:
		case *o == "always":
			b.WriteString(" default-information originate always\n")
		default:
			b.WriteString(" default-information originate\n")
		}
		b.WriteString("exit\n!\n")
	}
}

// ospfBFD are the BFD profiles of the instances with a link of bfd, and their timers.
func ospfBFD(instances []*ospfInstance) ([]string, []frrrender.BFDTimers) {
	var names []string
	var timers []frrrender.BFDTimers
	for _, in := range instances {
		if in.usesBFD() {
			t := in.spec.BFD
			names = append(names, in.profile())
			timers = append(timers, frrrender.BFDTimers{ReceiveMs: t.ReceiveMs, TransmitMs: t.TransmitMs, Multiplier: t.Multiplier})
		}
	}
	return names, timers
}
