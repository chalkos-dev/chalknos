package render

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/chalkos-dev/chalkos-router/pkg/derive"
	"github.com/chalkos-dev/chalkos/pkg/outputs/render"
	"github.com/chalkos-dev/chalkos/pkg/tool"
)

// ChronyServerFile is the file ChronyServer writes, which chrony's confdir reads.
const ChronyServerFile = "server.conf"

// ChronyServer writes the TimeServer's directives of chrony to out/server.conf: an allow line per
// client range, a rate limit per client and, with localStratum, the local reference in orphan
// mode. chrony has a bindaddress per family alone, so it answers NTP on every address and the
// firewall accepts it on the addresses of listen alone. A node without a TimeServer gets no file,
// and chrony answers no one.
func ChronyServer(in derive.Input, out string) error {
	d, err := derive.Build(in)
	if err != nil {
		return err
	}
	if err := d.CheckTimeServerListeners(); err != nil {
		return err
	}
	switch len(d.TimeServers) {
	case 0:
		return nil
	case 1:
	default:
		return render.InternalErrorf("the input holds %d TimeServer documents; a node has one", len(d.TimeServers))
	}
	s := d.TimeServers[0]
	_, allow, err := serviceAddresses("NTP", s.Spec.Listen, s.Spec.Allow)
	if err != nil {
		return render.Within("TimeServer "+s.Name, err)
	}
	var b strings.Builder
	b.WriteString("# The node's TimeServer, rendered by chalkos-router render chrony-server.\n")
	for _, p := range allow {
		fmt.Fprintf(&b, "allow %s\n", p)
	}
	// chrony answers a client once every two seconds on average, in bursts of 16 responses such as
	// iburst's, and drops the requests beyond, which ntp-clients shows as the client's drops.
	b.WriteString("ratelimit interval 1 burst 16\n")
	if l := s.Spec.LocalStratum; l != nil {
		if *l < 1 || *l > 15 {
			return render.Within("TimeServer "+s.Name, render.InternalErrorf("the local stratum %d is outside 1 to 15", *l))
		}
		fmt.Fprintf(&b, "local stratum %d orphan\n", *l)
	}
	return os.WriteFile(filepath.Join(out, ChronyServerFile), []byte(b.String()), 0o644)
}

// timeServerOpenings are NTP's UDP port 123 of each TimeServer, from its clients' ranges to the
// addresses it listens on, in the default VRF, where chrony runs.
func timeServerOpenings(servers []derive.Named[derive.TimeServerSpec]) ([]opening, error) {
	var out []opening
	for _, s := range servers {
		listen, allow, err := serviceAddresses("NTP", s.Spec.Listen, s.Spec.Allow)
		if err != nil {
			return nil, render.Within("TimeServer "+s.Name, err)
		}
		o := opening{comment: "TimeServer " + s.Name, protocol: "udp", ports: []derive.PortRange{"123"}, sources: allow}
		for _, a := range listen {
			o.destinations = append(o.destinations, netip.PrefixFrom(a, a.BitLen()))
		}
		out = append(out, o)
	}
	return out, nil
}

// chronyServerLine is a line of server.conf as ChronyServer writes it: chronyd -p takes any subnet
// of allow, such as 10 or all.
var chronyServerLine = regexp.MustCompile(`^(# .*|allow [0-9A-Fa-f.:]+/[0-9]+|local stratum ([1-9]|1[0-5]) orphan|ratelimit interval 1 burst 16)$`)

// CheckChronyServer checks the output chrony-server in the directory out: the chronyd of path
// chronyd parses the files of out as its confdir, and each line of server.conf is one ChronyServer
// writes. A directory without server.conf passes.
func CheckChronyServer(ctx context.Context, run tool.Runner, chronyd, out string) error {
	conf, err := os.CreateTemp("", "router-check-chrony-*.conf")
	if err != nil {
		return err
	}
	defer os.Remove(conf.Name())
	_, err = conf.WriteString("confdir " + out + "\n")
	if cerr := conf.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if _, err := tool.Run(ctx, run, chronyd, "-p", "-f", conf.Name()); err != nil {
		return err
	}
	f, err := os.Open(filepath.Join(out, ChronyServerFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for n := 1; s.Scan(); n++ {
		if !chronyServerLine.MatchString(s.Text()) {
			return fmt.Errorf("%s:%d is no allow, local or ratelimit directive of the renderer", ChronyServerFile, n)
		}
	}
	return s.Err()
}
