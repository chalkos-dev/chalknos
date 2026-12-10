package hooks

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/chalkos-dev/chalkos/pkg/hook/display"
	"github.com/chalkos-dev/chalkos/pkg/tool"
)

// lldpAskTimeout bounds the question to networkd, whose varlink client waits longer than a hook
// call may run, so that the status comes in time.
const lldpAskTimeout = 2 * time.Second

// lldpLinks is networkctl lldp --json=short's answer: the neighbours networkd learned, by link.
type lldpLinks struct {
	Neighbors []struct {
		InterfaceName string
		Neighbors     []struct {
			SystemName, PortID, ChassisID string
		}
	}
}

// lldpBlock is the LLDP neighbours networkd learned on the links whose Network receives LLDP, a
// row per neighbour, by interface. An image without networkctl, or a router that learned none,
// shows none.
func (h *Hooks) lldpBlock(ctx context.Context) (display.Block, bool) {
	if h.o.Networkctl == "" {
		return display.Block{}, false
	}
	ctx, cancel := context.WithTimeout(ctx, lldpAskTimeout)
	defer cancel()
	out, err := tool.Run(ctx, h.o.Run, h.o.Networkctl, "lldp", "--json=short")
	var links lldpLinks
	if err == nil {
		err = json.Unmarshal(out, &links)
	}
	if err != nil {
		return display.Block{Line: "lldp: unknown: " + err.Error(), Problem: true}, true
	}
	t := &display.Table{Columns: []string{"INTERFACE", "SYSTEM", "PORT", "CHASSIS"}}
	for _, l := range links.Neighbors {
		for _, n := range l.Neighbors {
			t.Rows = append(t.Rows, []string{l.InterfaceName, cmp.Or(n.SystemName, "-"), cmp.Or(n.PortID, "-"), cmp.Or(n.ChassisID, "-")})
		}
	}
	if len(t.Rows) == 0 {
		return display.Block{}, false
	}
	slices.SortFunc(t.Rows, slices.Compare)
	return display.Block{Line: "lldp:", Table: t}, true
}
