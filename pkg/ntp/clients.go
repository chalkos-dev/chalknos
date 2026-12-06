// Package ntp holds the router's diagnostic of its time server, which asks chronyd through
// chronyc.
package ntp

import (
	"context"
	"io"

	"github.com/chalkos-dev/chalkos/pkg/tool"
)

// Clients prints the NTP clients chronyd answered, as chronyc -n clients prints them, an empty
// line, and its counts of requests, as chronyc serverstats prints them, asking the chronyd of the
// node's loopback addresses with the chronyc of path chronyc. A failure of the first does not stop
// the second, whose error Clients returns.
func Clients(ctx context.Context, run tool.Runner, chronyc string, stdout io.Writer) error {
	out, _ := tool.Run(ctx, run, chronyc, "-h", "127.0.0.1,::1", "-n", "clients")
	if _, err := stdout.Write(append(out, '\n')); err != nil {
		return err
	}
	out, err := tool.Run(ctx, run, chronyc, "-h", "127.0.0.1,::1", "serverstats")
	if _, werr := stdout.Write(out); werr != nil {
		return werr
	}
	return err
}
