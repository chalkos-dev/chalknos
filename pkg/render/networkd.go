package render

import (
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/chalkos-dev/chalknos/pkg/derive"
	"github.com/chalkos-dev/chalkos/pkg/outputs/networkd"
	"github.com/chalkos-dev/chalkos/pkg/outputs/render"
	"github.com/chalkos-dev/chalkos/pkg/refusals"
)

// RouterNetworkd renders the networkd documents of in to out as chalkos's own networkd output does,
// with chalkos's renderer and the networkd schemas of the directory schemas, plus the units of the
// VRFs and of policy routing: it adds them to the documents before they are rendered.
func RouterNetworkd(schemas string, in derive.Input, out string) error {
	d, err := derive.Build(in)
	if err != nil {
		return err
	}
	byKind := make(map[string]any, len(in.Documents))
	for kind, docs := range in.Documents {
		byKind[kind] = docs
	}
	docs, err := withVRFUnits(d.VRFs, d.Membership.Networks, byKind)
	if err != nil {
		return err
	}
	if docs, err = withPolicyRoutes(d, docs); err != nil {
		return err
	}
	units, err := networkd.Render(schemas, docs)
	if err != nil {
		return err
	}
	return units.Write(out)
}

// number is n as a JSON number, as the renderer's input holds numbers.
func number[N uint32 | int](n N) json.Number { return json.Number(strconv.FormatUint(uint64(n), 10)) }

// withVRFUnits is byKind with each VRF's 00-vrf-<name>.netdev, of Kind=vrf and the VRF's table, and
// 00-vrf-<name>.network, which brings the device up, leaves it out of the online state and ends the
// table in unreachable defaults, and VRF= in each Network that networks puts in a VRF and that sets
// none itself. It refuses a networkd document of a VRF unit's name and a NetDev that creates a
// device of a VRF's name by any [NetDev] section or Name= value.
func withVRFUnits(vrfs []derive.Named[derive.VRFSpec], networks map[string]string, byKind map[string]any) (map[string]any, error) {
	isVRF := func(name string) bool {
		return slices.ContainsFunc(vrfs, func(v derive.Named[derive.VRFSpec]) bool { return v.Name == name })
	}
	for _, kind := range []string{"NetDev", "Network"} {
		docs, _ := byKind[kind].([]any)
		for _, d := range docs {
			doc, _ := d.(map[string]any)
			name, err := render.DocumentName(kind, doc)
			if err != nil {
				return nil, err
			}
			if v, ok := strings.CutPrefix(name, derive.VRFUnitPrefix); ok && isVRF(v) {
				return nil, refusals.Errorf(kind, name, "metadata.name", "%s %s takes the name of VRF %s's units; rename the document", kind, name, v)
			}
		}
	}
	if name, device, at, ok := netDevCreating(byKind, isVRF); ok {
		return nil, refusals.Errorf("NetDev", name, at, "NetDev %s creates the device %s, which VRF %s creates; rename the VRF or the NetDev", name, device, device)
	}
	netdevs, _ := byKind["NetDev"].([]any)
	docs, _ := byKind["Network"].([]any)
	netdevs, docs = slices.Clone(netdevs), slices.Clone(docs)
	for i, d := range docs {
		doc, _ := d.(map[string]any)
		name, _ := render.DocumentName("Network", doc)
		spec, _ := doc["spec"].(map[string]any)
		own, _, _ := derive.NetworkVRF(name, spec)
		if vrf, ok := networks[name]; ok && own != vrf {
			docs[i] = withNetworkVRF(doc, vrf)
		}
	}
	for _, v := range vrfs {
		unit := map[string]any{"name": derive.VRFUnitPrefix + v.Name}
		netdevs = append(netdevs, map[string]any{"metadata": unit, "spec": map[string]any{
			"netDev": map[string]any{"kind": "vrf", "name": v.Name},
			"vrf":    map[string]any{"table": number(v.Spec.Table)},
		}})
		docs = append(docs, map[string]any{"metadata": unit, "spec": map[string]any{
			"match": map[string]any{"name": v.Name},
			"link":  map[string]any{"requiredForOnline": "no"},
			"route": unreachableDefaults(v.Spec.Table),
		}})
	}
	out := maps.Clone(byKind)
	if out == nil {
		out = map[string]any{}
	}
	out["NetDev"], out["Network"] = netdevs, docs
	return out, nil
}

// vrfDefaultMetric is the metric of the unreachable default routes that end a VRF's table. FRR
// reads a kernel route's metric as a distance in its highest byte, so it takes this one for
// distance 255, and a default route of BGP or of a member's Network wins over it.
const vrfDefaultMetric = "4278198272"

// unreachableDefaults are the [Route] sections of a VRF device's .network that end the VRF's table
// in unreachable default routes of both families. A lookup that the VRF's table does not answer
// goes on to the main table otherwise, so the VRF's traffic would follow the default VRF's routes
// and the loose reverse-path filter would accept sources that only the default VRF reaches.
func unreachableDefaults(table uint32) []any {
	t := number(table)
	var routes []any
	for _, destination := range []string{"0.0.0.0/0", "::/0"} {
		routes = append(routes, map[string]any{
			"type":        "unreachable",
			"destination": destination,
			"table":       t,
			"metric":      json.Number(vrfDefaultMetric),
		})
	}
	return routes
}

// withNetworkVRF is a copy of the Network document doc that gives its links VRF=vrf: as the last
// VRF= of the last [Network] section that has one, else in its first [Network] section, which
// it gains when it has none.
func withNetworkVRF(doc map[string]any, vrf string) map[string]any {
	spec, _ := doc["spec"].(map[string]any)
	spec = maps.Clone(spec)
	if spec == nil {
		spec = map[string]any{}
	}
	list, isList := spec["network"].([]any)
	sections := slices.Clone(list)
	if !isList || len(sections) == 0 {
		sections = []any{spec["network"]}
		if isList {
			sections = []any{nil}
		}
	}
	at := 0
	for i, s := range sections {
		if section, _ := s.(map[string]any); section["vrf"] != nil {
			at = i
		}
	}
	section, _ := sections[at].(map[string]any)
	section = maps.Clone(section)
	if section == nil {
		section = map[string]any{}
	}
	if old := section["vrf"]; old != nil {
		section["vrf"] = append(slices.Clone(render.OneOrMany(old)), vrf)
	} else {
		section["vrf"] = vrf
	}
	sections[at] = section
	if isList {
		spec["network"] = sections
	} else {
		spec["network"] = sections[0]
	}
	out := maps.Clone(doc)
	out["spec"] = spec
	return out
}

// documentNamed reports whether a document of kind in byKind is named name.
func documentNamed(byKind map[string]any, kind, name string) bool {
	docs, _ := byKind[kind].([]any)
	return slices.ContainsFunc(docs, func(d any) bool {
		doc, _ := d.(map[string]any)
		n, _ := render.DocumentName(kind, doc)
		return n == name
	})
}

// netDevCreating finds a NetDev of byKind that creates a device is reports, by any [NetDev] section
// or Name= value: the document, the device and the path of its name.
func netDevCreating(byKind map[string]any, is func(device string) bool) (doc, device, path string, ok bool) {
	netdevs, _ := byKind["NetDev"].([]any)
	for _, d := range netdevs {
		m, _ := d.(map[string]any)
		name, _ := render.DocumentName("NetDev", m)
		spec, _ := m["spec"].(map[string]any)
		for si, s := range render.OneOrMany(spec["netDev"]) {
			section, _ := s.(map[string]any)
			for ni, n := range render.OneOrMany(section["name"]) {
				if device, _ := n.(string); is(device) {
					return name, device, render.ItemPath(render.ItemPath("spec.netDev", spec["netDev"], si)+".name", section["name"], ni), true
				}
			}
		}
	}
	return "", "", "", false
}
