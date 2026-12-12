package track

import (
	"maps"
	"net/netip"
	"testing"
)

// fakeKernel holds the links that are up and the routes of each table.
type fakeKernel struct {
	up     map[string]bool
	routes map[uint32][]netip.Prefix
}

func (k fakeKernel) LinkUp(name string) (bool, error) { return k.up[name], nil }

func (k fakeKernel) HasRoute(table uint32, p netip.Prefix) (bool, error) {
	for _, r := range k.routes[table] {
		if r == p {
			return true, nil
		}
	}
	return false, nil
}

// A router runs at its lowered priority while one of its links is down or its table lacks one of
// its routes, and at its own otherwise.
func TestLowered(t *testing.T) {
	routers := []Router{
		{VRID: 1, Table: 254, Links: []string{"wan0"}, Routes: []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")}, Priority: 50},
		{VRID: 2, Table: 100, Routes: []netip.Prefix{netip.MustParsePrefix("::/0")}, Priority: 20},
	}
	k := fakeKernel{
		up:     map[string]bool{"wan0": true},
		routes: map[uint32][]netip.Prefix{254: {netip.MustParsePrefix("0.0.0.0/0")}, 100: {netip.MustParsePrefix("::/0")}},
	}
	steps := []struct {
		name   string
		change func()
		want   map[int]int
	}{
		{"all up", func() {}, map[int]int{}},
		{"link down", func() { k.up["wan0"] = false }, map[int]int{1: 50}},
		{"route lost", func() { k.routes[100] = nil }, map[int]int{1: 50, 2: 20}},
		{"link up again", func() { k.up["wan0"] = true }, map[int]int{2: 20}},
		{"another table's route", func() { k.routes[100] = []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")} }, map[int]int{2: 20}},
	}
	for _, s := range steps {
		s.change()
		got, why, err := Lowered(k, routers)
		if err != nil || !maps.Equal(got, s.want) || len(why) != len(s.want) {
			t.Errorf("%s: Lowered = %v, %q, %v, want %v", s.name, got, why, err, s.want)
		}
	}
}

// The state file lists the lowered priorities by VRID, and reads back as written; a line that is
// no VRID and priority is refused.
func TestState(t *testing.T) {
	lowered := map[int]int{12: 50, 3: 1}
	text := State(lowered)
	if text != "3 1\n12 50\n" {
		t.Errorf("State = %q", text)
	}
	if got, err := ParseState(text); err != nil || !maps.Equal(got, lowered) {
		t.Errorf("ParseState = %v, %v", got, err)
	}
	if got, err := ParseState(""); err != nil || len(got) != 0 {
		t.Errorf("ParseState of nothing = %v, %v", got, err)
	}
	for _, bad := range []string{"1\n", "1 255\n", "0 50\n", "x 50\n"} {
		if _, err := ParseState(bad); err == nil {
			t.Errorf("ParseState(%q) took it", bad)
		}
	}
}

// Lowered names the first link or route that is down.
func TestLoweredWhy(t *testing.T) {
	routers := []Router{{VRID: 1, Table: 254, Links: []string{"wan0"}, Routes: []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")}, Priority: 50}}
	_, why, err := Lowered(fakeKernel{up: map[string]bool{"wan0": true}}, routers)
	if want := "virtual router 1 at priority 50: table 254 holds no usable route of 0.0.0.0/0"; err != nil || len(why) != 1 || why[0] != want {
		t.Errorf("Lowered = %q, %v, want %q", why, err, want)
	}
	_, why, _ = Lowered(fakeKernel{}, routers)
	if want := "virtual router 1 at priority 50: link wan0 is down"; len(why) != 1 || why[0] != want {
		t.Errorf("Lowered = %q, want %q", why, want)
	}
}
