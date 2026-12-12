package hooks

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/chalkos-dev/chalkos-router/pkg/derive"
	"github.com/chalkos-dev/chalkos-router/pkg/dhcp"
	"github.com/chalkos-dev/chalkos-router/pkg/services"
	"github.com/chalkos-dev/chalkos/pkg/hook/display"
	"github.com/chalkos-dev/chalkos/pkg/tool"
)

// keaAskTimeout bounds the question to each DHCP server, so that the status comes in time.
const keaAskTimeout = 2 * time.Second

// dhcpBlock is the status of the DHCP servers whose configs the output kea rendered, DHCPv4's
// before DHCPv6's, each family's by VRF: a row per subnet with the addresses it leased of its
// pools and the prefixes it delegated of those it may, as Kea counts them. A server that does not
// answer is a problem, and its subnets' counts are unknown. A server whose gate is closed, as on a
// virtual router's backup, does not run and is on standby, which is no problem. An image without
// DHCP, or a router without subnets, shows none.
func (h *Hooks) dhcpBlock(ctx context.Context) (display.Block, bool) {
	if h.o.KeaDir == "" {
		return display.Block{}, false
	}
	entries, err := os.ReadDir(h.o.KeaDir)
	if errors.Is(err, fs.ErrNotExist) {
		return display.Block{}, false
	}
	if err != nil {
		return display.Block{Line: "dhcp: unknown: " + err.Error(), Problem: true}, true
	}
	t := &display.Table{Columns: []string{"VRF", "FAMILY", "SUBNET", "RANGE", "LEASED", "DELEGATED"}}
	problem := false
	for _, svc := range []services.Service{services.Kea4, services.Kea6} {
		var vrfs []string
		for _, e := range entries {
			if vrf, ok := svc.VRFOfFile(e.Name()); ok && services.ShortName.MatchString(vrf) {
				vrfs = append(vrfs, vrf)
			}
		}
		slices.SortFunc(vrfs, derive.CompareVRFs)
		family := "ipv4"
		if svc == services.Kea6 {
			family = "ipv6"
		}
		for _, vrf := range vrfs {
			data, err := os.ReadFile(filepath.Join(h.o.KeaDir, svc.File(vrf)))
			var subnets []dhcp.KeaSubnet
			if err == nil {
				subnets, err = dhcp.ParseKeaSubnets(data)
			}
			if err != nil {
				return display.Block{Line: fmt.Sprintf("dhcp: unknown: %s: %v", svc.File(vrf), err), Problem: true}, true
			}
			if !services.GateOpen(h.o.NetDir, filepath.Join(h.o.KeaDir, svc.Gate(vrf))) {
				for _, sub := range subnets {
					t.Rows = append(t.Rows, []string{vrf, family, sub.Name, sub.Subnet, "standby", "-"})
				}
				continue
			}
			leases, err := h.keaLeases(ctx, svc, vrf)
			problem = problem || err != nil
			for _, sub := range subnets {
				leased, delegated := "unknown", "unknown"
				if err == nil {
					l := leases[sub.ID]
					leased, delegated = count(l.Assigned, l.Total), "-"
					if family == "ipv6" {
						delegated = count(l.Delegated, l.Delegable)
					}
				}
				t.Rows = append(t.Rows, []string{vrf, family, sub.Name, sub.Subnet, leased, delegated})
			}
		}
	}
	if len(t.Rows) == 0 {
		return display.Block{}, false
	}
	return display.Block{Line: "dhcp:", Table: t, Problem: problem}, true
}

// keaLeases asks the server of svc and vrf for its subnets' counts.
func (h *Hooks) keaLeases(ctx context.Context, svc services.Service, vrf string) (map[uint32]dhcp.KeaLeases, error) {
	ctx, cancel := context.WithTimeout(ctx, keaAskTimeout)
	defer cancel()
	args, err := dhcp.KeaAsk(ctx, svc.KeaSocket(h.o.RunDir, vrf), "statistic-get-all")
	if err != nil {
		return nil, err
	}
	return dhcp.ParseKeaStatistics(args)
}

// count is n of total, as n/total.
func count(n, total uint64) string {
	return strconv.FormatUint(n, 10) + "/" + strconv.FormatUint(total, 10)
}

// relayBlock is the state of the DHCP relay of each VRF whose config the output dhcp-relay
// rendered, the default VRF's first, then by VRF: its unit's state, which systemd gives. A relay
// whose unit is not active is a problem. An image without relays, or a router without relays,
// shows none.
func (h *Hooks) relayBlock(ctx context.Context) (display.Block, bool) {
	if h.o.RelayDir == "" {
		return display.Block{}, false
	}
	entries, err := os.ReadDir(h.o.RelayDir)
	if errors.Is(err, fs.ErrNotExist) {
		return display.Block{}, false
	}
	if err != nil {
		return display.Block{Line: "dhcp-relay: unknown: " + err.Error(), Problem: true}, true
	}
	var vrfs []string
	for _, e := range entries {
		if vrf, ok := services.Relay.VRFOfFile(e.Name()); ok && services.ShortName.MatchString(vrf) {
			vrfs = append(vrfs, vrf)
		}
	}
	if len(vrfs) == 0 {
		return display.Block{}, false
	}
	slices.SortFunc(vrfs, derive.CompareVRFs)
	t := &display.Table{Columns: []string{"VRF", "STATE"}}
	problem := false
	for _, vrf := range vrfs {
		out, err := tool.Run(ctx, h.o.Run, h.o.Systemctl, "show", "--property=ActiveState", "--value", services.Relay.Unit(vrf))
		state := strings.TrimSpace(string(out))
		if err != nil || state == "" {
			state = "unknown"
		}
		problem = problem || state != "active"
		t.Rows = append(t.Rows, []string{vrf, state})
	}
	return display.Block{Line: "dhcp-relay:", Table: t, Problem: problem}, true
}
