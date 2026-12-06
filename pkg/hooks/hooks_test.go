package hooks

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/chalkos-dev/chalknos/pkg/kernel"
	hookv1 "github.com/chalkos-dev/chalkos/pkg/api/hook/v1"
	"github.com/chalkos-dev/chalkos/pkg/hook"
	"github.com/chalkos-dev/chalkos/pkg/hook/display"
	"github.com/chalkos-dev/chalkos/pkg/tool/tooltest"
)

// recording is a vtysh answer FRR 10.7 gave, of pkg/frr/status's recordings.
func recording(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "frr", "status", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// call runs the hook of h with args as chalkd does, through the hook protocol, and returns its
// answer.
func call(t *testing.T, h *Hooks, name string, args map[string]any) *hookv1.RunResponse {
	t.Helper()
	a, err := structpb.NewStruct(args)
	if err != nil {
		t.Fatal(err)
	}
	req, err := protojson.Marshal(&hookv1.ProgramRequest{ApiVersion: hook.APIVersion, Method: hookv1.ProgramRequest_METHOD_RUN, Self: "r1",
		Run: &hookv1.RunRequest{Hook: name, Args: a, Attempt: 1}})
	if err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if status := hook.ServeIO(context.Background(), bytes.NewReader(req), &out, &errOut, h.Handlers()...); status != 0 {
		t.Fatalf("%s exited %d: %s", name, status, errOut.String())
	}
	var resp hookv1.ProgramResponse
	if err := protojson.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	return resp.GetRun()
}

// fabric is a router whose vtysh answers with the sessions of an edge: one established on eth1,
// one idle on eth2 and a transit peer that is active.
func fabric(t *testing.T) *Hooks {
	run := &tooltest.Runner{Rules: []tooltest.Rule{{Prefix: "/frr/vtysh -c show bgp vrf all neighbors json", Out: recording(t, "neighbors.json")}}}
	return New(Options{Run: run, Vtysh: "/frr/vtysh"})
}

// The status shows the sessions in a table, a problem while one is down; a router without FRR
// shows nothing, and one whose FRR does not answer says so.
func TestStatus(t *testing.T) {
	r := call(t, fabric(t), "status", nil)
	s, err := display.Decode(r.GetFacts().AsMap())
	if err != nil || r.GetResult() != hookv1.RunResponse_RESULT_OK || len(s.Blocks) != 1 {
		t.Fatalf("status = %v, %v", r, err)
	}
	b := s.Blocks[0]
	if b.Line != "bgp:" || !b.Problem || len(b.Table.Rows) != 4 ||
		!reflect.DeepEqual(b.Table.Rows[0], []string{"default", "fabric", "eth1", "Established", "1h2m3s", "1", "2", "up"}) ||
		!reflect.DeepEqual(b.Table.Rows[1], []string{"default", "fabric", "eth2", "Idle", "-", "0", "0", "down"}) {
		t.Errorf("bgp block = %+v", b)
	}

	plain := call(t, New(Options{}), "status", nil)
	if s, _ := display.Decode(plain.GetFacts().AsMap()); len(s.Blocks) != 0 {
		t.Errorf("status without FRR = %+v", s)
	}

	down := New(Options{Run: &tooltest.Runner{Rules: []tooltest.Rule{{Prefix: "/frr/vtysh", Err: errors.New("bgpd is not running")}}}, Vtysh: "/frr/vtysh"})
	s, _ = display.Decode(call(t, down, "status", nil).GetFacts().AsMap())
	if len(s.Blocks) != 1 || !s.Blocks[0].Problem || s.Blocks[0].Line != "bgp: unknown: bgpd is not running" {
		t.Errorf("status without bgpd = %+v", s)
	}
}

// The facts list each session, established or not; routing denies while one is down, and asks
// again while FRR does not answer.
func TestFactsAndRouting(t *testing.T) {
	r := call(t, fabric(t), "facts", nil)
	facts := r.GetFacts().AsMap()
	peers, _ := facts["peers"].([]any)
	if r.GetResult() != hookv1.RunResponse_RESULT_OK || facts["bgp"] != true || len(peers) != 4 {
		t.Fatalf("facts = %v", r)
	}
	if first := peers[0].(map[string]any); first["name"] != "fabric" || first["established"] != true {
		t.Errorf("first peer = %v", first)
	}
	routing := call(t, fabric(t), "routing", nil)
	if routing.GetResult() != hookv1.RunResponse_RESULT_DENIED || routing.GetReason().GetReason() != PeerDown ||
		!strings.Contains(routing.GetMessage(), "fabric (eth2) Idle") || !strings.Contains(routing.GetMessage(), "transit (203.0.113.254) Active") {
		t.Errorf("routing = %v", routing)
	}
	if r := call(t, New(Options{}), "routing", nil); r.GetResult() != hookv1.RunResponse_RESULT_OK {
		t.Errorf("routing without FRR = %v", r)
	}
	down := New(Options{Run: &tooltest.Runner{Rules: []tooltest.Rule{{Prefix: "/frr/vtysh", Err: errors.New("bgpd is not running")}}}, Vtysh: "/frr/vtysh"})
	for _, name := range []string{"facts", "routing"} {
		if r := call(t, down, name, nil); r.GetResult() != hookv1.RunResponse_RESULT_RETRY {
			t.Errorf("%s without bgpd = %v", name, r)
		}
	}
}

// routes lists the kernel's routes that the filter keeps, or BGP's selected paths within the
// prefix, a row each; a source or filter it does not take is denied.
func TestRoutes(t *testing.T) {
	var filter kernel.Filter
	h := New(Options{
		Run: &tooltest.Runner{Rules: []tooltest.Rule{
			{Prefix: "/frr/vtysh -c show bgp ipv6 unicast detail json", Out: recording(t, "ipv6-detail.json")},
			{Prefix: "/frr/vtysh -c show bgp ipv4 unicast detail json", Out: recording(t, "ipv4-detail.json")},
		}},
		Vtysh: "/frr/vtysh",
		KernelRoutes: func(f kernel.Filter, limit int) ([]*kernel.KernelRoute, error) {
			filter = f
			return []*kernel.KernelRoute{{Destination: "::/0", Type: "unicast", Protocol: "bgp", Table: 254, Metric: 20,
				NextHops: []*kernel.NextHop{{Gateway: "fe80::1", Interface: "eth1", Weight: 1}, {Gateway: "fe80::2", Interface: "eth2", Weight: 1}}}}, nil
		},
	})
	r := call(t, h, "routes", map[string]any{"source": "kernel", "prefix": "::/0", "protocol": "bgp", "table": ""})
	rows, _ := r.GetFacts().AsMap()["routes"].([]any)
	want := map[string]any{"destination": "::/0", "type": "unicast", "protocol": "bgp", "table": "254", "metric": "20", "nextHops": "fe80::1 on eth1 (weight 1), fe80::2 on eth2 (weight 1)"}
	if r.GetResult() != hookv1.RunResponse_RESULT_OK || len(rows) != 1 || !reflect.DeepEqual(rows[0], want) || filter.Prefix().String() != "::/0" {
		t.Errorf("kernel routes = %v", r)
	}

	r = call(t, h, "routes", map[string]any{"source": "bgp", "prefix": "", "protocol": "", "table": ""})
	rows, _ = r.GetFacts().AsMap()["routes"].([]any)
	if r.GetResult() != hookv1.RunResponse_RESULT_OK || len(rows) == 0 {
		t.Fatalf("bgp routes = %v", r)
	}
	if first := rows[0].(map[string]any); first["best"] != "*" || first["prefix"] == "" {
		t.Errorf("first BGP path = %v", first)
	}

	for _, args := range []map[string]any{
		{"source": "ospf", "prefix": "", "protocol": "", "table": ""},
		{"source": "kernel", "prefix": "2001:db8::", "protocol": "", "table": ""},
		{"source": "kernel", "prefix": "", "protocol": "", "table": "mine"},
	} {
		if r := call(t, h, "routes", args); r.GetResult() != hookv1.RunResponse_RESULT_DENIED || r.GetReason().GetReason() != BadArgs {
			t.Errorf("routes %v = %v", args, r)
		}
	}
	if r := call(t, New(Options{}), "routes", map[string]any{"source": "bgp", "prefix": "", "protocol": "", "table": ""}); r.GetResult() != hookv1.RunResponse_RESULT_OK || r.GetMessage() != "the image runs no BGP" {
		t.Errorf("bgp routes without FRR = %v", r)
	}
}
