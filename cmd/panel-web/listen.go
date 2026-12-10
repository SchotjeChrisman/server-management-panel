package main

import (
	"net"
	"net/netip"
)

// isOnThisMachineOnly says whether a listen address can only be reached from the server itself:
// its host is a loopback address such as 127.0.0.1 or ::1. A name counts as reachable from
// elsewhere, "localhost" included, because a name can be made to mean any address.
func isOnThisMachineOnly(listenAddress string) bool {
	host, _, err := net.SplitHostPort(listenAddress)
	if err != nil {
		return false
	}
	address, err := netip.ParseAddr(host)
	return err == nil && address.IsLoopback()
}
