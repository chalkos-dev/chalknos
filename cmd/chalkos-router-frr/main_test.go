package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// fill fills the rendered config in, and the fallback while there is no rendered one, as on a node
// in maintenance mode.
func TestFill(t *testing.T) {
	dir := t.TempDir()
	creds := filepath.Join(dir, "credentials")
	if err := os.Mkdir(creds, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(creds, "secret_bgp.fabric"), "example-password")
	rendered, fallback, out := filepath.Join(dir, "rendered.conf"), filepath.Join(dir, "fallback.conf"), filepath.Join(dir, "frr.conf")
	write(fallback, "frr defaults traditional\n")
	read := func() string {
		t.Helper()
		data, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	if err := fill(rendered, fallback, out, creds, ""); err != nil || read() != "frr defaults traditional\n" {
		t.Errorf("fill without a rendered config: %v, %q", err, read())
	}
	write(rendered, "router bgp 65001\n neighbor peer-fabric password @secret_bgp.fabric@\nexit\n")
	if err := fill(rendered, fallback, out, creds, ""); err != nil || read() != "router bgp 65001\n neighbor peer-fabric password example-password\nexit\n" {
		t.Errorf("fill: %v, %q", err, read())
	}
	// While the marker exists, the instance announces a graceful shutdown.
	marker := filepath.Join(dir, "bgp-shutdown")
	if err := fill(rendered, fallback, out, creds, marker); err != nil || read() != "router bgp 65001\n neighbor peer-fabric password example-password\nexit\n" {
		t.Errorf("fill without the marker: %v, %q", err, read())
	}
	write(marker, "")
	if err := fill(rendered, fallback, out, creds, marker); err != nil || read() != "router bgp 65001\n bgp graceful-shutdown\n neighbor peer-fabric password example-password\nexit\n" {
		t.Errorf("fill with the marker: %v, %q", err, read())
	}
	if fi, err := os.Stat(out); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("the filled config's mode: %v, %v", fi, err)
	}
}

// Each subcommand takes its arguments, and anything else is a usage error.
func TestUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"fill"}, {"fill", "a"}, {"fill", "-x", "a", "b"}, {"reload"}, {"reload", "-x", "f"}, {"reload", "a", "b"}, {"restart"}} {
		if err := run(args, io.Discard); !errors.Is(err, errUsage) {
			t.Errorf("run(%q) = %v, want the usage", args, err)
		}
	}
}
