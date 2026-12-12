package derive

import (
	"errors"
	"slices"

	"github.com/chalkos-dev/chalkos/pkg/refusals"
)

// ShaperDevicePrefix starts the name of a Shaper's IFB device, ifb-<name>.
const ShaperDevicePrefix = "ifb-"

// Overhead is the framing of a Shaper's line, which CAKE adds to each packet before it counts the
// rate: Bytes per packet, packets of MPU bytes at least, and Compensation, none, ATM's cells or
// PTM's 64/65 encoding.
type Overhead struct {
	Bytes        int    `json:"bytes"`
	MPU          int    `json:"mpu"`
	Compensation string `json:"compensation"`
}

// overheads are the framings a Shaper names, as tc-cake's keywords of the same names set them.
var overheads = map[string]Overhead{
	"ethernet":     {Bytes: 38, MPU: 84, Compensation: "none"},
	"docsis":       {Bytes: 18, MPU: 64, Compensation: "none"},
	"pppoe-ptm":    {Bytes: 30, Compensation: "ptm"},
	"bridged-ptm":  {Bytes: 22, Compensation: "ptm"},
	"conservative": {Bytes: 48, Compensation: "atm"},
}

// ShapedLink is a Shaper document with its IFB device and its line's overhead, nil for none.
type ShapedLink struct {
	Name     string
	Spec     ShaperSpec
	Device   string
	Overhead *Overhead
}

// ShapedLinks returns the Shaper documents with their devices. It refuses a link whose Network,
// the one networkd picks for it, sets a cake or a qDisc of its own, as the Shaper sets the link's
// queueing disciplines.
func (d Model) ShapedLinks() ([]ShapedLink, error) {
	if len(d.Shapers) == 0 {
		return nil, nil
	}
	units, err := d.Units()
	if err != nil {
		return nil, err
	}
	var errs []error
	out := make([]ShapedLink, 0, len(d.Shapers))
	for _, s := range d.Shapers {
		if cs := Candidates(units, s.Spec.Interface); len(cs) > 0 {
			if i := slices.IndexFunc(d.networkDocs, func(n Named[map[string]any]) bool { return n.Name == cs[0].Name }); i >= 0 {
				for _, section := range []string{"cake", "qDisc"} {
					if _, ok := d.networkDocs[i].Spec[section]; ok {
						errs = append(errs, refusals.Errorf("Network", cs[0].Name, "spec."+section, "Network %s sets a %s of %s, whose queueing disciplines Shaper %s sets; drop it from the Network", cs[0].Name, section, s.Spec.Interface, s.Name))
					}
				}
			}
		}
		l := ShapedLink{Name: s.Name, Spec: s.Spec, Device: ShaperDevicePrefix + s.Name}
		if s.Spec.Overhead != nil {
			o := overheads[*s.Spec.Overhead]
			l.Overhead = &o
		}
		out = append(out, l)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return out, nil
}
