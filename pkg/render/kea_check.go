package render

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/chalkos-dev/chalkos/pkg/jsonfile"
)

// KeaCheck checks the output kea in out: kea-dhcp4 -t or kea-dhcp6 -t parses each config file. Both
// refuse a config of links the check's network namespace lacks, so each gets its config without
// its links: no interfaces, and no subnet's interface.
func KeaCheck(dhcp4, dhcp6, out string) error {
	files, err := filepath.Glob(filepath.Join(out, "*.json"))
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "chalknos-check-kea-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	for _, f := range files {
		name := filepath.Base(f)
		program, key := dhcp6, "Dhcp6"
		if strings.HasPrefix(name, "kea-dhcp4") {
			program, key = dhcp4, "Dhcp4"
		}
		data, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		unlinked, err := keaWithoutLinks(data, key)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, unlinked, 0o600); err != nil {
			return err
		}
		if err := runCheck([]string{program, "-t", path}); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

// keaWithoutLinks is the Kea config data, whose server is the one of key, Dhcp4 or Dhcp6,
// without the links it names: its interfaces-config lists none, and no subnet6 names one.
func keaWithoutLinks(data []byte, key string) ([]byte, error) {
	var conf map[string]any
	if err := jsonfile.DecodeExact(data, &conf); err != nil {
		return nil, err
	}
	server, ok := conf[key].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("the config holds no %s server", key)
	}
	ifaces, _ := server["interfaces-config"].(map[string]any)
	if ifaces == nil {
		ifaces = map[string]any{}
		server["interfaces-config"] = ifaces
	}
	ifaces["interfaces"] = []any{}
	subnets, _ := server["subnet6"].([]any)
	for _, s := range subnets {
		if s, ok := s.(map[string]any); ok {
			delete(s, "interface")
		}
	}
	return json.Marshal(conf)
}

// maxCheckOutput caps the output of a refusing check that an error carries.
const maxCheckOutput = 4096

// runCheck runs argv, an error with its output when it fails.
func runCheck(argv []string) error {
	cmd := exec.Command(argv[0], argv[1:]...)
	var printed bytes.Buffer
	cmd.Stdout, cmd.Stderr = &printed, &printed
	if err := cmd.Run(); err != nil {
		text := printed.Bytes()
		if len(text) > maxCheckOutput {
			text = text[:maxCheckOutput]
		}
		return fmt.Errorf("%s refused the files (%w): %s", filepath.Base(argv[0]), err, bytes.TrimSpace(text))
	}
	return nil
}
