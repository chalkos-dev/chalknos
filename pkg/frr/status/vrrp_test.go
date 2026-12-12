package status

import (
	"os"
	"reflect"
	"testing"
)

// The virtual routers of each family that holds addresses, in vrrpd's order, as the frr VM check
// recorded them: guest0, which the VM lacks, keeps its virtual router in Initialize. An empty
// answer holds none.
func TestParseVRRP(t *testing.T) {
	data, err := os.ReadFile("testdata/vrrp.json")
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseVRRP(data)
	want := []*VRRPRouter{
		{Interface: "guest0", VRID: 2, Family: "ipv4", State: "Initialize", Priority: 100},
		{Interface: "lan0", VRID: 1, Family: "ipv4", State: "Master", Priority: 200},
		{Interface: "lan0", VRID: 1, Family: "ipv6", State: "Master", Priority: 200},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("ParseVRRP = %+v, %v", got, err)
	}
	if got, err := ParseVRRP([]byte("\n")); got != nil || err != nil {
		t.Errorf("ParseVRRP of an empty answer = %+v, %v", got, err)
	}
	if _, err := ParseVRRP([]byte("% Unknown command")); err == nil {
		t.Error("ParseVRRP of an error message succeeded")
	}
}
