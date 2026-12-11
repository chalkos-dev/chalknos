package derive

import (
	"strings"
	"testing"
)

// A virtual router's devices take the names vrrp4-<vrid> and vrrp6-<vrid> and the virtual MAC
// addresses of their families, and the VRF of the link; a device that takes a VRF's or a
// WireGuard's name is refused.
func TestVRRPRouters(t *testing.T) {
	vrrp := `{"interface": "eth2", "vrid": 7, "priority": 100, "preempt": true, "advertisementIntervalMs": 1000, "addresses": ["192.0.2.1/24", "2001:db8::1/64"]}`
	docs := wireGuardDocs(t, "default", nil, map[string][]any{"VRRP": {routerDoc(t, "VRRP", "lan", vrrp)}})
	m, err := Build(inputOf(docs))
	if err != nil {
		t.Fatal(err)
	}
	routers, err := m.VRRPRouters()
	if err != nil || len(routers) != 1 {
		t.Fatalf("VRRPRouters = %+v, %v", routers, err)
	}
	r := routers[0]
	if r.VRF != "tenant" || len(r.Devices) != 2 ||
		r.Devices[0].Name != "vrrp4-7" || r.Devices[0].MAC != "00:00:5e:00:01:07" || r.Devices[0].Addresses[0].String() != "192.0.2.1/24" ||
		r.Devices[1].Name != "vrrp6-7" || r.Devices[1].MAC != "00:00:5e:00:02:07" || r.Devices[1].Addresses[0].String() != "2001:db8::1/64" {
		t.Errorf("router = %+v", r)
	}

	clash := wireGuardDocs(t, "default", nil, map[string][]any{
		"VRRP":      {routerDoc(t, "VRRP", "lan", strings.Replace(vrrp, `"vrid": 7`, `"vrid": 1`, 1))},
		"WireGuard": {routerDoc(t, "WireGuard", "vrrp4-1", `{"listenPort": 51822, "addresses": ["fd00:f2::1/64"], "privateKey": {"secretRef": {"name": "wg", "key": "wg2"}}, "vrf": "default"}`)},
	})
	m, err = Build(inputOf(clash))
	if err != nil {
		t.Fatal(err)
	}
	const want = "the virtual router's device vrrp4-1 takes the name of a VRF or WireGuard vrrp4-1"
	if _, err := m.VRRPRouters(); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("error %v, want %q", err, want)
	}
}
