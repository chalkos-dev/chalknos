// Package kernel reads the kernel's state that the router's hooks report: its routes, through
// netlink.
package kernel

// KernelRoute is a route in the kernel's routing tables.
type KernelRoute struct {
	Destination string
	// Type and Protocol are the kernel's names, or numbers it has no name for.
	Type, Protocol string
	Table, Metric  uint32
	NextHops       []*NextHop
}

// NextHop is a next hop of a kernel route.
type NextHop struct {
	// Gateway is empty for a route on the link alone.
	Gateway, Interface string
	// Weight is the next hop's weight among several, from 1; 0 for a route of one next hop.
	Weight uint32
}
