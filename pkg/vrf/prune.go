// Package vrf removes the VRFs, WireGuard devices and virtual routers' devices that no networkd
// unit declares, which networkd itself keeps: chalkos-router vrf prune runs it in router-vrf.service
// before networkd reloads.
package vrf

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/chalkos-dev/chalkos-router/pkg/derive"
	"github.com/chalkos-dev/chalkos-router/pkg/kernel"
	"github.com/chalkos-dev/chalkos/pkg/tool"
)

// ErrPrune is the error of Prune when a device could not be removed; it names each on stderr.
var ErrPrune = errors.New("a device could not be removed")

// netdev is what a .netdev unit declares of a VRF, a WireGuard or a virtual router's device: its
// kind, name and, for a VRF, its table.
type netdev struct {
	kind, name, table string
}

// readNetdev reads the [NetDev] section's Kind and Name and the [VRF] section's Table of a
// .netdev unit, the last of each that it sets, and whether it declares a VRF, a WireGuard or a
// virtual router's macvlan device by name. A line whose first character other than a space or tab is # or ; is a comment.
func readNetdev(data []byte) (netdev, bool) {
	trim := func(s string) string { return strings.Trim(s, " \t") }
	var d netdev
	section := ""
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSuffix(line, "\n")
		switch l := strings.TrimLeft(line, " \t"); {
		case strings.HasPrefix(l, "#"), strings.HasPrefix(l, ";"):
			continue
		case strings.HasPrefix(l, "["):
			section = trim(line)
			continue
		}
		// A line without = is its own key and value.
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			value = line
		}
		key, value = trim(key), trim(value)
		switch {
		case section == "[NetDev]" && key == "Kind":
			d.kind = value
		case section == "[NetDev]" && key == "Name":
			d.name = value
		case section == "[VRF]" && key == "Table":
			d.table = value
		}
	}
	return d, pruned(d.kind, d.name)
}

// Prune removes each kernel VRF that no .netdev declares with its table, after flushing
// the unreachable defaults networkd put in the table, and each WireGuard device and virtual
// router's device no .netdev declares. networkd creates a VRF on reload but neither changes an
// existing VRF's table nor removes a VRF whose unit went, and keeps a WireGuard device whose unit
// went, with its keys and peers, which would keep the tunnel up, and a virtual router's device,
// with its addresses. networkd takes a unit of a name from the first of netdevDirs that holds one;
// an empty unit or a link to /dev/null masks those of the later ones. links lists the kernel's
// devices, and run runs ip. unshape tells whether an IFB device is a Shaper's, of its CAKE, and unshapes
// the links that redirect to it before it goes, as a redirect to a deleted device drops every
// packet; one that fails keeps the device, and another IFB device stays.
func Prune(ctx context.Context, run tool.Runner, links func() ([]kernel.Link, error), unshape func(device string) (bool, error), netdevDirs []string, stderr io.Writer) error {
	vrfs, others, seen := map[string]string{}, map[string]bool{}, map[string]bool{}
	for _, dir := range netdevDirs {
		files, _ := filepath.Glob(filepath.Join(dir, "*.netdev"))
		for _, f := range files {
			if seen[filepath.Base(f)] {
				continue
			}
			seen[filepath.Base(f)] = true
			// A unit networkd cannot read declares nothing here either.
			data, _ := os.ReadFile(f)
			d, ok := readNetdev(data)
			switch {
			case !ok:
			case d.kind == "vrf":
				vrfs[d.name] = d.table
			default:
				others[d.kind+" "+d.name] = true
			}
		}
	}
	devices, err := links()
	if err != nil {
		return err
	}
	var failed []string
	for _, l := range devices {
		if l.Kind != "vrf" {
			continue
		}
		table := strconv.FormatUint(uint64(l.Table), 10)
		if want, ok := vrfs[l.Name]; ok && want == table {
			continue
		}
		// The unreachable defaults that networkd installed, of protocol static, would stay in the
		// old table, which a VRF may take later. They go first, and the VRF only once they went,
		// so that a retry finds the VRF and flushes them again.
		for _, args := range [][]string{
			{"-4", "route", "flush", "table", table, "exact", "0.0.0.0/0", "type", "unreachable", "proto", "static"},
			{"-6", "route", "flush", "table", table, "exact", "::/0", "type", "unreachable", "proto", "static"},
			{"link", "delete", l.Name},
		} {
			if _, err := tool.Run(ctx, run, "ip", args...); err != nil {
				failed = append(failed, l.Name)
				break
			}
		}
	}
	for _, l := range devices {
		if l.Kind == "vrf" || !pruned(l.Kind, l.Name) || others[l.Kind+" "+l.Name] {
			continue
		}
		if l.Kind == "ifb" {
			owned, err := unshape(l.Name)
			if err != nil {
				fmt.Fprintf(stderr, "chalkos-router vrf prune: %v\n", err)
				failed = append(failed, l.Name)
				continue
			}
			if !owned {
				continue
			}
		}
		if _, err := tool.Run(ctx, run, "ip", "link", "delete", l.Name); err != nil {
			failed = append(failed, l.Name)
		}
	}
	for _, name := range failed {
		fmt.Fprintf(stderr, "chalkos-router vrf prune: failed to remove the device %s\n", name)
	}
	if len(failed) > 0 {
		return ErrPrune
	}
	return nil
}

// pruned reports whether Prune removes a device of the kind and name that no unit declares: a VRF,
// a WireGuard device, a macvlan of a virtual router or a Shaper's IFB device, by the name
// router-networkd gives it.
func pruned(kind, name string) bool {
	switch kind {
	case "vrf", "wireguard":
		return name != ""
	case "macvlan":
		return derive.IsVRRPDevice(name)
	case "ifb":
		return strings.HasPrefix(name, derive.ShaperDevicePrefix)
	}
	return false
}
