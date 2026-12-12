package shaper

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/chalkos-dev/chalkos-router/pkg/derive"
	"github.com/chalkos-dev/chalkos/pkg/tool/tooltest"
)

// Apply creates a missing IFB device, puts CAKE on the link and, in ingress mode, on the device,
// redirects the link's ingress to the device, and records the link; a later Apply without it
// removes the link's CAKE and redirect, then the device.
func TestApply(t *testing.T) {
	state := filepath.Join(t.TempDir(), "applied.json")
	wan := Link{Interface: "wan0", Device: "ifb-wan", Upload: "40M", Download: "250M", Overhead: &derive.Overhead{Bytes: 18, MPU: 64, Compensation: "none"}, Diffserv: "diffserv4"}
	r := &tooltest.Runner{Rules: []tooltest.Rule{{Prefix: "ip link show dev ifb-wan", Err: errors.New("exit status 1")}}}
	if err := Apply(context.Background(), r, []Link{wan}, state); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"ip link show dev ifb-wan",
		"ip link add ifb-wan type ifb",
		"ip link set ifb-wan up",
		"tc qdisc replace dev wan0 root cake bandwidth 40Mbit diffserv4 nat dual-srchost overhead 18 mpu 64 noatm",
		"tc qdisc replace dev ifb-wan root cake bandwidth 250Mbit diffserv4 nat dual-dsthost overhead 18 mpu 64 noatm ingress",
		"tc qdisc replace dev wan0 handle ffff: ingress",
		"tc filter replace dev wan0 parent ffff: protocol all prio 1 handle 1 matchall action mirred egress redirect dev ifb-wan",
	}
	if !slices.Equal(r.Calls, want) {
		t.Errorf("calls = %q, want %q", r.Calls, want)
	}
	if links, err := Read(state); err != nil || len(links) != 1 || links[0].Device != "ifb-wan" {
		t.Errorf("state = %+v, %v", links, err)
	}

	r = &tooltest.Runner{}
	if err := Apply(context.Background(), r, nil, state); err != nil {
		t.Fatal(err)
	}
	want = []string{
		"tc qdisc del dev wan0 handle ffff: ingress",
		"tc qdisc del dev wan0 root",
		"ip link del ifb-wan",
	}
	if !slices.Equal(r.Calls, want) {
		t.Errorf("calls without the link = %q, want %q", r.Calls, want)
	}
	if data, _ := os.ReadFile(state); string(data) != "null" {
		t.Errorf("state = %s", data)
	}
}
