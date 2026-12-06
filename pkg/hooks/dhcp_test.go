package hooks

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/chalkos-dev/chalkos/pkg/hook/display"
)

// keaServer answers each connection to the control socket at path with answer, or with nothing
// when answer is empty.
func keaServer(t *testing.T, path, answer string) {
	t.Helper()
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				buf := make([]byte, 256)
				_, _ = conn.Read(buf)
				_, _ = io.WriteString(conn, answer)
			}()
		}
	}()
}

// writeFile writes content to dir/name.
func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The status shows each subnet of the configs the output kea rendered, the default VRF's server
// first, DHCPv4's before DHCPv6's, with the addresses it leased of its pools and the prefixes it
// delegated; a server that does not answer is a problem, and its subnets' counts are unknown.
func TestStatusDHCP(t *testing.T) {
	kea, run := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(run, "kea"), 0o750); err != nil {
		t.Fatal(err)
	}
	writeFile(t, kea, "kea-dhcp4.json", `{"Dhcp4": {"subnet4": [{"id": 3221225984, "subnet": "192.0.2.0/24", "user-context": {"name": "office"}}]}}`)
	writeFile(t, kea, "kea-dhcp6-access.json", `{"Dhcp6": {"subnet6": [{"id": 5, "subnet": "2001:db8:2::/64", "user-context": {"name": "customers"}}]}}`)
	writeFile(t, kea, "kea-dhcp4-guest.json", `{"Dhcp4": {"subnet4": [{"id": 7, "subnet": "198.51.100.0/24", "user-context": {"name": "guests"}}]}}`)
	keaServer(t, filepath.Join(run, "kea", "dhcp4.sock"), `{"result": 0, "arguments": {"subnet[3221225984].assigned-addresses": [[2, "2026-12-06 10:00:00.000000"]], "subnet[3221225984].total-addresses": [[100, "2026-12-06 10:00:00.000000"]]}}`)
	keaServer(t, filepath.Join(run, "kea", "dhcp6-access.sock"), `{"result": 0, "arguments": {"subnet[5].assigned-nas": [[0, "x"]], "subnet[5].total-nas": [[0, "x"]], "subnet[5].assigned-pds": [[1, "x"]], "subnet[5].total-pds": [[256, "x"]]}}`)
	keaServer(t, filepath.Join(run, "kea", "dhcp4-guest.sock"), "")

	h := New(Options{KeaDir: kea, RunDir: run})
	s, err := display.Decode(call(t, h, "status", nil).GetFacts().AsMap())
	if err != nil || len(s.Blocks) != 1 {
		t.Fatalf("status = %+v, %v", s, err)
	}
	b := s.Blocks[0]
	want := [][]string{
		{"default", "ipv4", "office", "192.0.2.0/24", "2/100", "-"},
		{"guest", "ipv4", "guests", "198.51.100.0/24", "unknown", "unknown"},
		{"access", "ipv6", "customers", "2001:db8:2::/64", "0/0", "1/256"},
	}
	if b.Line != "dhcp:" || !b.Problem || b.Table == nil || !reflect.DeepEqual(b.Table.Columns, []string{"VRF", "FAMILY", "SUBNET", "RANGE", "LEASED", "DELEGATED"}) || !reflect.DeepEqual(b.Table.Rows, want) {
		t.Errorf("dhcp block = %+v %+v, want rows %q", b, b.Table, want)
	}

	if s, _ := display.Decode(call(t, New(Options{}), "status", nil).GetFacts().AsMap()); len(s.Blocks) != 0 {
		t.Errorf("an image without DHCP shows %+v", s)
	}
}
