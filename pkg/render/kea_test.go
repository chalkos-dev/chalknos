package render

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/chalkos-dev/chalknos/pkg/derive/derivetest"
	"github.com/chalkos-dev/chalknos/pkg/keaconf"
)

// testPDHook is the program the tests' DHCPv6 servers record delegated prefixes with.
const testPDHook = "/run/current-system/sw/bin/chalknos-dhcp6-pd"

// The renderer guards, with an internal error, values that Kea's check passes and that would
// panic the renderer or that Kea's option data would read as more values. The validator router
// refuses what spans documents, the rules the rest of what a subnet says wrong, and Kea's check
// what it cannot load.
func TestKeaRefusals(t *testing.T) {
	office := func(more string) any {
		return derivetest.SubnetDoc(t, "office", `{"interfaces": ["lan0"], "subnet": "192.0.2.0/24"`+more+`}`)
	}
	const checked = "; chalkd checks the config against the schemas, the rules and the validators before it renders"
	for name, c := range map[string]struct {
		subnets []any
		want    string
	}{
		"a gateway of no address":     {[]any{office(`, "gateway": "router"`)}, `internal error: DHCPSubnet office: ParseAddr("router"): unable to parse IP`},
		"a boot server of no address": {[]any{office(`, "boot": {"server": "tftp", "bios": "undionly.kpxe", "uefi": null, "ipxe": null}`)}, `internal error: DHCPSubnet office: ParseAddr("tftp"): unable to parse IP`},
		"a DNS server of a zone":      {[]any{office(`, "dns": ["fe80::53%lan0,192.0.2.66"]`)}, `internal error: DHCPSubnet office: spec.dns[0]: "fe80::53%lan0,192.0.2.66" has a zone`},
		"a domain of a comma":         {[]any{office(`, "domain": "lan.example.org,evil.example.org"`)}, `internal error: DHCPSubnet office: "lan.example.org,evil.example.org" is no domain` + checked},
		"a lease with a space":        {[]any{office(`, "leaseTime": "12 h"`)}, `internal error: DHCPSubnet office: leaseTime "12 h" is no number and s, m, h or d` + checked},
	} {
		t.Run(name, func(t *testing.T) {
			refused(t, []string{"kea", testPDHook}, derivetest.KeaDocs(t, c.subnets...), c.want)
		})
	}
}

// The default VRF's subnets render its DHCPv4 server, kea-dhcp4.json, with its control socket and
// lease file. The server answers on the links its subnets name, and a subnet is Kea's number of its
// first address. A subnet of another VRF's links is refused until the router runs a server per VRF.
func TestKeaDefaultVRF(t *testing.T) {
	office := derivetest.SubnetDoc(t, "office", `{"interfaces": ["lan1", "lan0"], "subnet": "192.0.2.0/24", "pools": [{"first": "192.0.2.100", "last": "192.0.2.199"}]}`)
	files, err := unitFiles(t, []string{"kea", testPDHook}, derivetest.KeaDocs(t, office))
	if err != nil {
		t.Fatal(err)
	}
	if names := slices.Sorted(maps.Keys(files)); !slices.Equal(names, []string{"kea-dhcp4.json"}) {
		t.Fatalf("files = %v", names)
	}
	d := decodeKea(t, files["kea-dhcp4.json"]).Dhcp4
	if d == nil || !slices.Equal(d.InterfacesConfig.Interfaces, []string{"lan0", "lan1"}) || len(d.ControlSockets) != 1 || d.ControlSockets[0].SocketName != "/run/kea/dhcp4.sock" || d.LeaseDatabase.Name != "/var/lib/kea/dhcp4.leases" ||
		len(d.Subnet4) != 1 || d.Subnet4[0].ID != 3221225984 || d.Subnet4[0].Subnet.Subnet != "192.0.2.0/24" || d.Subnet4[0].ValidLifetime != 43200 {
		t.Errorf("kea-dhcp4.json = %s", files["kea-dhcp4.json"])
	}
	guests := derivetest.SubnetDoc(t, "guests", `{"interfaces": ["vlan20"], "subnet": "192.0.2.0/24", "leaseTime": "1h"}`)
	refused(t, []string{"kea", testPDHook}, derivetest.KeaDocs(t, office, guests),
		"DHCPSubnet/guests: spec.interfaces: its links are in VRF guest; the router's DHCP servers serve the default VRF's links alone until it runs a DHCP server per VRF")
}

// A subnet's boot files become client classes that the subnet evaluates once Kea chose it: iPXE
// first, then UEFI and BIOS, which leave iPXE's clients alone only when an iPXE file exists. BIOS
// and UEFI files take the boot server as next server; an iPXE script of an HTTP URL needs none.
func TestKeaBootClasses(t *testing.T) {
	render := func(boot string) string {
		t.Helper()
		files, err := unitFiles(t, []string{"kea", testPDHook}, derivetest.KeaDocs(t,
			derivetest.SubnetDoc(t, "office", `{"interfaces": ["lan0"], "subnet": "192.0.2.0/24", "boot": `+boot+`}`),
		))
		if err != nil {
			t.Fatal(err)
		}
		return files["kea-dhcp4.json"]
	}
	config := render(`{"server": "192.0.2.5", "bios": "undionly.kpxe", "uefi": "ipxe.efi", "ipxe": null}`)
	for _, want := range []string{
		`"evaluate-additional-classes": [
          "office-uefi",
          "office-bios"
        ]`,
		`"test": "(option[93].hex == 0x0007 or option[93].hex == 0x0009)"`,
		`"test": "option[93].hex == 0x0000"`,
		`"next-server": "192.0.2.5"`,
	} {
		if !strings.Contains(config, want) {
			t.Errorf("kea-dhcp4.json lacks %s:\n%s", want, config)
		}
	}
	if strings.Contains(config, "office-ipxe") {
		t.Errorf("kea-dhcp4.json has an iPXE class:\n%s", config)
	}
	config = render(`{"server": null, "bios": null, "uefi": null, "ipxe": "http://192.0.2.5/boot.ipxe"}`)
	if !strings.Contains(config, `"test": "substring(option[77].hex, 0, 4) == 'iPXE'"`) || strings.Contains(config, "next-server") {
		t.Errorf("kea-dhcp4.json lacks the iPXE class or has a next server:\n%s", config)
	}
}

// decodeKea decodes a rendered Kea config.
func decodeKea(t *testing.T, data string) keaconf.Config {
	t.Helper()
	var c keaconf.Config
	if err := json.Unmarshal([]byte(data), &c); err != nil {
		t.Fatal(err)
	}
	return c
}
