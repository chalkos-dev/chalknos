package main

import (
	"os"
	"testing"

	"github.com/chalkos-dev/chalkos/pkg/hook/hooktest"
)

// TestMain runs the test binary as the hook program when the conformance check runs it.
func TestMain(m *testing.M) {
	if os.Getenv("CHALKNOS_HOOKS_PROGRAM") == "1" {
		main()
		return
	}
	os.Exit(m.Run())
}

// The program keeps the hook protocol: its description, its answers to each hook, and its
// handling of bad requests and deadlines. Without -vtysh, as on an image without FRR, its hooks
// read the kernel alone.
func TestConform(t *testing.T) {
	none := map[string]any{"source": "kernel", "prefix": "", "protocol": "", "table": ""}
	hooktest.Conform(t, hooktest.Program{
		Path: os.Args[0],
		Env:  []string{"CHALKNOS_HOOKS_PROGRAM=1"},
		Calls: []hooktest.Call{
			{Hook: "facts", Want: "RESULT_OK"},
			{Hook: "status", Want: "RESULT_OK"},
			{Hook: "routing", Want: "RESULT_OK"},
			{Hook: "routes", Args: none, Want: "RESULT_OK"},
			{Hook: "routes", Args: map[string]any{"source": "bgp", "prefix": "", "protocol": "", "table": ""}, Want: "RESULT_OK"},
			{Hook: "routes", Args: map[string]any{"source": "ospf", "prefix": "", "protocol": "", "table": ""}, Want: "RESULT_DENIED"},
		},
	})
}
