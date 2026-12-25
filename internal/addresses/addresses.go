// Package addresses decides where the server may connect to when a person chose the address.
package addresses

import (
	"net/netip"
	"slices"
)

// special holds the addresses that aren't ordinary public ones. They lead to this computer, to
// a private network, or nowhere. Go's IsPrivate knows only some of them, and its documentation
// says that it isn't meant for deciding about access. The lists are from
// https://www.iana.org/assignments/iana-ipv4-special-registry and iana-ipv6-special-registry.
var special = prefixes(
	"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8",
	"169.254.0.0/16", // where cloud servers keep their own passwords
	"172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24", "192.31.196.0/24", "192.52.193.0/24", "192.88.99.0/24",
	"192.168.0.0/16", "192.175.48.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24",
	"224.0.0.0/4", "240.0.0.0/4",
	"168.63.129.16/32", // not on the list: servers at Microsoft Azure reach Azure's own service there

	"2001::/23", "2001:db8::/32", "2002::/16", "2620:4f:8000::/48", "3fff::/20",
)

// publicIPv6 is the only part of IPv6 that is in public use.
var publicIPv6 = netip.MustParsePrefix("2000::/3")

func prefixes(texts ...string) (list []netip.Prefix) {
	for _, text := range texts {
		list = append(list, netip.MustParsePrefix(text))
	}
	return list
}

// Allowed decides whether the server may connect to an address. Local ones are allowed only if the
// administrator listed exactly this address and port. Public ones need encryption.
func Allowed(address netip.AddrPort, encrypted bool, local []netip.AddrPort) bool {
	ip := address.Addr().Unmap() // an IPv4 address may be written as an IPv6 one
	if slices.Contains(local, netip.AddrPortFrom(ip, address.Port())) {
		return true
	}
	if !encrypted || ip.Zone() != "" || (ip.Is6() && !publicIPv6.Contains(ip)) {
		return false
	}
	return !slices.ContainsFunc(special, func(prefix netip.Prefix) bool { return prefix.Contains(ip) })
}
