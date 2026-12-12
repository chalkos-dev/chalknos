package shaper

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// fakeKernel holds the owned redirects by link, and the links and devices that exist.
type fakeKernel struct {
	exists    map[string]bool
	redirects map[string]string
}

func (k *fakeKernel) Redirect(link, device string) error {
	if k.exists[link] && k.exists[device] {
		k.redirects[link] = device
	}
	return nil
}

func (k *fakeKernel) Redirects() (map[string]string, error) { return maps.Clone(k.redirects), nil }

func (k *fakeKernel) Unredirect(link string) error {
	delete(k.redirects, link)
	return nil
}

// Keep redirects each link to its device once both exist, also in place of a redirect to a
// device that is gone, and removes the owned redirects of links no longer shaped, also those to a
// device that is gone.
func TestKeep(t *testing.T) {
	k := &fakeKernel{
		exists:    map[string]bool{"wan0": true, "ifb-wan": true, "lte0": true},
		redirects: map[string]string{"old0": "ifb-old", "gone0": "", "wan0": ""},
	}
	links := []Link{{Interface: "wan0", Device: "ifb-wan"}, {Interface: "lte0", Device: "ifb-lte"}}
	if err := Keep(k, links); err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"wan0": "ifb-wan"}; !reflect.DeepEqual(k.redirects, want) {
		t.Errorf("redirects = %v, want %v", k.redirects, want)
	}
	k.exists["ifb-lte"] = true
	if err := Keep(k, links); err != nil || k.redirects["lte0"] != "ifb-lte" {
		t.Errorf("redirects once ifb-lte exists = %v, %v", k.redirects, err)
	}
	if err := Keep(k, nil); err != nil || len(k.redirects) != 0 {
		t.Errorf("redirects without a Shaper = %v, %v", k.redirects, err)
	}
}

// Read reads the shaped links of the file, and none without it.
func TestRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), File)
	if links, err := Read(path); err != nil || links != nil {
		t.Errorf("Read without the file = %v, %v", links, err)
	}
	if err := os.WriteFile(path, []byte(`[{"interface": "wan0", "device": "ifb-wan"}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	if links, err := Read(path); err != nil || !reflect.DeepEqual(links, []Link{{Interface: "wan0", Device: "ifb-wan"}}) {
		t.Errorf("Read = %v, %v", links, err)
	}
}
