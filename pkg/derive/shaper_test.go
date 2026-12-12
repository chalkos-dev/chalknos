package derive

import (
	"strings"
	"testing"
)

// A Shaper's device is ifb-<name>, and its overhead the framing tc-cake's keyword of its name
// sets; a Network that sets a cake or a qDisc of the shaped link is refused.
func TestShapedLinks(t *testing.T) {
	shapers := []any{
		routerDoc(t, "Shaper", "wan", `{"interface": "wan0", "upload": "40M", "download": "250M", "overhead": "pppoe-ptm", "diffserv": "diffserv4"}`),
		routerDoc(t, "Shaper", "lte", `{"interface": "lte0", "upload": "5M", "download": "20M", "diffserv": "diffserv3"}`),
	}
	m, err := Build(inputOf(map[string][]any{"Shaper": shapers, "Network": {doc(t, "Network", "20-wan0", `{"match": {"name": "wan0"}}`)}}))
	if err != nil {
		t.Fatal(err)
	}
	links, err := m.ShapedLinks()
	if err != nil || len(links) != 2 {
		t.Fatalf("ShapedLinks = %+v, %v", links, err)
	}
	if l := links[0]; l.Device != "ifb-wan" || l.Overhead == nil || *l.Overhead != (Overhead{Bytes: 30, Compensation: "ptm"}) {
		t.Errorf("wan = %+v", l)
	}
	if l := links[1]; l.Device != "ifb-lte" || l.Overhead != nil {
		t.Errorf("lte = %+v", l)
	}

	m, err = Build(inputOf(map[string][]any{"Shaper": shapers[:1], "Network": {doc(t, "Network", "20-wan0", `{"match": {"name": "wan0"}, "cake": {"bandwidth": "40M"}}`)}}))
	if err != nil {
		t.Fatal(err)
	}
	const want = "Network 20-wan0 sets a cake of wan0, whose queueing disciplines Shaper wan sets; drop it from the Network"
	if _, err := m.ShapedLinks(); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("error %v, want %q", err, want)
	}
}
