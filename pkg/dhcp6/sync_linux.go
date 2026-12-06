package dhcp6

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/chalkos-dev/chalknos/pkg/derive"
	"github.com/chalkos-dev/chalknos/pkg/kernel"
	"github.com/chalkos-dev/chalkos/pkg/tool"
)

// vrfName is a VRF's name as a config file of the output kea carries it, kea-dhcp6-<vrf>.json.
var vrfName = regexp.MustCompile(`^[a-z0-9]([-a-z0-9.]{0,13}[a-z0-9])?$`)

// configVRFs are the VRFs whose DHCPv6 servers' configs keaDir holds, in the order of their
// devices: the default VRF's kea-dhcp6.json and a VRF's kea-dhcp6-<vrf>.json.
func configVRFs(keaDir string) []string {
	entries, _ := os.ReadDir(keaDir)
	var vrfs []string
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok {
			continue
		}
		if name == "kea-dhcp6" {
			vrfs = append(vrfs, derive.DefaultVRF)
		} else if vrf, ok := strings.CutPrefix(name, "kea-dhcp6-"); ok && vrfName.MatchString(vrf) {
			vrfs = append(vrfs, vrf)
		}
	}
	slices.SortFunc(vrfs, derive.CompareVRFs)
	return vrfs
}

// Sync routes each prefix Kea's hook recorded as delegated in recordDir, on a link a config of the
// output kea in keaDir delegates on, to the client that asked for it in the link's VRF until its
// lease ends, and removes the other dhcp-pd routes, which routes lists. The hook removes the
// records; ended ones route nothing. With more records than it reads it removes no route, and
// without the output kea, as in maintenance mode, it changes nothing: the kernel drops the routes
// as their leases end. A route ip fails to change is named on stderr and left to the next run, so
// a link down at boot fails no run.
func Sync(ctx context.Context, run tool.Runner, routes func(kernel.Filter, int) ([]*kernel.KernelRoute, error), keaDir, recordDir string, now time.Time, stderr io.Writer) error {
	if _, err := os.Stat(keaDir); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	var pools []PDPool
	for _, vrf := range configVRFs(keaDir) {
		file := "kea-dhcp6.json"
		if vrf != derive.DefaultVRF {
			file = "kea-dhcp6-" + vrf + ".json"
		}
		f := filepath.Join(keaDir, file)
		data, err := os.ReadFile(f)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		p, err := ParseKea6Pools(vrf, data)
		if err != nil {
			return fmt.Errorf("%s: %w", f, err)
		}
		pools = append(pools, p...)
	}
	recorded, err := ReadPDRecords(recordDir, pools, now)
	truncated := errors.Is(err, ErrTooManyPDRecords)
	if truncated {
		fmt.Fprintf(stderr, "%v; routing the first %d and removing no route\n", err, MaxPDRecords)
	} else if err != nil {
		return err
	}
	// Only IPv6 routes are of delegated prefixes, in the table of any VRF.
	pd, err := kernel.NewFilter("::/0", "dhcp-pd", "all")
	if err != nil {
		return err
	}
	routed, err := routes(pd, 0)
	if err != nil {
		return err
	}
	for _, k := range routed {
		// A route of several next hops is of no delegated prefix.
		kept := truncated
		for _, rt := range recorded {
			kept = kept || (len(k.NextHops) == 1 && rt.Prefix.String() == k.Destination &&
				rt.Via.String() == k.NextHops[0].Gateway && rt.Link == k.NextHops[0].Interface)
		}
		if kept {
			continue
		}
		if _, err := tool.Run(ctx, run, "ip", "-6", "route", "del", k.Destination, "table", strconv.FormatUint(uint64(k.Table), 10), "proto", strconv.Itoa(PDProtocol)); err != nil {
			fmt.Fprintf(stderr, "remove the route of %s: %v\n", k.Destination, err)
		}
	}
	for _, rt := range recorded {
		args := []string{"-6", "route", "replace", rt.Prefix.String(), "via", rt.Via.String(), "dev", rt.Link, "proto", strconv.Itoa(PDProtocol)}
		if rt.VRF != derive.DefaultVRF {
			args = append(args, "vrf", rt.VRF)
		}
		// The kernel removes the route when the lease ends, should no renewal come.
		args = append(args, "expires", strconv.FormatInt(int64(max(rt.Ends.Sub(now)/time.Second, 1)), 10))
		if _, err := tool.Run(ctx, run, "ip", args...); err != nil {
			fmt.Fprintf(stderr, "route %s to %s on %s: %v\n", rt.Prefix, rt.Via, rt.Link, err)
		}
	}
	return nil
}
