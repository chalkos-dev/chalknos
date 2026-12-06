// Package firewall loads the router's firewall: the ruleset its output rendered, or a fallback.
package firewall

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/chalkos-dev/chalkos/pkg/tool"
)

// ErrRefused is the error of Load when nft refused the rendered ruleset and the fallback is loaded
// in its place.
var ErrRefused = errors.New("nft refused the rendered ruleset; the fallback ruleset is loaded")

// Load loads the rendered ruleset with nft, or the ruleset fallback, which forwards nothing, when
// the node has none rendered, as in maintenance mode or when its config did not render. A rendered
// ruleset that nft refuses leaves the fallback in place and fails with ErrRefused.
func Load(ctx context.Context, run tool.Runner, ruleset, fallback string, stderr io.Writer) error {
	loadFallback := func() error {
		if _, err := tool.Run(ctx, run, "nft", "-f", fallback); err != nil {
			return fmt.Errorf("load the fallback ruleset %s: %w", fallback, err)
		}
		return nil
	}
	if _, err := os.Stat(ruleset); err != nil {
		fmt.Fprintln(stderr, "the node has no rendered ruleset; loading the fallback ruleset, which forwards nothing")
		return loadFallback()
	}
	if _, err := tool.Run(ctx, run, "nft", "-f", ruleset); err == nil {
		return nil
	}
	fmt.Fprintf(stderr, "nft refused %s; loading the fallback ruleset, which forwards nothing\n", ruleset)
	if err := loadFallback(); err != nil {
		return err
	}
	return ErrRefused
}
