package status

import (
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// The routes of show ip route ospf json and show ipv6 route ospf6 json, recorded from FRR 10.7.1
// in the frr VM check: the peer's LAN prefix in each family, over the adjacency on veth0.
func TestParseOSPFRoutes(t *testing.T) {
	if _, err := ParseOSPFRoutes(nil); err == nil || !strings.Contains(err.Error(), "zebra did not answer") {
		t.Errorf("err of no answer = %v", err)
	}
	for file, want := range map[string]*OSPFRoute{
		"ospf-routes.json":  {Prefix: "198.18.0.0/24", Installed: true, Metric: 20, NextHops: []string{"192.0.2.2 on veth0"}},
		"ospf6-routes.json": {Prefix: "2001:db8:18::/64", Installed: true, Metric: 20, NextHops: []string{"fe80::9c5f:a0ff:fef2:99cc on veth0"}},
	} {
		data, err := os.ReadFile(filepath.Join("testdata", file))
		if err != nil {
			t.Fatal(err)
		}
		got, err := ParseOSPFRoutes(data)
		if err != nil || len(got) != 1 || !reflect.DeepEqual(got[0], want) {
			t.Errorf("%s: routes = %+v, %v; want %+v", file, got, err, want)
		}
	}
	if got, err := ParseOSPFRoutes([]byte("{}\n")); err != nil || len(got) != 0 {
		t.Errorf("routes without OSPF = %v, %v", got, err)
	}
}

func TestOSPFRoutesCommand(t *testing.T) {
	for _, c := range []struct {
		family string
		prefix netip.Prefix
		want   string
	}{
		{"ipv4", netip.Prefix{}, "show ip route ospf json"},
		{"ipv6", netip.MustParsePrefix("2001:db8::/32"), "show ipv6 route 2001:db8::/32 longer-prefixes ospf6 json"},
	} {
		if got := OSPFRoutesCommand(c.family, c.prefix); got != c.want {
			t.Errorf("OSPFRoutesCommand(%s, %v) = %q, want %q", c.family, c.prefix, got, c.want)
		}
	}
}
