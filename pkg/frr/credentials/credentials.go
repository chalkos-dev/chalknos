// Package credentials fills the peers' passwords and the OSPF interfaces' keys of a rendered
// frr.conf in from a unit's credentials.
package credentials

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/chalkos-dev/chalkos/pkg/atomicfile"
)

// A secretLine is a line whose secret is the placeholder of a credential, as the renderers write
// it: re matches its head and the credential's name, and longest is the longest secret FRR takes there.
type secretLine struct {
	re      *regexp.Regexp
	longest int
}

// secretLines are a peer group's password line and the key lines of an OSPF interface. ospfd keeps
// the first 16 characters of an MD5 key, and an interface's one key serves OSPFv3 as well.
var secretLines = []secretLine{
	{regexp.MustCompile(`^( neighbor peer-[a-z0-9.-]+ password )@(secret_[A-Za-z0-9._-]+)@$`), 80},
	{regexp.MustCompile(`^( ip ospf message-digest-key [0-9]+ md5 )@(secret_[A-Za-z0-9._-]+)@$`), 16},
	{regexp.MustCompile(`^( ipv6 ospf6 authentication key-id [0-9]+ hash-algo [a-z0-9-]+ key )@(secret_[A-Za-z0-9._-]+)@$`), 16},
}

// match is the secret line that line is, with its head and credential's name; nil for none.
func match(line string) (*secretLine, []string) {
	for i := range secretLines {
		if m := secretLines[i].re.FindStringSubmatch(line); m != nil {
			return &secretLines[i], m
		}
	}
	return nil, nil
}

// PasswordLine reports whether Fill fills a secret into line: a peer group's password line or an
// OSPF interface's key line whose secret is a credential's placeholder.
func PasswordLine(line string) bool {
	l, _ := match(line)
	return l != nil
}

// Fill writes out, readable by its owner alone, through a new file that replaces the old: the
// config src, with the placeholder @secret_<secret>.<key>@ of each peer group's password line and
// OSPF interface's key line replaced by the credential of that name in the directory credentials,
// as systemd passes a unit's credentials. A placeholder elsewhere stays. FRR takes a password of 1
// to 80 printable ASCII characters without white space, and a key of 1 to 16; another, a missing
// credential, or a placeholder without a credentials directory ("") fails and leaves out as it was.
func Fill(src, out, credentials string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return FillText(string(data), out, credentials)
}

// FillText is Fill of the config text.
func FillText(text, out, credentials string) error {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if text == "" {
		lines = nil
	}
	var b strings.Builder
	for _, line := range lines {
		if l, m := match(line); l != nil {
			value, err := credential(credentials, m[2], l.longest)
			if err != nil {
				return err
			}
			line = m[1] + value
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return atomicfile.Replace(out, []byte(b.String()), 0o600)
}

// credential is the secret of at most longest characters that the credential name in the directory dir
// holds.
func credential(dir, name string, longest int) (string, error) {
	if dir == "" {
		return "", errors.New("frr.service has no credentials")
	}
	path := filepath.Join(dir, name)
	if fi, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) || err == nil && !fi.Mode().IsRegular() {
		return "", fmt.Errorf("frr.conf names the credential %s, which frr.service does not have", name)
	}
	value, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if !validPassword(value, longest) {
		return "", fmt.Errorf("%s: FRR takes a password of 1 to %d printable characters without white space or line breaks", name, longest)
	}
	return string(value), nil
}

// validPassword reports whether FRR takes p as a password of at most longest bytes: printable ASCII
// other than the space.
func validPassword(p []byte, longest int) bool {
	if len(p) < 1 || len(p) > longest {
		return false
	}
	for _, c := range p {
		if c < '!' || c > '~' {
			return false
		}
	}
	return true
}
