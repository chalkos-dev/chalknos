package render

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/chalkos-dev/chalknos/pkg/derive"
	frrrender "github.com/chalkos-dev/chalknos/pkg/frr/render"
	"github.com/chalkos-dev/chalkos/pkg/outputs/render"
	"github.com/chalkos-dev/chalkos/pkg/refusals"
)

// The names frr.conf gives what the documents declare, each kind with a prefix of its own, as
// frrrender.PeerGroupPrefix starts a BGPPeer's peer group, so a peer group named after a BGPPeer
// never takes the name of an interface or of another list.
const (
	prefixListPrefix = "pl-"
	communityPrefix  = "cl-"
	policyPrefix     = "rp-"
	// acceptAll is the route-map of a peer's family without a policy.
	acceptAll = "accept-all"
	// bfdProfile holds the BFD timers of the BGP document.
	bfdProfile = "chalknos"
	// originatePrefix names the route-map do-<list> that sends a peer's default route while a
	// route of the PrefixList exists.
	originatePrefix = "do-"
	// trackPrefix names the route-map track-default-<family> through which the instance
	// redistributes the routes its peers' defaults track.
	trackPrefix = "track-default-"
)

// trackedCommunity marks the routes the instance redistributes to track them, a large community
// of a private-use AS.
var trackedCommunity = derive.Community{Value: "4200000000:0:1", Large: true}

// FRR writes frr.conf to out: the BGP instance of the BGP document, a peer group per BGPPeer, the
// PrefixList, CommunityList and RoutingPolicy documents as prefix-lists, community-lists and
// route-maps, and a BFD profile of the instance's timers. A family with defaultOriginateWhen sends
// its default route while the instance holds a route of the list. A password is a placeholder,
// @secret_<secret>.<key>@, that frr.service fills in from its credentials. Without a BGP document
// the node runs no BGP.
func FRR(in derive.Input, out string) error {
	m, err := derive.Build(in)
	if err != nil {
		return err
	}
	text, err := frrConfig(m, in.Node.Name)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, frrrender.File), []byte(text), 0o644)
}

func frrConfig(m derive.Model, node string) (string, error) {
	var b strings.Builder
	frrrender.Header(&b, "chalknos render frr", node)
	switch {
	case len(m.BGP) == 0 && len(m.Peers) > 0:
		return "", render.InternalErrorf("the config holds BGPPeer documents but no BGP document")
	case len(m.BGP) == 0:
		b.WriteString("end\n")
		return b.String(), nil
	case len(m.BGP) > 1:
		return "", render.InternalErrorf("the config holds %d BGP documents; a node has one", len(m.BGP))
	}
	c, err := newFRR(m)
	if err != nil {
		return "", err
	}
	c.prefixLists(&b)
	c.communityLists(&b)
	c.routeMaps(&b)
	c.router(&b)
	c.bfd(&b)
	b.WriteString("end\n")
	return b.String(), nil
}

// frr is what frr.conf is rendered from once the documents passed their checks.
type frr struct {
	// spec is the BGP document's.
	spec        derive.BGPSpec
	peers       []derive.Named[derive.PeerSpec]
	prefixes    []derive.Named[derive.PrefixListSpec]
	communities []derive.Named[derive.CommunityListSpec]
	policies    []derive.Named[derive.RoutingPolicySpec]
	// families are the PrefixList documents' families, and large whether a CommunityList holds
	// large communities, by name.
	families map[string]derive.Family
	large    map[string]bool
	// entries are each PrefixList's entries as frr.conf writes them, by name.
	entries map[string][]string
	// policyNames holds the RoutingPolicy documents by name, which MustGet finds a reference in.
	policyNames map[string]derive.RoutingPolicySpec
	// neighbours are the sessions of each peer, by peer name.
	neighbours map[string][]derive.Session
	// tracked are the PrefixLists the peers' defaults track, by family, sorted.
	tracked map[derive.Family][]string
}

// asPathRegex is a RoutingPolicy term's asPath as the schema takes it, without the spaces at its
// ends or in a row that FRR's parser would drop.
var asPathRegex = regexp.MustCompile(`^[0-9_^$.*+?()|{},-]+( [0-9_^$.*+?()|{},-]+)*$`)

// password is the placeholder of a BGPPeer's password, an internal error about the field.
func password(r derive.SecretRef) (string, error) {
	p, err := frrrender.Password(r.SecretRef.Name, r.SecretRef.Key)
	if err != nil {
		return "", render.InternalErrorf("the password's %w", err)
	}
	return p, nil
}

// families are the address families in the order frr.conf takes them.
var families = []derive.Family{derive.IPv4, derive.IPv6}

// peerFamily is what the peer s exchanges of fam, nil for nothing.
func peerFamily(s derive.PeerSpec, fam derive.Family) *derive.PeerFamily {
	if fam == derive.IPv6 {
		return s.Families.IPv6
	}
	return s.Families.IPv4
}

// description is a BGPPeer's description as the schema takes it: printable ASCII without the
// spaces at its ends or in a row that FRR's parser would drop, and without an @, so that it never
// holds a password placeholder. frr.conf writes it to the end of its line, which a line break
// would end.
var description = regexp.MustCompile(`^[!-?A-~]+( [!-?A-~]+)*$`)

// newFRR checks what FRR's config alone sees, takes each peer's sessions from the model, which
// Model.Sessions expands against the node's links, and notes the PrefixLists the peers track. It
// trusts what chalkd checked before it renders, and guards with an internal error what frr.conf
// writes unquoted, which a value could add a command to, and what would panic.
func newFRR(m derive.Model) (*frr, error) {
	g := m.BGP[0]
	c := &frr{
		spec:        g.Spec,
		peers:       m.Peers,
		prefixes:    m.Prefixes,
		communities: m.Communities,
		policies:    m.RoutingPolicies,
		families:    map[string]derive.Family{},
		large:       map[string]bool{},
		entries:     map[string][]string{},
		policyNames: render.ByName(m.RoutingPolicies),
		neighbours:  map[string][]derive.Session{},
		tracked:     map[derive.Family][]string{},
	}
	if !c.spec.RouterID.Is4() {
		return nil, render.InternalErrorf("BGP %s: routerID %s is no IPv4 address", g.Name, c.spec.RouterID)
	}
	for _, l := range m.Prefixes {
		c.families[l.Name] = l.Spec.Family
		c.entries[l.Name] = prefixEntries(l.Spec)
	}
	// The CommunityList's rules make a list's communities all standard or all large ones, so the
	// first tells which.
	for _, l := range m.Communities {
		c.large[l.Name] = len(l.Spec.Communities) > 0 && l.Spec.Communities[0].Large
	}
	for _, p := range m.RoutingPolicies {
		if err := c.checkPolicy(p); err != nil {
			return nil, render.Within("RoutingPolicy "+p.Name, err)
		}
	}
	for _, n := range c.spec.Networks {
		if n.Policy != nil {
			if err := c.policy(*n.Policy); err != nil {
				return nil, render.Within(fmt.Sprintf("BGP %s: network %s", g.Name, n.Prefix), err)
			}
		}
	}
	// Who names each neighbour, so none takes a peer group's name.
	peerSessions, err := m.Sessions()
	if err != nil {
		return nil, err
	}
	sessions := map[string]string{}
	for _, p := range m.Peers {
		if err := c.checkPeer(p); err != nil {
			return nil, render.Within("BGPPeer "+p.Name, err)
		}
		for _, s := range peerSessions[p.Name] {
			sessions[s.Neighbour] = p.Name
		}
		c.neighbours[p.Name] = peerSessions[p.Name]
		for _, fam := range families {
			if f := peerFamily(p.Spec, fam); f != nil && f.DefaultOriginateWhen != nil {
				c.track(fam, *f.DefaultOriginateWhen)
			}
		}
	}
	for _, p := range m.Peers {
		if peer, ok := sessions[frrrender.PeerGroup(p.Name)]; ok {
			return nil, refusals.Errorf("BGPPeer", p.Name, "metadata.name", "BGPPeer %s names %s, the peer group of BGPPeer %s; rename the document or the interface", peer, frrrender.PeerGroup(p.Name), p.Name)
		}
	}
	return c, nil
}

// track notes a PrefixList that a family of a peer tracks, once.
func (c *frr) track(family derive.Family, list string) {
	if !slices.Contains(c.tracked[family], list) {
		c.tracked[family] = append(c.tracked[family], list)
		slices.Sort(c.tracked[family])
	}
}

// checkPolicy checks a RoutingPolicy's AS paths as bgpd compiles them, which no rule can, and
// guards what frr.conf writes unquoted: the lists a term names and its AS path. It guards the
// prepend's count too, which sizes a list.
func (c *frr) checkPolicy(p derive.Named[derive.RoutingPolicySpec]) error {
	for i, t := range p.Spec.Terms {
		term := fmt.Sprintf("term %d", i+1)
		if l := t.Match.PrefixList; l != nil {
			if _, err := render.MustGet(c.families, "PrefixList", *l); err != nil {
				return render.Within(term, err)
			}
		}
		if l := t.Match.CommunityList; l != nil {
			if _, err := render.MustGet(c.large, "CommunityList", *l); err != nil {
				return render.Within(term, err)
			}
		}
		if r := t.Match.ASPath; r != nil {
			if !asPathRegex.MatchString(*r) {
				return render.InternalErrorf("%s: asPath %q holds more than digits, single spaces and _^$.*+?()|{},-", term, *r)
			}
			if err := frrrender.CheckASPath(*r); err != nil {
				return refusals.Errorf("RoutingPolicy", p.Name, fmt.Sprintf("spec.terms[%d].match.asPath", i), "asPath %q is no regular expression bgpd compiles: %v", *r, err)
			}
		}
		th := t.Then
		// The count sizes the list of AS numbers routeMaps writes: one below 0 would panic, and a
		// large one would take the memory.
		if th.Prepend != nil && (*th.Prepend < 1 || *th.Prepend > 10) {
			return render.InternalErrorf("%s: prepend %d lies outside 1 to 10", term, *th.Prepend)
		}
	}
	return nil
}

// policy guards a reference to a RoutingPolicy, whose name frr.conf writes unquoted in the
// route-map's: it names a RoutingPolicy document, whose name Build checked.
func (c *frr) policy(name string) error {
	_, err := render.MustGet(c.policyNames, "RoutingPolicy", name)
	return err
}

// checkPeer guards what frr.conf writes of a peer unquoted, its password's Secret and key and its
// description, and the RoutingPolicy and PrefixList documents its families name.
func (c *frr) checkPeer(p derive.Named[derive.PeerSpec]) error {
	s := p.Spec
	if s.Password != nil {
		if _, err := password(*s.Password); err != nil {
			return err
		}
	}
	if s.Description != nil && !description.MatchString(*s.Description) {
		return render.InternalErrorf("the description is printable ASCII characters but @, with single spaces between words")
	}
	for _, fam := range families {
		f := peerFamily(s, fam)
		if f == nil {
			continue
		}
		for _, policy := range []*string{f.Import, f.Export} {
			if policy != nil {
				if err := c.policy(*policy); err != nil {
					return render.Within("families."+string(fam), err)
				}
			}
		}
		if l := f.DefaultOriginateWhen; l != nil {
			if _, err := render.MustGet(c.families, "PrefixList", *l); err != nil {
				return render.Within(fmt.Sprintf("families.%s: defaultOriginateWhen", fam), err)
			}
		}
	}
	return nil
}

// routeMapAction is the action of a route-map entry that takes or refuses a route.
var routeMapAction = map[derive.RouteAction]string{"accept": "permit", "reject": "deny"}

// ipWord is the word of FRR's IPv4 or IPv6 commands for a family.
func ipWord(family derive.Family) string {
	if family == derive.IPv4 {
		return "ip"
	}
	return "ipv6"
}

// prefixEntries returns each of a PrefixList's entries as frr.conf writes it after the sequence
// number: its action, its masked prefix, and its ge and le.
func prefixEntries(l derive.PrefixListSpec) []string {
	var entries []string
	for _, e := range l.Entries {
		match := e.Prefix.Masked().String()
		if e.GE != nil {
			match += fmt.Sprintf(" ge %d", *e.GE)
		}
		if e.LE != nil {
			match += fmt.Sprintf(" le %d", *e.LE)
		}
		entries = append(entries, string(e.Action)+" "+match)
	}
	return entries
}

// prefixLists renders each PrefixList as a prefix-list of its family, an entry a sequence number.
// The numbers follow the entries' positions, so an entry put before others renumbers those after
// it, which chalknos-frr reload then rewrites.
func (c *frr) prefixLists(b *strings.Builder) {
	for _, l := range c.prefixes {
		for i, e := range c.entries[l.Name] {
			fmt.Fprintf(b, "%s prefix-list %s%s seq %d %s\n", ipWord(l.Spec.Family), prefixListPrefix, l.Name, 5*(i+1), e)
		}
	}
	if len(c.prefixes) > 0 {
		b.WriteString("!\n")
	}
}

// communityList is the community-list line of a community, standard or large, as FRR writes it.
func communityList(name string, seq int, value derive.Community) string {
	kind := "community-list"
	if value.Large {
		kind = "large-community-list"
	}
	return fmt.Sprintf("bgp %s standard %s seq %d permit %s\n", kind, name, seq, value)
}

// communityLists renders each CommunityList, the communities a term removes and a term's AS path
// as FRR's lists.
func (c *frr) communityLists(b *strings.Builder) {
	written := false
	for _, l := range c.communities {
		for i, v := range l.Spec.Communities {
			b.WriteString(communityList(communityPrefix+l.Name, 5*(i+1), v))
			written = true
		}
	}
	for _, p := range c.policies {
		for i, t := range p.Spec.Terms {
			for j, v := range t.Then.RemoveCommunities {
				b.WriteString(communityList(removeList(p.Name, i), 5*(j+1), v))
				written = true
			}
			if t.Match.ASPath != nil {
				fmt.Fprintf(b, "bgp as-path access-list %s seq 5 permit %s\n", asPathList(p.Name, i), *t.Match.ASPath)
				written = true
			}
		}
	}
	if written {
		b.WriteString("!\n")
	}
}

// removeList and asPathList name the lists of term i of a policy.
func removeList(policy string, i int) string { return fmt.Sprintf("rm-%s-%d", policy, termSeq(i)) }
func asPathList(policy string, i int) string { return fmt.Sprintf("asp-%s-%d", policy, termSeq(i)) }

// termSeq is the route-map sequence number of term i; the default is 65535. The numbers follow
// the terms' positions, so a term put before others renumbers those after it, which
// chalknos-frr reload then rewrites.
func termSeq(i int) int { return 10 * (i + 1) }

// routeMaps renders each RoutingPolicy as a route-map: an entry per term, and its default last,
// the route-map that accepts every route when a peer's family needs it, and those of the defaults
// sent while a route exists. A prepend repeats the instance's AS number.
func (c *frr) routeMaps(b *strings.Builder) {
	asn := strconv.FormatUint(uint64(c.spec.ASN), 10)
	for _, p := range c.policies {
		for i, t := range p.Spec.Terms {
			action := routeMapAction[t.Then.Action]
			fmt.Fprintf(b, "route-map %s%s %s %d\n", policyPrefix, p.Name, action, termSeq(i))
			if l := t.Match.PrefixList; l != nil {
				fmt.Fprintf(b, " match %s address prefix-list %s%s\n", ipWord(c.families[*l]), prefixListPrefix, *l)
			}
			if l := t.Match.CommunityList; l != nil {
				kind := "community"
				if c.large[*l] {
					kind = "large-community"
				}
				fmt.Fprintf(b, " match %s %s%s\n", kind, communityPrefix, *l)
			}
			if t.Match.ASPath != nil {
				fmt.Fprintf(b, " match as-path %s\n", asPathList(p.Name, i))
			}
			th := t.Then
			if th.LocalPref != nil {
				fmt.Fprintf(b, " set local-preference %d\n", *th.LocalPref)
			}
			if th.MED != nil {
				fmt.Fprintf(b, " set metric %d\n", *th.MED)
			}
			var standard, large []string
			for _, v := range th.AddCommunities {
				if v.Large {
					large = append(large, v.Value)
				} else {
					standard = append(standard, v.Value)
				}
			}
			if len(standard) > 0 {
				fmt.Fprintf(b, " set community %s additive\n", strings.Join(standard, " "))
			}
			if len(large) > 0 {
				fmt.Fprintf(b, " set large-community %s additive\n", strings.Join(large, " "))
			}
			var removeStandard, removeLarge bool
			for _, v := range th.RemoveCommunities {
				if v.Large {
					removeLarge = true
				} else {
					removeStandard = true
				}
			}
			if removeStandard {
				fmt.Fprintf(b, " set comm-list %s delete\n", removeList(p.Name, i))
			}
			if removeLarge {
				fmt.Fprintf(b, " set large-comm-list %s delete\n", removeList(p.Name, i))
			}
			if th.Prepend != nil {
				fmt.Fprintf(b, " set as-path prepend %s\n", strings.Join(slices.Repeat([]string{asn}, *th.Prepend), " "))
			}
			b.WriteString("exit\n")
		}
		fmt.Fprintf(b, "route-map %s%s %s 65535\nexit\n", policyPrefix, p.Name, routeMapAction[p.Spec.Default])
	}
	if c.needsAcceptAll() {
		fmt.Fprintf(b, "route-map %s permit 10\nexit\n", acceptAll)
	}
	tracking := c.trackingMaps(b)
	if len(c.policies) > 0 || c.needsAcceptAll() || tracking {
		b.WriteString("!\n")
	}
}

// trackingMaps renders the route-maps of the defaults sent while a route exists and reports whether
// it rendered any. Blackhole routes count for nothing: zebra reads their kernel metric as a
// distance and a metric of its own, so the route-maps match their type. A tracked path takes
// distance 255, so a path a peer sends for the same prefix stays the best one, which bgpd installs
// and announces. It takes weight 0 too: bgpd compares no distance against a network of the
// instance, whose weight of 32768 would keep it the best path even when its policy prepends or
// lowers its local preference.
func (c *frr) trackingMaps(b *strings.Builder) bool {
	lists := map[string]bool{}
	for _, ls := range c.tracked {
		for _, l := range ls {
			lists[l] = true
		}
	}
	for _, l := range slices.Sorted(maps.Keys(lists)) {
		fmt.Fprintf(b, "route-map %s%s permit 10\n match %s address prefix-list %s%s\nexit\n", originatePrefix, l, ipWord(c.families[l]), prefixListPrefix, l)
	}
	for _, fam := range families {
		if ls := c.tracked[fam]; len(ls) > 0 {
			name := trackPrefix + string(fam)
			fmt.Fprintf(b, "route-map %s deny 5\n match %s next-hop type blackhole\nexit\n", name, ipWord(fam))
			for i, l := range ls {
				fmt.Fprintf(b, "route-map %s permit %d\n match %s address prefix-list %s%s\n set community no-advertise additive\n set distance 255\n set large-community %s additive\n set weight 0\nexit\n",
					name, 10*(i+1), ipWord(fam), prefixListPrefix, l, trackedCommunity)
			}
		}
	}
	return len(lists) > 0
}

// needsAcceptAll reports whether a peer's family names no import or export policy.
func (c *frr) needsAcceptAll() bool {
	for _, p := range c.peers {
		for _, f := range []*derive.PeerFamily{p.Spec.Families.IPv4, p.Spec.Families.IPv6} {
			if f != nil && (f.Import == nil || f.Export == nil) {
				return true
			}
		}
	}
	return false
}

// router renders the BGP instance: its settings, a peer group per peer with its sessions or its
// listen range, and both address families with the networks, the redistribution of the routes
// its peers' defaults track, and each peer's policies.
func (c *frr) router(b *strings.Builder) {
	g := c.spec
	fmt.Fprintf(b, "router bgp %d\n bgp router-id %s\n no bgp default ipv4-unicast\n", g.ASN, g.RouterID)
	if g.Multipath.ASPathRelax {
		b.WriteString(" bgp bestpath as-path multipath-relax\n")
	}
	if g.GracefulRestart {
		b.WriteString(" bgp graceful-restart\n")
	}
	for _, p := range c.peers {
		group := frrrender.PeerGroup(p.Name)
		s := p.Spec
		fmt.Fprintf(b, " neighbor %s peer-group\n neighbor %s remote-as %s\n", group, group, s.RemoteAS)
		if s.Description != nil {
			fmt.Fprintf(b, " neighbor %s description %s\n", group, *s.Description)
		}
		if s.Password != nil {
			// checkPeer checked the credential.
			placeholder, _ := password(*s.Password)
			fmt.Fprintf(b, " neighbor %s password %s\n", group, placeholder)
		}
		if s.BFD {
			fmt.Fprintf(b, " neighbor %s bfd\n neighbor %s bfd profile %s\n", group, group, bfdProfile)
		}
		if s.ExtendedNextHop {
			fmt.Fprintf(b, " neighbor %s capability extended-nexthop\n", group)
		}
		if s.Shutdown {
			fmt.Fprintf(b, " neighbor %s shutdown\n", group)
		}
		if s.Listen != nil {
			fmt.Fprintf(b, " bgp listen range %s peer-group %s\n", s.Listen.Range.Masked(), group)
		}
		for _, n := range c.neighbours[p.Name] {
			if n.OnLink {
				fmt.Fprintf(b, " neighbor %s interface peer-group %s\n", n.Neighbour, group)
			} else {
				fmt.Fprintf(b, " neighbor %s peer-group %s\n", n.Neighbour, group)
			}
		}
	}
	for _, fam := range families {
		fmt.Fprintf(b, " !\n address-family %s unicast\n", fam)
		for _, n := range g.Networks {
			if derive.FamilyOf(n.Prefix.Addr()) != fam {
				continue
			}
			line := "  network " + n.Prefix.Masked().String()
			if n.Policy != nil {
				line += " route-map " + policyPrefix + *n.Policy
			}
			b.WriteString(line + "\n")
		}
		if len(c.tracked[fam]) > 0 {
			m := trackPrefix + string(fam)
			fmt.Fprintf(b, "  redistribute kernel route-map %s\n  redistribute connected route-map %s\n", m, m)
		}
		fmt.Fprintf(b, "  maximum-paths %d\n  maximum-paths ibgp %d\n", g.Multipath.EBGP, g.Multipath.IBGP)
		for _, p := range c.peers {
			f := peerFamily(p.Spec, fam)
			if f == nil {
				continue
			}
			group := frrrender.PeerGroup(p.Name)
			fmt.Fprintf(b, "  neighbor %s activate\n", group)
			switch {
			case f.DefaultOriginate && f.DefaultOriginateWhen != nil:
				fmt.Fprintf(b, "  neighbor %s default-originate route-map %s%s\n", group, originatePrefix, *f.DefaultOriginateWhen)
			case f.DefaultOriginate:
				fmt.Fprintf(b, "  neighbor %s default-originate\n", group)
			}
			for _, dir := range []struct {
				policy *string
				word   string
			}{{f.Import, "in"}, {f.Export, "out"}} {
				routeMap := acceptAll
				if dir.policy != nil {
					routeMap = policyPrefix + *dir.policy
				}
				fmt.Fprintf(b, "  neighbor %s route-map %s %s\n", group, routeMap, dir.word)
			}
			if f.MaxPrefix != nil {
				fmt.Fprintf(b, "  neighbor %s maximum-prefix %d\n", group, *f.MaxPrefix)
			}
		}
		b.WriteString(" exit-address-family\n")
	}
	b.WriteString("exit\n!\n")
}

// bfd renders the BFD profile of the instance's timers when a peer has bfd.
func (c *frr) bfd(b *strings.Builder) {
	if !slices.ContainsFunc(c.peers, func(p derive.Named[derive.PeerSpec]) bool { return p.Spec.BFD }) {
		return
	}
	t := c.spec.BFD
	frrrender.BFDProfiles(b, []string{bfdProfile}, []frrrender.BFDTimers{{ReceiveMs: t.ReceiveMs, TransmitMs: t.TransmitMs, Multiplier: t.Multiplier}})
}
