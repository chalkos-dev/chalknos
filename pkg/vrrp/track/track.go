// Package track lowers the priority of a virtual router while a link or route it tracks is down:
// chalkos-router vrrp track follows the links and routes and writes the lowered priorities to a
// state file, which frr.service's fill writes into the config in place of the rendered ones.
package track

import (
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

// File is the name of the tracked virtual routers' file beside frr.conf in the frr output.
const File = "vrrp-track.json"

// Router is a virtual router that tracks links and routes: while a link is down or the table holds
// no route of a prefix, the router runs it at Priority.
type Router struct {
	VRID     int            `json:"vrid"`
	Table    uint32         `json:"table"`
	Links    []string       `json:"links"`
	Routes   []netip.Prefix `json:"routes"`
	Priority int            `json:"priority"`
}

// Kernel answers whether a link is up and whether a table holds a route of a prefix that can
// carry traffic.
type Kernel interface {
	LinkUp(name string) (bool, error)
	HasRoute(table uint32, p netip.Prefix) (bool, error)
}

// Lowered are the priorities of the routers one of whose links or routes is down, by VRID.
func Lowered(k Kernel, routers []Router) (map[int]int, error) {
	out := map[int]int{}
	for _, r := range routers {
		down, err := isDown(k, r)
		if err != nil {
			return nil, err
		}
		if down {
			out[r.VRID] = r.Priority
		}
	}
	return out, nil
}

func isDown(k Kernel, r Router) (bool, error) {
	for _, l := range r.Links {
		up, err := k.LinkUp(l)
		if err != nil || !up {
			return true, err
		}
	}
	for _, p := range r.Routes {
		ok, err := k.HasRoute(r.Table, p.Masked())
		if err != nil || !ok {
			return true, err
		}
	}
	return false, nil
}

// State is the state file's text of the lowered priorities: a line "<vrid> <priority>" each, by
// VRID.
func State(lowered map[int]int) string {
	var b strings.Builder
	for _, vrid := range slices.Sorted(maps.Keys(lowered)) {
		fmt.Fprintf(&b, "%d %d\n", vrid, lowered[vrid])
	}
	return b.String()
}

// ParseState reads a state file's text.
func ParseState(text string) (map[int]int, error) {
	out := map[int]int{}
	for line := range strings.Lines(text) {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if len(f) != 2 {
			return nil, fmt.Errorf("the line %q is no \"<vrid> <priority>\"", strings.TrimSpace(line))
		}
		vrid, err1 := strconv.Atoi(f[0])
		prio, err2 := strconv.Atoi(f[1])
		if err1 != nil || err2 != nil || vrid < 1 || vrid > 255 || prio < 1 || prio > 254 {
			return nil, fmt.Errorf("the line %q is no \"<vrid> <priority>\" of a VRID from 1 to 255 and a priority from 1 to 254", strings.TrimSpace(line))
		}
		out[vrid] = prio
	}
	return out, nil
}
