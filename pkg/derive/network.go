package derive

import (
	"maps"
	"net/netip"
	"regexp"
	"slices"
	"strings"

	"github.com/chalkos-dev/chalkos/pkg/outputs/render"
)

// The Network documents as the model reads them: their specs, and the links their [Match]
// sections name.

// networkDocs are the Network documents of in with their specs, in their order.
func networkDocs(in Input) ([]Named[map[string]any], error) {
	out := make([]Named[map[string]any], 0, len(in.Documents["Network"]))
	for _, d := range in.Documents["Network"] {
		doc, _ := d.(map[string]any)
		name, err := render.DocumentName("Network", doc)
		if err != nil {
			return nil, err
		}
		spec, _ := doc["spec"].(map[string]any)
		out = append(out, Named[map[string]any]{Name: name, Spec: spec})
	}
	return out, nil
}

// networkLinks are the interface names in the [Match] sections' Name= of the Network documents,
// sorted and once each, as matchLinks reads them.
func networkLinks(networks []Named[map[string]any]) []string {
	seen := map[string]bool{}
	for _, n := range networks {
		for _, l := range matchLinks(n.Spec) {
			seen[l] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// unitWhitespace are the characters systemd splits a value at, and strips around it.
const unitWhitespace = " \t\n\r"

// PlainInterface is an interface's name without a glob.
var PlainInterface = regexp.MustCompile(`^[A-Za-z0-9_.:@-]{1,15}$`)

// NetworkAddress is a static address that the Network document Network gives its links.
type NetworkAddress struct {
	Network string
	Prefix  netip.Prefix
}

// networkAddresses are the values of Address= in the [Network] and [Address] sections and of
// ServerAddress= in the [DHCPServer] section of the Network documents that parseAddrOrPrefix
// reads; others, such as an empty value, give none.
func networkAddresses(networks []Named[map[string]any]) []NetworkAddress {
	var out []NetworkAddress
	for _, n := range networks {
		for _, key := range []struct{ section, key string }{{"network", "address"}, {"address", "address"}, {"dhcpServer", "serverAddress"}} {
			for _, s := range render.OneOrMany(n.Spec[key.section]) {
				section, _ := s.(map[string]any)
				for _, v := range render.OneOrMany(section[key.key]) {
					if p, ok := parseAddrOrPrefix(v); ok {
						out = append(out, NetworkAddress{Network: n.Name, Prefix: p})
					}
				}
			}
		}
	}
	return out
}

// parseAddrOrPrefix reads a value of a unit that is an address, with or without a prefix length,
// once the whitespace around it goes; an address alone is a prefix of its full length.
func parseAddrOrPrefix(v any) (netip.Prefix, bool) {
	text, _ := v.(string)
	text = strings.Trim(text, unitWhitespace)
	if p, err := netip.ParsePrefix(text); err == nil {
		return p, true
	}
	a, err := netip.ParseAddr(text)
	if err != nil {
		return netip.Prefix{}, false
	}
	return netip.PrefixFrom(a, a.BitLen()), true
}

// vrfOfNetwork is the VRF of the links of the Network document named n.
func (m Model) vrfOfNetwork(n string) string {
	if vrf, ok := m.Membership.Networks[n]; ok {
		return vrf
	}
	return DefaultVRF
}
