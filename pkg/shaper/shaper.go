// Package shaper shapes uplinks with CAKE through tc: chalkos-router shaper apply creates each
// shaped link's IFB device, puts CAKE on the link and on the device, and redirects what arrives
// on the link to the device, and undoes all of it for the links it shaped before and shapes no
// longer.
package shaper

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"

	"github.com/chalkos-dev/chalkos-router/pkg/derive"
	"github.com/chalkos-dev/chalkos/pkg/tool"
)

// File is the file of the output router-shaper: the shaped links, as Apply takes them.
const File = "shaper.json"

// Link is a shaped link: its IFB device, its rates as networkd writes them, with the suffix K, M or
// G, its line's overhead, none without, and its diffserv mode.
type Link struct {
	Interface string           `json:"interface"`
	Device    string           `json:"device"`
	Upload    string           `json:"upload"`
	Download  string           `json:"download"`
	Overhead  *derive.Overhead `json:"overhead,omitempty"`
	Diffserv  string           `json:"diffserv"`
}

// Read reads the shaped links of the file at path; none without the file.
func Read(path string) ([]Link, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var links []Link
	if err := json.Unmarshal(data, &links); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return links, nil
}

// Apply shapes the links: each one's IFB device, up, CAKE at the upload rate on the link, CAKE at
// the download rate on the device, in CAKE's ingress mode, which counts what it drops towards the
// rate, and a matchall filter on the link's ingress whose mirred action redirects what arrives to
// the device. It first undoes the shaping of the links of the file state, the ones it shaped
// before, that it shapes no longer, and records the links in state once all are shaped.
func Apply(ctx context.Context, run tool.Runner, links []Link, state string) error {
	before, err := Read(state)
	if err != nil {
		return err
	}
	shaped := map[string]bool{}
	for _, l := range links {
		shaped[l.Interface+" "+l.Device] = true
	}
	for _, l := range before {
		if !shaped[l.Interface+" "+l.Device] {
			unshape(ctx, run, l)
		}
	}
	for _, l := range links {
		if err := shape(ctx, run, l); err != nil {
			return fmt.Errorf("shape %s: %w", l.Interface, err)
		}
	}
	data, err := json.Marshal(links)
	if err != nil {
		return err
	}
	return os.WriteFile(state, data, 0o644)
}

// shape gives the link its IFB device and both CAKEs, and the redirect between them.
func shape(ctx context.Context, run tool.Runner, l Link) error {
	if _, err := run.Exec(ctx, tool.Cmd{Name: "ip", Args: []string{"link", "show", "dev", l.Device}, Quiet: true}); err != nil {
		if _, err := tool.Run(ctx, run, "ip", "link", "add", l.Device, "type", "ifb"); err != nil {
			return err
		}
	}
	for _, args := range [][]string{
		{"ip", "link", "set", l.Device, "up"},
		append([]string{"tc", "qdisc", "replace", "dev", l.Interface, "root", "cake"}, cakeArgs(l, l.Upload, "dual-srchost")...),
		append([]string{"tc", "qdisc", "replace", "dev", l.Device, "root", "cake"}, append(cakeArgs(l, l.Download, "dual-dsthost"), "ingress")...),
		{"tc", "qdisc", "replace", "dev", l.Interface, "handle", "ffff:", "ingress"},
		{"tc", "filter", "replace", "dev", l.Interface, "parent", "ffff:", "protocol", "all", "prio", "1", "handle", "1", "matchall", "action", "mirred", "egress", "redirect", "dev", l.Device},
	} {
		if _, err := tool.Run(ctx, run, args[0], args[1:]...); err != nil {
			return err
		}
	}
	return nil
}

// unshape removes the link's CAKE and ingress queueing discipline, with its redirect, and then its
// IFB device, as a redirect to a deleted device drops every packet. What is gone already stays so.
func unshape(ctx context.Context, run tool.Runner, l Link) {
	for _, args := range [][]string{
		{"tc", "qdisc", "del", "dev", l.Interface, "handle", "ffff:", "ingress"},
		{"tc", "qdisc", "del", "dev", l.Interface, "root"},
		{"ip", "link", "del", l.Device},
	} {
		_, _ = run.Exec(ctx, tool.Cmd{Name: args[0], Args: args[1:], Quiet: true})
	}
}

// cakeArgs are tc-cake's arguments of the link's CAKE at the rate, which tells hosts apart by
// isolation, behind NAT.
func cakeArgs(l Link, rate, isolation string) []string {
	args := []string{"bandwidth", rate + "bit", l.Diffserv, "nat", isolation}
	if o := l.Overhead; o != nil {
		args = append(args, "overhead", strconv.Itoa(o.Bytes))
		if o.MPU > 0 {
			args = append(args, "mpu", strconv.Itoa(o.MPU))
		}
		args = append(args, strings.ReplaceAll(o.Compensation, "none", "noatm"))
	}
	return args
}
