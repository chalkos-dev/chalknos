package services

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/chalkos-dev/chalkos-router/pkg/derive"
	"github.com/chalkos-dev/chalkos-router/pkg/keaconf"
	"github.com/chalkos-dev/chalkos/pkg/poll"
	"github.com/chalkos-dev/chalkos/pkg/tool"
	"github.com/chalkos-dev/chalkos/pkg/tool/systemctl"
	"golang.org/x/sys/unix"
)

// Host is what chalkos-router services runs a per-VRF service's instances on: systemctl through
// Run, the devices in NetDir, /sys/class/net on a node, and the services' runtime directories, the
// index records among them, in RunDir, /run on a node.
type Host struct {
	Run    tool.Runner
	NetDir string
	RunDir string
}

// ShortName matches a VRF's name as the kind VRF takes it: at most 15 characters and safe on the
// command lines the services' names reach.
var ShortName = regexp.MustCompile(`^[a-z0-9]([-a-z0-9.]{0,13}[a-z0-9])?$`)

// How long chalkos-router services waits for the devices of all the instances it runs, and then
// for all the instances it started, and how often it looks again.
const (
	deviceWait   = 30 * time.Second
	startWait    = 30 * time.Second
	pollInterval = 200 * time.Millisecond
)

// PerVRF is a service of the router whose instances chalkos-router services runs, one per VRF of
// the configs its output renders into Dir. Its fields are what the services differ in. A feature
// with a per-VRF service adds it to Registry under the name its reconciler unit passes.
type PerVRF struct {
	Dir   string
	Units []Service
	// VRFsOnly runs the VRFs' instances alone, for a service whose default VRF's unit runs by
	// itself, as unbound.service does.
	VRFsOnly bool
	// stopFirst stops the instances without a config before the others start, so that a link
	// that moved to another VRF is free before the other VRF's instance starts on it; otherwise
	// they stop last.
	StopFirst bool
	// restart restarts a running instance rather than reloading it, for a service that reads its
	// config at start alone. Without it, a running instance reloads, and restarts only when its
	// VRF's device was made anew.
	Restart bool
	// links reads the links an instance's config serves, which the instance needs before it
	// starts or reloads; nil for a service that needs its VRF's device alone.
	Links func(config []byte) ([]string, error)
	// then is a unit started, without waiting for it, once the instances run; "" for none.
	Then string
}

// Registry holds the per-VRF services chalkos-router services runs, by the name it takes; the
// command gives each its output's directory, Dir. A feature with a per-VRF service adds it here.
var Registry = map[string]PerVRF{
	// unbound.service runs the default VRF's resolver.
	"unbound": {Units: []Service{Unbound}, VRFsOnly: true},
	// Kea refuses a config that names a link that does not exist, and stops when a reload does, so
	// an instance starts or reloads once its config's links exist. A link that moved to another
	// VRF is free before that VRF's server starts on it. Once the servers run, the delegated
	// prefixes are routed again.
	"kea": {
		Units:     []Service{Kea4, Kea6},
		StopFirst: true,
		Links:     keaconf.Interfaces,
		Then:      "router-dhcp6-routes.service",
	},
	// dnsmasq reads its relays at start alone.
	"relay": {Units: []Service{Relay}, StopFirst: true, Restart: true},
}

// instance is the instance of a service of a VRF whose config an output rendered.
type instance struct {
	svc  Service
	vrf  string
	unit string
}

// RunServices runs the instances of the service s of the rendered configs: it starts those that
// do not run once their devices exist, reloads or restarts those that run and stops those without
// a config or whose gate is closed; with stop, it stops them all. An instance bound to a device its VRF made anew restarts
// on the new one. A unit waits for a missing device until the device's job times out, so the run
// waits deviceWait at most for the devices and startWait for the instances it started, and fails
// naming those not running then; a queued start goes on once the device appears. The error joins
// one error per failure.
func (h *Host) RunServices(ctx context.Context, s PerVRF, stop bool) error {
	var want []instance
	if !stop {
		want = h.wanted(s)
	}
	var errs []error
	if s.StopFirst {
		errs = append(errs, h.stopUnwanted(ctx, s, want)...)
	}
	deadline := time.Now().Add(deviceWait)
	var started []string
	for _, in := range want {
		ok, err := h.runInstance(ctx, s, in, deadline)
		if err != nil {
			errs = append(errs, err)
		}
		if ok {
			started = append(started, in.unit)
		}
	}
	errs = append(errs, h.awaitStarted(ctx, started)...)
	if !s.StopFirst {
		errs = append(errs, h.stopUnwanted(ctx, s, want)...)
	}
	if !stop && s.Then != "" {
		if _, err := tool.Run(ctx, h.Run, "systemctl", "start", "--no-block", s.Then); err != nil {
			errs = append(errs, fmt.Errorf("failed to start %s", s.Then))
		}
	}
	return errors.Join(errs...)
}

// wanted are the instances of s whose configs its output rendered and whose gate, if any, is open,
// by service, then the default VRF's first and then by VRF.
func (h *Host) wanted(s PerVRF) []instance {
	var want []instance
	for _, svc := range s.Units {
		for _, vrf := range renderedVRFs(s.Dir, svc) {
			if s.VRFsOnly && vrf == derive.DefaultVRF {
				continue
			}
			if !GateOpen(h.NetDir, filepath.Join(s.Dir, svc.Gate(vrf))) {
				continue
			}
			want = append(want, instance{svc: svc, vrf: vrf, unit: svc.Unit(vrf)})
		}
	}
	return want
}

// GateOpen reports whether the gate opens, with the devices in netDir: no gate file, or a virtual
// router's device it names that is up and whose proto_down is 0, as vrrpd keeps a master's
// devices. networkd brings a device up once udev initialized it, whose rule holds it down first,
// so a device that networkd just created is none. A device that does not exist is held down, and a
// gate that cannot be read is closed.
func GateOpen(netDir, gate string) bool {
	data, err := os.ReadFile(gate)
	if errors.Is(err, fs.ErrNotExist) {
		return true
	}
	for _, dev := range strings.Fields(string(data)) {
		if !derive.IsVRRPDevice(dev) {
			continue
		}
		if attribute(netDir, dev, "proto_down") == "0" && isUp(attribute(netDir, dev, "flags")) {
			return true
		}
	}
	return false
}

// attribute is the sysfs attribute name of the device in netDir, "" when it cannot be read.
func attribute(netDir, dev, name string) string {
	data, err := os.ReadFile(filepath.Join(netDir, dev, name))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// isUp reports whether a device's flags, as sysfs shows them in hex, hold IFF_UP.
func isUp(flags string) bool {
	v, err := strconv.ParseUint(strings.TrimPrefix(flags, "0x"), 16, 32)
	return err == nil && v&unix.IFF_UP != 0
}

// stopUnwanted stops and resets the units of s that systemd holds and that are no instance of
// want.
func (h *Host) stopUnwanted(ctx context.Context, s PerVRF, want []instance) []error {
	var patterns []string
	for _, svc := range s.Units {
		if !s.VRFsOnly {
			patterns = append(patterns, svc.Unit(derive.DefaultVRF))
		}
		patterns = append(patterns, svc.Name+"@*.service")
	}
	units, err := systemctl.Units(ctx, h.Run, patterns...)
	if err != nil {
		return []error{fmt.Errorf("failed to list the units: %w", err)}
	}
	var errs []error
	for _, u := range units {
		if slices.ContainsFunc(want, func(in instance) bool { return in.unit == u }) {
			continue
		}
		if _, err := tool.Run(ctx, h.Run, "systemctl", "stop", u); err != nil {
			errs = append(errs, fmt.Errorf("failed to stop %s", u))
			continue
		}
		h.resetFailed(ctx, u)
	}
	return errs
}

// runInstance waits until deadline at most for the devices of the instance in, then starts it
// when it does not run, restarts it when s restarts running instances or it is bound to a device
// its VRF no longer has, and reloads it otherwise. started reports a start or restart that
// systemd queued, which awaitStarted waits for.
func (h *Host) runInstance(ctx context.Context, s PerVRF, in instance, deadline time.Time) (started bool, err error) {
	if problem := h.awaitDevices(ctx, s, in, deadline); problem != "" {
		return false, fmt.Errorf("failed to run %s, %s", in.unit, problem)
	}
	// The wait for the devices may outlast the role the gate opened for; the next run stops an
	// instance whose gate closed while it ran.
	if !GateOpen(h.NetDir, filepath.Join(s.Dir, in.svc.Gate(in.vrf))) {
		return false, nil
	}
	verb := "reload"
	if _, err := systemctl.IsActive(ctx, h.Run, in.unit); err != nil {
		verb = "start"
	} else if s.Restart {
		verb = "restart"
	} else if record := in.svc.IndexRecord(in.vrf); record != "" && h.staleDevice(in.vrf, filepath.Join(h.RunDir, record)) != "" {
		verb = "restart"
	}
	if verb == "reload" {
		if _, err := tool.Run(ctx, h.Run, "systemctl", "reload", in.unit); err != nil {
			return false, fmt.Errorf("failed to reload %s", in.unit)
		}
		return false, nil
	}
	h.resetFailed(ctx, in.unit)
	if _, err := tool.Run(ctx, h.Run, "systemctl", verb, "--no-block", in.unit); err != nil {
		return false, fmt.Errorf("failed to %s %s", verb, in.unit)
	}
	return true, nil
}

// awaitStarted waits startWait at most for the units started to be active or failed, asking each
// at least once, also after the wait for another used up the time, and fails naming those that
// are not active then, with their substate.
func (h *Host) awaitStarted(ctx context.Context, started []string) []error {
	deadline := time.Now().Add(startWait)
	var errs []error
	for _, u := range started {
		var state string
		_ = poll.Until(ctx, "", time.Until(deadline), pollInterval, func(ctx context.Context) error {
			state, _ = systemctl.IsActive(ctx, h.Run, u)
			if state == "active" || state == "failed" {
				return nil
			}
			return errors.New(state)
		})
		if state == "active" {
			continue
		}
		sub := "unknown"
		if props, err := systemctl.Show(ctx, h.Run, []string{u}, "SubState"); err == nil && len(props) == 1 {
			sub = props[0]["SubState"]
		}
		errs = append(errs, fmt.Errorf("failed to start %s, which is %s (%s)", u, cmp.Or(state, "unknown"), sub))
	}
	return errs
}

// resetFailed forgets that unit failed, so that it may start again, and that a unit stopped
// failed, so that it leaves systemd's list. A unit that did not fail stays as it is.
func (h *Host) resetFailed(ctx context.Context, unit string) {
	_, _ = h.Run.Exec(ctx, tool.Cmd{Name: "systemctl", Args: []string{"reset-failed", unit}, Quiet: true})
}

// awaitDevices waits until deadline at most for the devices the instance in needs: its VRF's and
// the links its config serves. It says why the instance cannot run, or is "" once they exist.
func (h *Host) awaitDevices(ctx context.Context, s PerVRF, in instance, deadline time.Time) string {
	var devices []string
	if s.Links != nil {
		file := filepath.Join(s.Dir, in.svc.File(in.vrf))
		data, err := os.ReadFile(file)
		if err == nil {
			devices, err = s.Links(data)
		}
		if err != nil {
			return fmt.Sprintf("whose config %s cannot be read: %v", file, err)
		}
	}
	if in.vrf != derive.DefaultVRF {
		devices = append(devices, in.vrf)
	}
	var missing []string
	_ = poll.Until(ctx, "", time.Until(deadline), pollInterval, func(context.Context) error {
		missing = missing[:0]
		for _, d := range devices {
			if _, err := os.Stat(filepath.Join(h.NetDir, d)); err != nil {
				missing = append(missing, d)
			}
		}
		if len(missing) > 0 {
			return errors.New("missing devices")
		}
		return nil
	})
	if len(missing) > 0 {
		return "whose devices " + strings.Join(missing, ", ") + " do not exist"
	}
	return ""
}

// renderedVRFs are the VRFs of the configs of the service svc that an output rendered into dir,
// the default VRF first, then by name. A file whose name does not match ShortName is left out, so
// only a VRF's name reaches a command line: every VRF's name matches it, as the kind VRF refuses
// names over 15 characters.
func renderedVRFs(dir string, svc Service) []string {
	entries, _ := os.ReadDir(dir)
	var vrfs []string
	for _, e := range entries {
		if vrf, ok := svc.VRFOfFile(e.Name()); ok && ShortName.MatchString(vrf) {
			vrfs = append(vrfs, vrf)
		}
	}
	slices.SortFunc(vrfs, derive.CompareVRFs)
	return vrfs
}

// staleDevice says why the VRF service whose device index record holds no longer serves the VRF's
// device, or "": systemd binds its sockets to the ifindex at start, and a re-created VRF gets a
// new one, which chalkos-router services restarts the service on.
func (h *Host) staleDevice(vrf, record string) string {
	index := func(path string) string {
		data, err := os.ReadFile(path)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(data))
	}
	bound := index(record)
	device := index(filepath.Join(h.NetDir, vrf, "ifindex"))
	switch {
	case bound == "":
		return "it recorded no device"
	case device == "":
		return "the VRF has no device"
	case bound != device:
		return "it is bound to a removed device of the VRF"
	}
	return ""
}
