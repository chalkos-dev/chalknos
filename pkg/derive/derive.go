// Package derive is the model of the router flavor's kinds that its renderers and validator read:
// the documents of a renderer's input, decoded into the kinds' specs with their schema defaults.
package derive

import (
	"encoding/json"
	"io"
	"maps"
	"reflect"
	"regexp"
	"slices"

	"github.com/chalkos-dev/chalkos/pkg/outputs/render"
	"github.com/chalkos-dev/chalkos/pkg/refusals"
)

// Group is the API group of the router flavor's kinds, which the project keeps for chalkos-router.
const Group = "router.chalkos.dev"

// Input is what a renderer reads on standard input: the node's name and the documents of each
// kind it takes, with their schema defaults.
type Input struct {
	Node struct {
		Name string `json:"name"`
	} `json:"node"`
	Documents map[string][]any `json:"documents"`
}

// Read decodes a renderer's input from r.
func Read(r io.Reader) (Input, error) {
	var in Input
	// Numbers stay exact, as chalkos's networkd renderer takes them.
	dec := json.NewDecoder(r)
	dec.UseNumber()
	if err := dec.Decode(&in); err != nil {
		return Input{}, render.InternalErrorf("the input: %w", err)
	}
	return in, nil
}

// Named is the spec of a document, with the document's name.
type Named[T any] = render.Named[T]

// Model is the router's view of a node's config: each router kind's documents in the input's
// order, which chalkd sorts by name.
type Model struct {
	Routers  []Named[RouterSpec]
	Zones    []Named[ZoneSpec]
	Policies []Named[PolicySpec]
	Sets     []Named[AddressSetSpec]
	NAT      []Named[NATSpec]
	// BGP is the node's BGP document, one at most, and Peers its BGPPeer documents.
	BGP      []Named[BGPSpec]
	Peers    []Named[PeerSpec]
	Prefixes []Named[PrefixListSpec]
	// Communities are the CommunityList documents and RoutingPolicies the RoutingPolicy ones.
	Communities     []Named[CommunityListSpec]
	RoutingPolicies []Named[RoutingPolicySpec]
	VRFs            []Named[VRFSpec]
	PolicyRoutes    []Named[PolicyRouteSpec]
	NextHops        []Named[NextHopSpec]
	Resolvers       []Named[ResolverSpec]
	TimeServers     []Named[TimeServerSpec]
	NAT64           []Named[NAT64Spec]
	// DHCPSubnets are the DHCPSubnet documents and DHCPRelays the DHCPRelay ones.
	DHCPSubnets    []Named[DHCPSubnetSpec]
	DHCPRelays     []Named[DHCPRelaySpec]
	WireGuards     []Named[WireGuardSpec]
	WireGuardPeers []Named[WireGuardPeerSpec]
	// OSPF are the OSPF documents, one per VRF at most.
	OSPF []Named[OSPFSpec]
	// VRRP are the VRRP documents, one per virtual router.
	VRRP []Named[VRRPSpec]
	// ConntrackSyncs are the ConntrackSync documents, one at most.
	ConntrackSyncs []Named[ConntrackSyncSpec]
	Shapers        []Named[ShaperSpec]
	// Links are the interface names the Network documents' [Match] sections name and the
	// WireGuards' links, sorted.
	Links []string
	// Addresses are the static addresses the Network documents give their links.
	Addresses []NetworkAddress
	// Networks are the Network documents' specs, by name.
	Networks map[string]map[string]any
	// Membership is the VRF of the links of Links and of the Network documents.
	Membership Membership
	// networkDocs are the Network documents in the input's order, which Units reads.
	networkDocs []Named[map[string]any]
}

// Build decodes the router kinds' documents of in, and reads the links of its Network documents.
func Build(in Input) (Model, error) {
	var m Model
	var err error
	if m.Routers, err = decodeKind[RouterSpec](in, "Router"); err != nil {
		return m, err
	}
	if m.Zones, err = decodeKind[ZoneSpec](in, "FirewallZone"); err != nil {
		return m, err
	}
	if m.Policies, err = decodeKind[PolicySpec](in, "FirewallPolicy"); err != nil {
		return m, err
	}
	if m.Sets, err = decodeKind[AddressSetSpec](in, "AddressSet"); err != nil {
		return m, err
	}
	if m.NAT, err = decodeKind[NATSpec](in, "NATRule"); err != nil {
		return m, err
	}
	if m.BGP, err = decodeKind[BGPSpec](in, "BGP"); err != nil {
		return m, err
	}
	if m.Peers, err = decodeKind[PeerSpec](in, "BGPPeer"); err != nil {
		return m, err
	}
	if m.Prefixes, err = decodeKind[PrefixListSpec](in, "PrefixList"); err != nil {
		return m, err
	}
	if m.Communities, err = decodeKind[CommunityListSpec](in, "CommunityList"); err != nil {
		return m, err
	}
	if m.RoutingPolicies, err = decodeKind[RoutingPolicySpec](in, "RoutingPolicy"); err != nil {
		return m, err
	}
	if m.VRFs, err = decodeKind[VRFSpec](in, "VRF"); err != nil {
		return m, err
	}
	if m.PolicyRoutes, err = decodeKind[PolicyRouteSpec](in, "PolicyRoute"); err != nil {
		return m, err
	}
	if m.NextHops, err = decodeKind[NextHopSpec](in, "NextHop"); err != nil {
		return m, err
	}
	if m.Resolvers, err = decodeKind[ResolverSpec](in, "Resolver"); err != nil {
		return m, err
	}
	if m.NAT64, err = decodeKind[NAT64Spec](in, "NAT64"); err != nil {
		return m, err
	}
	if m.DHCPSubnets, err = decodeKind[DHCPSubnetSpec](in, "DHCPSubnet"); err != nil {
		return m, err
	}
	if m.DHCPRelays, err = decodeKind[DHCPRelaySpec](in, "DHCPRelay"); err != nil {
		return m, err
	}
	if m.TimeServers, err = decodeKind[TimeServerSpec](in, "TimeServer"); err != nil {
		return m, err
	}
	if m.WireGuards, err = decodeKind[WireGuardSpec](in, "WireGuard"); err != nil {
		return m, err
	}
	if m.WireGuardPeers, err = decodeKind[WireGuardPeerSpec](in, "WireGuardPeer"); err != nil {
		return m, err
	}
	if m.OSPF, err = decodeKind[OSPFSpec](in, "OSPF"); err != nil {
		return m, err
	}
	if m.VRRP, err = decodeKind[VRRPSpec](in, "VRRP"); err != nil {
		return m, err
	}
	if m.ConntrackSyncs, err = decodeKind[ConntrackSyncSpec](in, "ConntrackSync"); err != nil {
		return m, err
	}
	if m.Shapers, err = decodeKind[ShaperSpec](in, "Shaper"); err != nil {
		return m, err
	}
	if m.networkDocs, err = networkDocs(in); err != nil {
		return m, err
	}
	m.Links = networkLinks(m.networkDocs)
	m.Addresses = networkAddresses(m.networkDocs)
	m.Networks = render.ByName(m.networkDocs)
	wireguards := make([]string, 0, len(m.WireGuards))
	for _, w := range m.WireGuards {
		wireguards = append(wireguards, w.Name)
	}
	if m.Membership, err = vrfLinks(m.VRFs, m.Links, wireguards, m.networkDocs); err != nil {
		return m, err
	}
	// Each WireGuard's link is one of the node's, which its own unit configures.
	for _, w := range wireguards {
		if !slices.Contains(m.Links, w) {
			m.Links = append(m.Links, w)
		}
	}
	slices.Sort(m.Links)
	m.Membership = m.Membership.withWireGuards(m.WireGuards)
	return m, nil
}

// decodeKind decodes the documents of kind. The schemas give each field the type of its Go field,
// and the values its enums, formats and patterns take, so a spec that does not decode, or holds a
// value checkDecoded refuses, is one chalkd did not check.
func decodeKind[T any](in Input, kind string) ([]Named[T], error) {
	docs := in.Documents[kind]
	out := make([]Named[T], 0, len(docs))
	for _, d := range docs {
		obj, _ := d.(map[string]any)
		name, err := render.DocumentName(kind, obj)
		if err != nil {
			return nil, err
		}
		// The ruleset writes the name unquoted in the names of its sets and chains.
		if !refusals.DocumentName.MatchString(name) {
			return nil, render.InternalErrorf("a %s document: %q is no document name, which nftables takes in the names of sets and chains", kind, name)
		}
		data, err := json.Marshal(obj["spec"])
		if err != nil {
			return nil, err
		}
		var spec T
		err = json.Unmarshal(data, &spec)
		if err == nil {
			err = checkDecoded("spec", reflect.ValueOf(spec))
		}
		if err != nil {
			return nil, render.InternalErrorf("%s %s: %w", kind, name, err)
		}
		out = append(out, Named[T]{Name: name, Spec: spec})
	}
	return out, nil
}

// Router is the node's Router, or the kind's defaults when its config holds none. A node holds
// one Router at most, as the kind takes one document.
func (m Model) Router() RouterSpec {
	if len(m.Routers) == 0 {
		return DefaultRouter()
	}
	return m.Routers[0].Spec
}

// DefaultRouter is the Router of a node whose config holds none: the kind's defaults.
func DefaultRouter() RouterSpec {
	var r RouterSpec
	r.Forwarding.IPv4, r.Forwarding.IPv6 = true, true
	r.RPFilter, r.ECMPHash = "loose", "l4"
	return r
}

// VRFOf is the VRF a document's vrf names: its name, which is default for the default VRF, or the
// default VRF's when the input leaves it out.
func VRFOf(v *string) string {
	if v == nil {
		return DefaultVRF
	}
	return *v
}

// VRFName is the VRF a document's vrf names, as VRFOf reads it, for an output that writes it in
// a file's or a socket's name or unquoted in its config. It guards, with an internal error, a
// name that is no interface's: a VRF document's name holds the characters Build takes alone.
func VRFName(v *string) (string, error) {
	vrf := VRFOf(v)
	if !PlainInterface.MatchString(vrf) {
		return "", render.InternalErrorf("the VRF %q is no VRF's name", vrf)
	}
	return vrf, nil
}

// Devices are the VRFs' devices, sorted: those of the VRF documents and of the Networks' own
// VRF=.
func (m Model) Devices() []string {
	devices := map[string]bool{}
	for _, v := range m.VRFs {
		devices[v.Name] = true
	}
	for _, mem := range m.Membership.Members {
		devices[mem.VRF] = true
	}
	return slices.Sorted(maps.Keys(devices))
}

// InterfaceName is an interface's name, or a glob of names: a prefix and `*`, the one wildcard
// nftables matches.
var InterfaceName = regexp.MustCompile(`^(?:[A-Za-z0-9_.:@-]{1,15}|[A-Za-z0-9_.:@-]{0,14}[*])$`)
