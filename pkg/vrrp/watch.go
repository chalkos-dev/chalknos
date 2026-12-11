// Package vrrp follows the roles of the router's virtual routers: chalkos-router vrrp watch reloads
// the reconcilers of the per-VRF services whose instances run on a virtual router's master alone,
// as their gates say, whenever vrrpd holds a virtual router's devices down or lets them up.
package vrrp

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/chalkos-dev/chalkos-router/pkg/derive"
	"github.com/chalkos-dev/chalkos/pkg/tool"
)

// Watch calls reload once, and again whenever changes, the names of the devices the kernel
// announces, named a virtual router's device and settle passed without another announcement, so
// that the two devices of a transition cost one reload. A reload reads the devices itself, and
// announcements during a reload wait for it, so the last reload sees the last change. It returns
// reload's error, errClosed once changes closes, and nil once ctx ends.
func Watch(ctx context.Context, changes <-chan string, settle time.Duration, reload func(context.Context) error) error {
	if err := reload(ctx); err != nil {
		return err
	}
	for {
		if err := await(ctx, changes); err != nil {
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
		if err := reload(ctx); err != nil {
			return err
		}
	}
}

// errClosed is Watch's error once the kernel's announcements end.
var errClosed = errors.New("the announcements of the network devices ended")

// await returns nil once changes names a virtual router's device, ctx's error once it ends, and
// errClosed once changes closes.
func await(ctx context.Context, changes <-chan string) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case name, ok := <-changes:
			if !ok {
				return errClosed
			}
			if derive.IsVRRPDevice(name) {
				return nil
			}
		}
	}
}

// Reloader is Watch's reload of the reconcilers units: systemctl try-reload-or-restart, which
// leaves a reconciler that does not run alone, and restart for one that failed, as a run that failed
// for one instance may have started another, whose gate the next announcement closes. It goes on
// after a failure and returns them all, which ends Watch: systemd starts it again, and its first
// reload tries again.
func Reloader(run tool.Runner, units []string) func(context.Context) error {
	return func(ctx context.Context) error {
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
