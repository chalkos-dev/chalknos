// Package vrrp follows the roles of the router's virtual routers: chalkos-router vrrp watch reloads
// the reconcilers of the per-VRF services whose instances run on a virtual router's master alone,
// as their gates say, whenever vrrpd holds a virtual router's devices down or lets them up.
package vrrp

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"path/filepath"
	"time"

	"github.com/chalkos-dev/chalkos-router/pkg/services"
	"github.com/chalkos-dev/chalkos-router/pkg/vrrp/track"
	"github.com/chalkos-dev/chalkos/pkg/tool"
)

// Watch calls reload once, and again settle after changes, the names the kernel announces, names
// that wanted takes, such as a virtual router's devices, so that the two devices of a transition
// cost one reload; announcements within settle add none. A reload reads the devices itself, and
// announcements during a reload wait for it, so the last reload sees the last change. It logs
// reload's errors and goes on watching, as the next change may need the reload that failed. It
// returns errClosed once changes closes, and nil once ctx ends.
func Watch(ctx context.Context, changes <-chan string, wanted func(string) bool, settle time.Duration, reload func(context.Context) error) error {
	logged := func() {
		if err := reload(ctx); err != nil && ctx.Err() == nil {
			log.Print(err)
		}
	}
	logged()
	for {
		if err := await(ctx, changes, wanted); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		timer := time.NewTimer(settle)
		for settled := false; !settled; {
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil
			case _, ok := <-changes:
				if !ok {
					timer.Stop()
					return errClosed
				}
			case <-timer.C:
				settled = true
			}
		}
		logged()
	}
}

// errClosed is Watch's error once the kernel's announcements end.
var errClosed = errors.New("the announcements of the network devices ended")

// await returns nil once changes names a name wanted takes, ctx's error once it ends, and
// errClosed once changes closes.
func await(ctx context.Context, changes <-chan string, wanted func(string) bool) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case name, ok := <-changes:
			if !ok {
				return errClosed
			}
			if wanted(name) {
				return nil
			}
		}
	}
}

// Reloader is Watch's reload of the reconcilers units: systemctl try-reload-or-restart, which
// leaves a reconciler that does not run alone, and restart for one that failed, as a run that failed
// for one instance may have started another, whose gate the next announcement closes. It goes on
// after a failure and returns them all. While dir, the reconcilers' output directory, holds no
// gate, *.vrrp, no instance follows a virtual router, and it reloads nothing.
func Reloader(run tool.Runner, dir string, units []string) func(context.Context) error {
	return func(ctx context.Context) error {
		if gates, err := filepath.Glob(filepath.Join(dir, "*"+services.GateExt)); err != nil || len(gates) == 0 {
			return err
		}
		var errs []error
		for _, u := range units {
			verb := "try-reload-or-restart"
			if _, err := run.Exec(ctx, tool.Cmd{Name: "systemctl", Args: []string{"is-failed", "--quiet", u}, Quiet: true}); err == nil {
				verb = "restart"
			}
			if _, err := tool.Run(ctx, run, "systemctl", verb, u); err != nil {
				errs = append(errs, fmt.Errorf("%s %s: %w", verb, u, err))
			}
		}
		return errors.Join(errs...)
	}
}

// Tracker is Watch's reload of chalkos-router vrrp track: it reloads frr.service, whose fill asks
// the kernel for the routers' links and routes itself, on its first call and whenever the
// priorities of the routers one of whose links or routes is down changed since, and logs why.
func Tracker(run tool.Runner, k track.Kernel, routers []track.Router) func(context.Context) error {
	var applied map[int]int
	return func(ctx context.Context) error {
		lowered, why, err := track.Lowered(k, routers)
		if err != nil {
			return err
		}
		if applied != nil && maps.Equal(lowered, applied) {
			return nil
		}
		applied = nil
		if _, err := tool.Run(ctx, run, "systemctl", "try-reload-or-restart", "frr.service"); err != nil {
			return fmt.Errorf("reload frr.service: %w", err)
		}
		applied = lowered
		if len(why) == 0 {
			why = []string{"every virtual router at its own priority"}
		}
		for _, w := range why {
			log.Print(w)
		}
		return nil
	}
}
