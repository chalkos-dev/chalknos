// Package derive is the model of the router flavor's kinds that its renderers and validator read:
// the documents of a renderer's input, decoded into the kinds' specs with their schema defaults.
package derive

import (
	"encoding/json"
	"io"
	"slices"

	"github.com/chalkos-dev/chalkos/pkg/outputs/render"
)

// Group is the API group of the router flavor's kinds, which the project keeps for chalknos.
const Group = "nos.chalkos.dev"

// Input is what a renderer reads on standard input: the node's name and the documents of each
// kind it takes, with their schema defaults.
type Input struct {
	Node struct {
		Name string `json:"name"`
	} `json:"node"`
	Documents map[string][]json.RawMessage `json:"documents"`
}

// Read decodes a renderer's input from r.
func Read(r io.Reader) (Input, error) {
	var in Input
	if err := json.NewDecoder(r).Decode(&in); err != nil {
		return Input{}, render.InternalErrorf("the input: %w", err)
	}
	return in, nil
}

// RouterSpec is a Router document's spec.
type RouterSpec struct {
	Forwarding struct {
		IPv4 bool `json:"ipv4"`
		IPv6 bool `json:"ipv6"`
	} `json:"forwarding"`
	RPFilter     string `json:"rpFilter"`
	ECMPHash     string `json:"ecmpHash"`
	ConntrackMax *int64 `json:"conntrackMax"`
}

// Router is the node's Router, or the kind's defaults when its config holds none. A node holds
// one Router at most, as the kind takes one document.
func (in Input) Router() (RouterSpec, error) {
	docs := in.Documents["Router"]
	if len(docs) == 0 {
		return DefaultRouter(), nil
	}
	var doc struct {
		Metadata struct {
			Name string `json:"name"`
		} `json:"metadata"`
		Spec RouterSpec `json:"spec"`
	}
	if err := json.Unmarshal(docs[0], &doc); err != nil {
		return RouterSpec{}, render.InternalErrorf("a Router: %w", err)
	}
	r := doc.Spec
	if err := oneOf(doc.Metadata.Name, "rpFilter", r.RPFilter, "off", "loose", "strict"); err != nil {
		return RouterSpec{}, err
	}
	if err := oneOf(doc.Metadata.Name, "ecmpHash", r.ECMPHash, "l3", "l4"); err != nil {
		return RouterSpec{}, err
	}
	return r, nil
}

// DefaultRouter is the Router of a node whose config holds none: the kind's defaults.
func DefaultRouter() RouterSpec {
	var r RouterSpec
	r.Forwarding.IPv4, r.Forwarding.IPv6 = true, true
	r.RPFilter, r.ECMPHash = "loose", "l4"
	return r
}

// oneOf guards an enum field, which the schema holds to its values.
func oneOf(name, field, v string, values ...string) error {
	if slices.Contains(values, v) {
		return nil
	}
	return render.InternalErrorf("Router %s: spec.%s: %q is none of %v", name, field, v, values)
}
