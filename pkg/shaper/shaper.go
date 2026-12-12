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
	// every packet to the device. It does nothing while the link is missing, and removes the
	// redirect while the device is.
	Redirect(link, device string) error
	// Redirects are the links' redirects that the keeper owns, by link, with the device each
	// redirects to, empty for one that is gone.
	Redirects() (map[string]string, error)
	// Unshape removes the link's owned redirect and its CAKE.
	Unshape(link string) error
}

// Keep sets each link's redirect to its device, and unshapes every other link of an owned
// redirect, also one to a device that is gone: it removes the redirect and the link's CAKE. A link or device that is missing is left for a later
// call.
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
	for link := range redirects {
		if _, ok := wanted[link]; !ok {
			if err := k.Unshape(link); err != nil {
				errs = append(errs, fmt.Errorf("unshape %s: %w", link, err))
			}
		}
	}
	return errors.Join(errs...)
}
