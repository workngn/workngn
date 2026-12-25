package httpapi

import (
	"net/http"
	"net/netip"
	"slices"
	"strings"
)

// visitor returns the address that a request comes from, for the limits that count by address.
//
// A program in front of the server, such as nginx or Caddy, hides that address. It adds it at the end of
// X-Forwarded-For, behind whatever the visitor wrote there. So the header counts only if the connection
// comes from a program that the administrator trusts. Then this reads from the end and stops at the first
// address that isn't trusted. Whatever stands before it could be invented.
func (s server) visitor(r *http.Request) string {
	from, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return ""
	}
	address := from.Addr().Unmap()
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for _, hop := range slices.Backward(hops) {
		if !s.trusts(address) {
			break
		}
		before, ok := hopAddress(strings.TrimSpace(hop))
		if !ok {
			break
		}
		address = before
	}
	return address.String()
}

func (s server) trusts(address netip.Addr) bool {
	return slices.ContainsFunc(s.trusted, func(network netip.Prefix) bool { return network.Contains(address) })
}

// hopAddress also understands an address with a port, which some programs write.
func hopAddress(text string) (netip.Addr, bool) {
	address, err := netip.ParseAddr(text)
	if err != nil {
		withPort, err := netip.ParseAddrPort(text)
		if err != nil {
			return netip.Addr{}, false
		}
		address = withPort.Addr()
	}
	return address.Unmap().WithZone(""), true
}
