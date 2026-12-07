package vrf

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/chalkos-dev/chalkos-router/pkg/kernel"
	"github.com/chalkos-dev/chalkos/pkg/tool/tooltest"
)

// touch writes data to path, with its directory.
func touch(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The kind, name and table of a .netdev, with comments, spaces around keys and values, the last of
// a key winning, and keys of other sections.
func TestReadNetdev(t *testing.T) {
	for unit, want := range map[string]netdev{
		"[NetDev]\nKind=vrf\nName=keep\n\n[VRF]\nTable=100\n":                                {"vrf", "keep", "100"},
		"# A VRF.\n[NetDev]\nName = local\n\tKind\t= vrf\n[VRF]\nTable = 500":                {"vrf", "local", "500"},
		"[NetDev]\nKind=wireguard\nName=wg0\n[WireGuard]\nPrivateKeyFile=/run/k\n":           {"wireguard", "wg0", ""},
		"[NetDev]\nKind=vrf\nName=a\nName=b\n ;Table=1\n[Match]\nTable=2\n[VRF]\n#Table=3\n": {"vrf", "b", ""},
		"[NetDev] \nKind=dummy\nName=d0\n":                                                   {"dummy", "d0", ""},
		"":                                                                                   {},
		"[NetDev]\nKind=vrf\n":                                                               {"vrf", "", ""},
	} {
		got, ok := readNetdev([]byte(unit))
		if got != want || ok != ((want.kind == "vrf" || want.kind == "wireguard") && want.name != "") {
			t.Errorf("%q: %+v, %v, want %+v", unit, got, ok, want)
		}
	}
}

// Prune removes the VRFs no unit declares with their tables, after their unreachable
// defaults, and the WireGuard devices no unit declares; a unit of an earlier directory, or one it
// masks, wins. A failed removal fails the run after the others.
func TestPruneDevices(t *testing.T) {
	r := &tooltest.Runner{}
	etc, rendered := t.TempDir(), t.TempDir()
	dirs := []string{etc, rendered, filepath.Join(t.TempDir(), "missing")}
	touch(t, filepath.Join(rendered, "00-vrf-keep.netdev"), "[NetDev]\nKind=vrf\nName=keep\n[VRF]\nTable=100\n")
	touch(t, filepath.Join(rendered, "00-vrf-moved.netdev"), "[NetDev]\nKind=vrf\nName=moved\n[VRF]\nTable=300\n")
	touch(t, filepath.Join(rendered, "00-vrf-masked.netdev"), "[NetDev]\nKind=vrf\nName=masked\n[VRF]\nTable=600\n")
	touch(t, filepath.Join(rendered, "30-wg0.netdev"), "[NetDev]\nKind=wireguard\nName=wg0\n")
	touch(t, filepath.Join(etc, "10-local.netdev"), "[NetDev]\nName = local\nKind = vrf\n[VRF]\nTable = 500\n")
	if err := os.Symlink(os.DevNull, filepath.Join(etc, "00-vrf-masked.netdev")); err != nil {
		t.Fatal(err)
	}
	links := func() ([]kernel.Link, error) {
		return []kernel.Link{
			{Name: "eth0"},
			{Name: "keep", Kind: "vrf", Table: 100},
			{Name: "moved", Kind: "vrf", Table: 200},
			{Name: "gone", Kind: "vrf", Table: 400},
			{Name: "local", Kind: "vrf", Table: 500},
			{Name: "masked", Kind: "vrf", Table: 600},
			{Name: "wg0", Kind: "wireguard"},
			{Name: "wg1", Kind: "wireguard"},
			{Name: "d0", Kind: "dummy"},
		}, nil
	}
	r.Rules = append(r.Rules, tooltest.Rule{Prefix: "ip -6 route flush table 400 ", Err: errors.New("exit status 2")})
	var stderr bytes.Buffer
	if err := Prune(context.Background(), r, links, dirs, &stderr); !errors.Is(err, ErrPrune) {
		t.Errorf("error %v", err)
	}
	want := []string{
		"ip -4 route flush table 200 exact 0.0.0.0/0 type unreachable proto static",
		"ip -6 route flush table 200 exact ::/0 type unreachable proto static",
		"ip link delete moved",
		"ip -4 route flush table 400 exact 0.0.0.0/0 type unreachable proto static",
		"ip -6 route flush table 400 exact ::/0 type unreachable proto static",
		"ip -4 route flush table 600 exact 0.0.0.0/0 type unreachable proto static",
		"ip -6 route flush table 600 exact ::/0 type unreachable proto static",
		"ip link delete masked",
		"ip link delete wg1",
	}
	if !slices.Equal(r.Calls, want) {
		t.Errorf("calls = %q, want %q", r.Calls, want)
	}
	if got := stderr.String(); got != "chalkos-router vrf prune: failed to remove the device gone\n" {
		t.Errorf("said %q", got)
	}
}
