package render

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/chalkos-dev/chalkos-router/pkg/derive"
	"github.com/chalkos-dev/chalkos-router/pkg/shaper"
)

// RouterShaper renders shaper.File, the Shapers' links with their devices, rates, overheads and
// diffserv modes, into out: none without a Shaper.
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
		shaped = append(shaped, shaper.Link{Interface: l.Spec.Interface, Device: l.Device, Upload: l.Spec.Upload, Download: l.Spec.Download, Overhead: l.Overhead, Diffserv: l.Spec.Diffserv})
	}
	data, err := json.MarshalIndent(shaped, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, shaper.File), append(data, '\n'), 0o644)
}
