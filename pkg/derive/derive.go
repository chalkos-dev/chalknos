// Package derive is the model of the router flavor's kinds that its renderers and validator read:
// the documents of a renderer's input, decoded into the kinds' specs with their schema defaults.
package derive

import (
	"encoding/json"
	"io"
	"reflect"
	"regexp"

	"github.com/chalkos-dev/chalkos/pkg/outputs/render"
	"github.com/chalkos-dev/chalkos/pkg/refusals"
)

// Group is the API group of the router flavor's kinds, which the project keeps for chalknos.
const Group = "nos.chalkos.dev"

// Input is what a renderer reads on standard input: the node's name and the documents of each
// kind it takes, with their schema defaults.
type Input struct {
	Node struct {
		Name string `json:"name"`
	} `json:"node"`
	Documents map[string][]any `json:"documents"`
}

// Read decodes a renderer's input from r.
func Read(r io.Reader) (Input, error) {
	var in Input
	if err := json.NewDecoder(r).Decode(&in); err != nil {
		return Input{}, render.InternalErrorf("the input: %w", err)
	}
	return in, nil
}

// Named is the spec of a document, with the document's name.
type Named[T any] = render.Named[T]

// Model is the router's view of a node's config: each router kind's documents in the input's
// order, which chalkd sorts by name.
type Model struct {
	Routers  []Named[RouterSpec]
	Zones    []Named[ZoneSpec]
	Policies []Named[PolicySpec]
	Sets     []Named[AddressSetSpec]
	NAT      []Named[NATSpec]
}

// Build decodes the router kinds' documents of in.
func Build(in Input) (Model, error) {
	var m Model
	var err error
	if m.Routers, err = decodeKind[RouterSpec](in, "Router"); err != nil {
		return m, err
	}
	if m.Zones, err = decodeKind[ZoneSpec](in, "FirewallZone"); err != nil {
		return m, err
	}
	if m.Policies, err = decodeKind[PolicySpec](in, "FirewallPolicy"); err != nil {
		return m, err
	}
	if m.Sets, err = decodeKind[AddressSetSpec](in, "AddressSet"); err != nil {
		return m, err
	}
	m.NAT, err = decodeKind[NATSpec](in, "NATRule")
	return m, err
}

// decodeKind decodes the documents of kind. The schemas give each field the type of its Go field,
// and the values its enums, formats and patterns take, so a spec that does not decode, or holds a
// value checkDecoded refuses, is one chalkd did not check.
func decodeKind[T any](in Input, kind string) ([]Named[T], error) {
	docs := in.Documents[kind]
	out := make([]Named[T], 0, len(docs))
	for _, d := range docs {
		obj, _ := d.(map[string]any)
		name, err := render.DocumentName(kind, obj)
		if err != nil {
			return nil, err
		}
		// The ruleset writes the name unquoted in the names of its sets and chains.
		if !refusals.DocumentName.MatchString(name) {
			return nil, render.InternalErrorf("a %s document: %q is no document name, which nftables takes in the names of sets and chains", kind, name)
		}
		data, err := json.Marshal(obj["spec"])
		if err != nil {
			return nil, err
		}
		var spec T
		err = json.Unmarshal(data, &spec)
		if err == nil {
			err = checkDecoded("spec", reflect.ValueOf(spec))
		}
		if err != nil {
			return nil, render.InternalErrorf("%s %s: %w", kind, name, err)
		}
		out = append(out, Named[T]{Name: name, Spec: spec})
	}
	return out, nil
}

// Router is the node's Router, or the kind's defaults when its config holds none. A node holds
// one Router at most, as the kind takes one document.
func (m Model) Router() RouterSpec {
	if len(m.Routers) == 0 {
		return DefaultRouter()
	}
	return m.Routers[0].Spec
}

// DefaultRouter is the Router of a node whose config holds none: the kind's defaults.
func DefaultRouter() RouterSpec {
	var r RouterSpec
	r.Forwarding.IPv4, r.Forwarding.IPv6 = true, true
	r.RPFilter, r.ECMPHash = "loose", "l4"
	return r
}

// InterfaceName is an interface's name, or a glob of names: a prefix and `*`, the one wildcard
// nftables matches.
var InterfaceName = regexp.MustCompile(`^(?:[A-Za-z0-9_.:@-]{1,15}|[A-Za-z0-9_.:@-]{0,14}[*])$`)
