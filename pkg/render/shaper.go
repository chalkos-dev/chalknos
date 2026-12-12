package render

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/chalkos-dev/chalkos-router/pkg/derive"
	"github.com/chalkos-dev/chalkos-router/pkg/shaper"
	"github.com/chalkos-dev/chalkos/pkg/outputs/render"
	"github.com/chalkos-dev/chalkos/pkg/refusals"
)

// shaperUnitPrefix starts the names of a Shaper's IFB device's units, 00-ifb-<name>.
const shaperUnitPrefix = "00-"

// RouterShaper renders shaper.File, the Shapers' links and devices, into out: none without a
// Shaper.
func RouterShaper(in derive.Input, out string) error {
	m, err := derive.Build(in)
	if err != nil {
		return err
	}
	links, err := m.ShapedLinks()
	if err != nil || len(links) == 0 {
		return err
	}
	shaped := make([]shaper.Link, 0, len(links))
	for _, l := range links {
		shaped = append(shaped, shaper.Link{Interface: l.Spec.Interface, Device: l.Device})
	}
	data, err := json.MarshalIndent(shaped, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, shaper.File), append(data, '\n'), 0o644)
}

// withShaperUnits is docs with a .netdev and a .network 00-ifb-<name> per Shaper: its IFB device,
// up and without addresses, with CAKE at the download rate, and CAKE at the upload rate in the
// Network that networkd picks for the uplink. Both take the line's overhead and the diffserv mode,
// and tell hosts apart by the connections' addresses before NAT, the uplink's by the source, the
// IFB's by the destination, so each host of a LAN gets its share. chalkos-router shaper watch
// redirects what arrives on the uplink to the device. It refuses a link no Network picks, or one
// whose other [Match] keys may not match it, a Network that may match other links, and a Network
// or NetDev that clashes with a device's units or device, or that networkd may pick for a device
// first.
func withShaperUnits(d derive.Model, byKind, docs map[string]any) (map[string]any, error) {
	links, err := d.ShapedLinks()
	if err != nil || len(links) == 0 {
		return docs, err
	}
	units, err := d.Units()
	if err != nil {
		return nil, err
	}
	netdevs, _ := docs["NetDev"].([]any)
	networks, _ := docs["Network"].([]any)
	netdevs, networks = slices.Clone(netdevs), slices.Clone(networks)
	// The upload CAKE of the Networks networkd picks for the links, by the Network's name.
	uploads := map[string]map[string]any{}
	var own []derive.Unit
	for _, l := range links {
		link := l.Spec.Interface
		cs := derive.Candidates(units, link)
		switch {
		case len(cs) == 0:
			return nil, refusals.Errorf("Shaper", l.Name, "spec.interface", "no Network matches %s, whose Network takes the upload's CAKE; give the link a Network", link)
		case cs[0].Narrowed:
			return nil, refusals.Errorf("Network", cs[0].Name, "spec.match", "networkd picks Network %s for %s, the link of Shaper %s, only if its other [Match] keys match it; give the link a Network that matches it by Name= alone", cs[0].Name, link, l.Name)
		case !namesOnly(cs[0], link):
			return nil, refusals.Errorf("Network", cs[0].Name, "spec.match", "Network %s may match other links than %s, the link of Shaper %s, and networkd would shape each; give %s a Network of its own", cs[0].Name, link, l.Name, link)
		}
		unit := shaperUnitPrefix + l.Device
		for _, kind := range []string{"Network", "NetDev"} {
			if documentNamed(byKind, kind, unit) {
				return nil, refusals.Errorf(kind, unit, "metadata.name", "%s %s takes the name of the unit of Shaper %s's device %s; rename the document", kind, unit, l.Name, l.Device)
			}
		}
		if name, _, at, ok := netDevCreating(byKind, func(device string) bool { return device == l.Device }); ok {
			return nil, refusals.Errorf("NetDev", name, at, "NetDev %s creates the device %s, which Shaper %s creates; give the device another name", name, l.Device, l.Name)
		}
		uploads[cs[0].Name] = cake(l, l.Spec.Upload, "dual-src-host", shaper.UploadHandle)
		meta := map[string]any{"name": unit}
		netdevs = append(netdevs, map[string]any{"metadata": meta, "spec": map[string]any{
			"netDev": map[string]any{"kind": "ifb", "name": l.Device},
		}})
		networks = append(networks, map[string]any{"metadata": meta, "spec": map[string]any{
			"match":   map[string]any{"name": l.Device},
			"network": map[string]any{"linkLocalAddressing": "no", "ipv6AcceptRA": "no"},
			"link":    map[string]any{"requiredForOnline": "no"},
			"cake":    cake(l, l.Spec.Download, "dual-dst-host", shaper.DownloadHandle),
		}})
		own = append(own, derive.Unit{Name: unit, Match: derive.NameMatch{Words: []derive.NameWord{{Glob: l.Device, Text: l.Device}}}, Device: true})
	}
	units = append(units, own...)
	derive.SortUnits(units)
	for _, u := range own {
		dev := u.Match.Words[0].Glob
		if c := derive.Candidates(units, dev)[0]; c.Name != u.Name {
			return nil, refusals.Errorf("Network", c.Name, "metadata.name", "Network %s matches the device %s of a Shaper before %s; rename it to sort after %s", c.Name, dev, u.Name, u.Name)
		}
	}
	for i, n := range networks {
		doc, _ := n.(map[string]any)
		name, _ := render.DocumentName("Network", doc)
		if c, ok := uploads[name]; ok {
			spec, _ := doc["spec"].(map[string]any)
			spec = maps.Clone(spec)
			spec["cake"] = c
			doc = maps.Clone(doc)
			doc["spec"] = spec
			networks[i] = doc
		}
	}
	out := maps.Clone(docs)
	out["NetDev"], out["Network"] = netdevs, networks
	return out, nil
}

// cake is a [CAKE] section of the Shaper's at the rate, which tells hosts apart by isolation, of
// the handle that marks it as the Shaper's.
func cake(l derive.ShapedLink, rate, isolation string, handle int) map[string]any {
	c := map[string]any{
		"handle":                 strconv.FormatInt(int64(handle), 16),
		"bandwidth":              rate,
		"priorityQueueingPreset": l.Spec.Diffserv,
		"nat":                    "yes",
		"flowIsolationMode":      isolation,
	}
	if o := l.Overhead; o != nil {
		c["overheadBytes"] = number(o.Bytes)
		c["compensationMode"] = o.Compensation
		if o.MPU > 0 {
			c["mpuBytes"] = number(o.MPU)
		}
	}
	return c
}
