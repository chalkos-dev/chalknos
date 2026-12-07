// Package render holds what every renderer of an frr.conf for nixosModules.frr shares, the router
// flavor's and another flavor's, such as chalk8s's: the file's name and head, the peer groups whose
// password lines frr.service fills in, the placeholders of those passwords, BFD profiles, and a
// check of the AS path expressions bgpd compiles. A renderer guards what it writes unquoted with
// these, so that no value adds a command to the config.
package render

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// File is the file a renderer writes into its output's directory, which chalkos.router.frr.rendered
// names.
const File = "frr.conf"

// PeerGroupPrefix starts the name of a peer group whose password line frr.service fills in: the
// fill replaces the placeholder of a line ` neighbor peer-<name> password @secret_<s>.<k>@` alone.
const PeerGroupPrefix = "peer-"

// PeerGroup is the peer group of the peer called name.
func PeerGroup(name string) string { return PeerGroupPrefix + name }

// hostName is a node name FRR's hostname takes.
var hostName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,62})$`)

// Header writes what opens every frr.conf: the command that rendered it, FRR's defaults, the
// node's name as FRR's hostname when FRR takes it, and the log.
func Header(b *strings.Builder, renderer, node string) {
	fmt.Fprintf(b, "! FRR's config, rendered by %s. frr.service fills in the passwords, and\n"+
		"! chalkos-router-frr reload applies the changes.\n"+
		"frr defaults traditional\n", renderer)
	if hostName.MatchString(node) {
		b.WriteString("hostname " + node + "\n")
	}
	b.WriteString("log syslog informational\nservice integrated-vtysh-config\n!\n")
}

// credentialName is a Secret's name or key as a part of a credential's name of frr.service, which
// holds letters, digits, dots, underscores and dashes alone, as the fill reads it.
var credentialName = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// Password is the placeholder @secret_<secret>.<key>@ of a password that a Secret's key holds,
// which frr.service fills in from its credential of that name when a peer group's password line
// holds it. A Secret's name or key of other characters than letters, digits, '.', '_' and '-' is
// an error.
func Password(secret, key string) (string, error) {
	if !credentialName.MatchString(secret) || !credentialName.MatchString(key) {
		return "", fmt.Errorf("Secret %q and key %q are letters, digits, '.', '_' and '-' alone", secret, key)
	}
	return "@secret_" + secret + "." + key + "@", nil
}

// BFDTimers are a BFD profile's timers.
type BFDTimers struct {
	ReceiveMs, TransmitMs, Multiplier int
}

// BFDProfiles writes the bfd node with a profile of each name, in the order given; nothing
// without profiles.
func BFDProfiles(b *strings.Builder, names []string, timers []BFDTimers) {
	if len(names) == 0 {
		return
	}
	b.WriteString("bfd\n")
	for i, name := range names {
		t := timers[i]
		fmt.Fprintf(b, " profile %s\n  receive-interval %d\n  transmit-interval %d\n  detect-multiplier %d\n exit\n", name, t.ReceiveMs, t.TransmitMs, t.Multiplier)
	}
	b.WriteString("exit\n!\n")
}

// asPathInterval is an interval {m}, {m,} or {m,n} at the start of a string.
var asPathInterval = regexp.MustCompile(`^\{([0-9]{1,3})(,([0-9]{1,3})?)?\}`)

// CheckASPath refuses an AS path's regular expression that bgpd's regcomp, glibc's POSIX ERE with
// each _ standing for the start, the end or a separator of the path, refuses: bgpd would drop the
// as-path list, and a route-map entry that matches it would match no route. A repetition follows
// something it repeats, not the start, a (, a |, a ^ or a $, and parentheses pair up. It also
// refuses a few glibc takes, an interval without its first number among them, and what Go's POSIX
// syntax refuses.
func CheckASPath(r string) error {
	depth, repeatable := 0, false
	for i := 0; i < len(r); i++ {
		switch c := r[i]; c {
		case '(':
			depth++
			repeatable = false
		case ')':
			if depth == 0 {
				return fmt.Errorf("the ) at %d closes no (", i+1)
			}
			depth--
			repeatable = true
		case '|', '^', '$':
			repeatable = false
		case '*', '+', '?', '{':
			if !repeatable {
				return fmt.Errorf("the %c at %d repeats nothing", c, i+1)
			}
			if c == '{' {
				m := asPathInterval.FindStringSubmatch(r[i:])
				if m == nil {
					return fmt.Errorf("the { at %d opens no interval {m}, {m,} or {m,n}", i+1)
				}
				if lo, _ := strconv.Atoi(m[1]); m[3] != "" {
					if hi, _ := strconv.Atoi(m[3]); lo > hi {
						return fmt.Errorf("the interval %s at %d ends below its start", m[0], i+1)
					}
				}
				i += len(m[0]) - 1
			}
		default:
			repeatable = true
		}
	}
	if depth > 0 {
		return fmt.Errorf("%d ( are not closed", depth)
	}
	_, err := regexp.CompilePOSIX(strings.ReplaceAll(r, "_", "(^|[,{}() ]|$)"))
	return err
}
