package vrrp

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chalkos-dev/chalkos-router/pkg/derive"
	"github.com/chalkos-dev/chalkos-router/pkg/vrrp/track"
	"github.com/chalkos-dev/chalkos/pkg/testwait"
	"github.com/chalkos-dev/chalkos/pkg/tool/tooltest"
)

// Watch reloads at start and once after the announcements of a virtual router's devices settle,
// not for another device's, and ends when the announcements do.
func TestWatch(t *testing.T) {
	testwait.Bubble(t, func(t *testing.T) {
		changes := make(chan string)
		reloads := make(chan struct{}, 10)
		done := make(chan error)
		go func() {
			done <- Watch(context.Background(), changes, derive.IsVRRPDevice, 50*time.Millisecond, func(context.Context) error {
				reloads <- struct{}{}
				return nil
			})
		}()
		count := func() int {
			time.Sleep(200 * time.Millisecond)
			return len(reloads)
		}
		if n := count(); n != 1 {
			t.Fatalf("%d reloads at start", n)
		}
		changes <- "eth0"
		if n := count(); n != 1 {
			t.Fatalf("%d reloads after another device's announcement", n)
		}
		changes <- "vrrp4-1"
		changes <- "vrrp6-1"
		if n := count(); n != 2 {
			t.Fatalf("%d reloads after a transition", n)
		}
		close(changes)
		if err := <-done; !errors.Is(err, errClosed) {
			t.Errorf("Watch = %v", err)
		}
	})
}

// Watch goes on after a failing reload, until the announcements end, and returns nil once its
// context ends.
func TestWatchEnds(t *testing.T) {
	testwait.Bubble(t, func(t *testing.T) {
		changes := make(chan string)
		reloads := 0
		done := make(chan error)
		go func() {
			done <- Watch(context.Background(), changes, derive.IsVRRPDevice, time.Millisecond, func(context.Context) error {
				reloads++
				return errors.New("router-dhcp.service is not loaded")
			})
		}()
		changes <- "vrrp4-1"
		// The settle passes, in the bubble's virtual time, and the second reload fails too.
		time.Sleep(10 * time.Millisecond)
		close(changes)
		if err := <-done; !errors.Is(err, errClosed) || reloads != 2 {
			t.Errorf("Watch with a failing reload = %v after %d reloads", err, reloads)
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Watch(ctx, make(chan string), derive.IsVRRPDevice, time.Millisecond, func(context.Context) error { return nil }); err != nil {
		t.Errorf("Watch of an ended context = %v", err)
	}
}

// The reload reloads a reconciler that runs, restarts one that failed, and goes on after a failure,
// which it returns; without a gate in the output's directory it reloads nothing.
func TestReloader(t *testing.T) {
	dir := t.TempDir()
	units := []string{"router-dhcp.service", "router-dhcp-relays.service"}
	idle := &tooltest.Runner{}
	if err := Reloader(idle, dir, units)(context.Background()); err != nil || len(idle.Calls) != 0 {
		t.Errorf("reload without a gate: %v, calls %q", err, idle.Calls)
	}
	if err := os.WriteFile(filepath.Join(dir, "kea-dhcp4.vrrp"), []byte("vrrp4-1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := &tooltest.Runner{Rules: []tooltest.Rule{
		{Prefix: "systemctl is-failed --quiet router-dhcp.service", Err: errors.New("exit status 1")},
		{Prefix: "systemctl try-reload-or-restart router-dhcp.service", Err: errors.New("exit status 1")},
	}}
	err := Reloader(r, dir, units)(context.Background())
	want := []string{
		"systemctl is-failed --quiet router-dhcp.service",
		"systemctl try-reload-or-restart router-dhcp.service",
		"systemctl is-failed --quiet router-dhcp-relays.service",
		"systemctl restart router-dhcp-relays.service",
	}
	if !slices.Equal(r.Calls, want) {
		t.Errorf("calls = %q, want %q", r.Calls, want)
	}
	if err == nil || !strings.Contains(err.Error(), "try-reload-or-restart router-dhcp.service") {
		t.Errorf("error %v", err)
	}
}

// downKernel has every link down and no route.
type downKernel struct{ down *bool }

func (k downKernel) LinkUp(string) (bool, error) { return !*k.down, nil }

func (k downKernel) HasRoute(uint32, netip.Prefix) (bool, error) { return !*k.down, nil }

// The tracker writes the lowered priorities and reloads frr.service on its first call, again only
// once they changed, and again after a failed reload.
func TestTracker(t *testing.T) {
	state := filepath.Join(t.TempDir(), "vrrp-track")
	down := false
	r := &tooltest.Runner{}
	reload := Tracker(r, downKernel{&down}, []track.Router{{VRID: 1, Links: []string{"wan0"}, Priority: 50}}, state)
	read := func() string {
		data, _ := os.ReadFile(state)
		return string(data)
	}
	const frr = "systemctl try-reload-or-restart frr.service"
	if err := reload(context.Background()); err != nil || read() != "" || !slices.Equal(r.Calls, []string{frr}) {
		t.Fatalf("first call: %v, state %q, calls %q", err, read(), r.Calls)
	}
	if err := reload(context.Background()); err != nil || len(r.Calls) != 1 {
		t.Fatalf("unchanged: %v, calls %q", err, r.Calls)
	}
	down = true
	r.Rules = []tooltest.Rule{{Prefix: frr, Err: errors.New("exit status 1")}}
	if err := reload(context.Background()); err == nil || read() != "1 50\n" || len(r.Calls) != 2 {
		t.Fatalf("failed reload: %v, state %q, calls %q", err, read(), r.Calls)
	}
	r.Rules = nil
	if err := reload(context.Background()); err != nil || len(r.Calls) != 3 {
		t.Fatalf("after a failed reload: %v, calls %q", err, r.Calls)
	}
}
