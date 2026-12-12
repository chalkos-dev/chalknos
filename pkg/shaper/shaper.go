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

// UploadHandle and DownloadHandle are the handles of a Shaper's CAKE on its link and on its IFB
// device, cafe: and caff:, which mark them as the Shaper's: router-shaper unshapes a link of its
// upload CAKE, and router-vrf deletes an IFB device of its download CAKE alone.
const (
	UploadHandle   = 0xcafe
	DownloadHandle = 0xcaff
)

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
	// Shaped are the links of an owned redirect or of an owned upload CAKE, by link, with the
	// device each redirects to, empty for none or one that is gone.
	Shaped() (map[string]string, error)
	// Unshape removes the link's owned redirect and its CAKE.
	Unshape(link string) error
}

// Keep sets each link's redirect to its device, and unshapes every other link of an owned redirect
// or upload CAKE, also one whose device is gone or whose unshaping failed halfway: it removes the
// link's CAKE and the redirect. A link or device that is missing is left for a later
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
	shaped, err := k.Shaped()
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	for link := range shaped {
		if _, ok := wanted[link]; !ok {
			if err := k.Unshape(link); err != nil {
				errs = append(errs, fmt.Errorf("unshape %s: %w", link, err))
			}
		}
	}
	return errors.Join(errs...)
}
