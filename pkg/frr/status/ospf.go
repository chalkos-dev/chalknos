package status

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
)

// OSPFRoutesCommand is the vtysh command of the routes OSPF gave zebra in the default VRF: ospfd's
// for ipv4 and ospf6d's for ipv6, within the prefix alone when it is valid:
//
//	show <ip|ipv6> route [<prefix> longer-prefixes] <ospf|ospf6> json
func OSPFRoutesCommand(family string, prefix netip.Prefix) string {
	command, protocol := "show ip route ", "ospf"
	if family == "ipv6" {
		command, protocol = "show ipv6 route ", "ospf6"
	}
	if prefix.IsValid() {
		command += prefix.String() + " longer-prefixes "
	}
	return command + protocol + " json"
}

// OSPFRoute is a route OSPF gave zebra.
type OSPFRoute struct {
	Prefix string `json:"prefix"`
	// Installed is set for a route zebra installed in the kernel; another protocol's route of a
	// lower distance wins over it.
	Installed bool `json:"installed"`
	// Metric is the route's cost.
	Metric uint32 `json:"metric"`
	// NextHops are "<address> on <interface>", or "on <interface>" for a next hop without an
	// address.
	NextHops []string `json:"nextHops"`
}

// ParseOSPFRoutes reads the routes OSPFRoutesCommand's command prints, by prefix.
func ParseOSPFRoutes(data []byte) ([]*OSPFRoute, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, errors.New("zebra did not answer")
	}
	var table map[string][]struct {
		Installed bool   `json:"installed"`
		Metric    uint32 `json:"metric"`
		NextHops  []struct {
			IP        string `json:"ip"`
			Interface string `json:"interfaceName"`
		} `json:"nexthops"`
	}
	if err := json.Unmarshal(data, &table); err != nil {
		return nil, fmt.Errorf("read zebra's OSPF routes: %w", err)
	}
	var routes []*OSPFRoute
	for prefix, entries := range table {
		for _, e := range entries {
			r := &OSPFRoute{Prefix: prefix, Installed: e.Installed, Metric: e.Metric}
			for _, h := range e.NextHops {
				hop := "on " + h.Interface
				if h.IP != "" {
					hop = h.IP + " " + hop
				}
				r.NextHops = append(r.NextHops, hop)
			}
			routes = append(routes, r)
		}
	}
	slices.SortStableFunc(routes, func(a, b *OSPFRoute) int { return comparePrefixes(a.Prefix, b.Prefix) })
	return routes, nil
}
