package derive

import (
	"maps"
	"regexp"
	"slices"

	"github.com/chalkos-dev/chalkos/pkg/outputs/render"
)

// The Network documents as the model reads them: their specs, and the links their [Match]
// sections name.

// networkDocs are the Network documents of in with their specs, in their order.
func networkDocs(in Input) ([]Named[map[string]any], error) {
	out := make([]Named[map[string]any], 0, len(in.Documents["Network"]))
	for _, d := range in.Documents["Network"] {
		doc, _ := d.(map[string]any)
		name, err := render.DocumentName("Network", doc)
		if err != nil {
			return nil, err
		}
		spec, _ := doc["spec"].(map[string]any)
		out = append(out, Named[map[string]any]{Name: name, Spec: spec})
	}
	return out, nil
}

// networkLinks are the interface names in the [Match] sections' Name= of the Network documents,
// sorted and once each, as matchLinks reads them.
func networkLinks(networks []Named[map[string]any]) []string {
	seen := map[string]bool{}
	for _, n := range networks {
		for _, l := range matchLinks(n.Spec) {
			seen[l] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// unitWhitespace are the characters systemd splits a value at, and strips around it.
const unitWhitespace = " \t\n\r"

// PlainInterface is an interface's name without a glob.
var PlainInterface = regexp.MustCompile(`^[A-Za-z0-9_.:@-]{1,15}$`)
