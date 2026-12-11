package vrrp

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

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
			done <- Watch(context.Background(), changes, 50*time.Millisecond, func(context.Context) error {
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

// Watch returns reload's error, and nil once its context ends.
func TestWatchEnds(t *testing.T) {
	failed := errors.New("router-dhcp.service is not loaded")
	if err := Watch(context.Background(), nil, time.Millisecond, func(context.Context) error { return failed }); !errors.Is(err, failed) {
		t.Errorf("Watch with a failing reload = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Watch(ctx, make(chan string), time.Millisecond, func(context.Context) error { return nil }); err != nil {
		t.Errorf("Watch of an ended context = %v", err)
	}
}

// The reload reloads a reconciler that runs, restarts one that failed, and goes on after a failure,
// which it returns.
func TestReloader(t *testing.T) {
	r := &tooltest.Runner{Rules: []tooltest.Rule{
		{Prefix: "systemctl is-failed --quiet router-dhcp.service", Err: errors.New("exit status 1")},
		{Prefix: "systemctl try-reload-or-restart router-dhcp.service", Err: errors.New("exit status 1")},
	}}
	err := Reloader(r, []string{"router-dhcp.service", "router-dhcp-relays.service"})(context.Background())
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
