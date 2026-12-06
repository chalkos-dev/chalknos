package derive

import (
	"net/netip"
	"slices"

	"github.com/chalkos-dev/chalkos/pkg/outputs/render"
)

// nat64Lengths are the lengths RFC 6052 gives a NAT64 prefix.
var nat64Lengths = []int{32, 40, 48, 56, 64, 96}

// NAT64Prefix is the NAT64 or DNS64 prefix p, masked. It guards what Jool's module or Unbound
// refuses: no IPv6 range, a length other than RFC 6052's, and bits 64 to 71 set. The rules refuse
// those first.
func NAT64Prefix(p netip.Prefix) (netip.Prefix, error) {
	if !p.Addr().Is6() || !slices.Contains(nat64Lengths, p.Bits()) || p.Masked().Addr().As16()[8] != 0 {
		return netip.Prefix{}, render.InternalErrorf("the prefix %s is no IPv6 range of 32, 40, 48, 56, 64 or 96 bits whose bits 64 to 71 are zero", p)
	}
	return p.Masked(), nil
}
