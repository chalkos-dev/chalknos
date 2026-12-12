// Package shaper redirects what arrives on a shaped link to its IFB device, whose CAKE shapes the
// download: chalkos-router shaper watch keeps each link's ingress queueing discipline and its
// redirect, which networkd does not set, and removes the redirects of links no longer shaped.
package shaper

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/chalkos-dev/chalkos-router/pkg/derive"
)

// File is the file of the output router-shaper: the shaped links and their IFB devices.
const File = "shaper.json"

// Link is a shaped link and its IFB device, by name, in File.
type Link struct {
	Interface string `json:"interface"`
	Device    string `json:"device"`
}

// Read reads the shaped links of the file at path; none without the file.
func Read(path string) ([]Link, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var links []Link
	if err := json.Unmarshal(data, &links); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return links, nil
}

// Kernel sets and reads the links' redirects, by the links' and devices' names.
type Kernel interface {
	// Redirect gives the link an ingress queueing discipline and a filter on it that redirects
	// every packet to the device, and does nothing while the link or the device is missing.
	Redirect(link, device string) error
	// Redirects are the links' redirects of every packet to another device, by link.
	Redirects() (map[string]string, error)
	// Unredirect removes the link's redirect to the device.
	Unredirect(link, device string) error
}

// Keep sets each link's redirect to its device, and removes every other redirect to a Shaper's
// device. A link or device that is missing is left for a later call.
func Keep(k Kernel, links []Link) error {
	var errs []error
	wanted := map[string]string{}
	for _, l := range links {
		wanted[l.Interface] = l.Device
		if err := k.Redirect(l.Interface, l.Device); err != nil {
			errs = append(errs, fmt.Errorf("redirect %s to %s: %w", l.Interface, l.Device, err))
		}
	}
	redirects, err := k.Redirects()
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	for link, device := range redirects {
		if strings.HasPrefix(device, derive.ShaperDevicePrefix) && wanted[link] != device {
			if err := k.Unredirect(link, device); err != nil {
				errs = append(errs, fmt.Errorf("remove the redirect of %s to %s: %w", link, device, err))
			}
		}
	}
	return errors.Join(errs...)
}
