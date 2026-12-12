package status

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// VRRPCommand is the vtysh command of vrrpd's virtual routers.
const VRRPCommand = "show vrrp json"

// VRRPRouter is a virtual router of one family.
type VRRPRouter struct {
	Interface string `json:"interface"`
	VRID      int    `json:"vrid"`
	Family    string `json:"family"`
	// State is Master, Backup or Initialize, which a virtual router is in while it is shut down or
	// cannot run, as on a link without a carrier.
	State    string `json:"state"`
	Priority int    `json:"priority"`
	// Shutdown tells a virtual router that is shut down, as while a reboot's hold is under way.
	Shutdown bool `json:"shutdown"`
}

// Running reports whether vrrpd runs the virtual router, as master or as backup.
func (r *VRRPRouter) Running() bool {
	return r.State == "Master" || r.State == "Backup"
}

// ParseVRRP reads vrrpd's answer to VRRPCommand: per virtual router, sorted by interface and ID,
// the router of each family that holds addresses, IPv4's first. An empty answer holds none.
func ParseVRRP(data []byte) ([]*VRRPRouter, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, nil
	}
	type family struct {
		Status    string   `json:"status"`
		Priority  int      `json:"effectivePriority"`
		Addresses []string `json:"addresses"`
	}
	var routers []struct {
		VRID      int    `json:"vrid"`
		Shutdown  bool   `json:"shutdown"`
		Interface string `json:"interface"`
		V4        family `json:"v4"`
		V6        family `json:"v6"`
	}
	if err := json.Unmarshal(data, &routers); err != nil {
		return nil, fmt.Errorf("read vrrpd's virtual routers: %w", err)
	}
	var out []*VRRPRouter
	for _, r := range routers {
		for _, f := range []struct {
			name string
			family
		}{{"ipv4", r.V4}, {"ipv6", r.V6}} {
			if len(f.Addresses) == 0 {
				continue
			}
			out = append(out, &VRRPRouter{Interface: r.Interface, VRID: r.VRID, Family: f.name, State: f.Status, Priority: f.Priority, Shutdown: r.Shutdown})
		}
	}
	return out, nil
}
