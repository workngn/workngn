package addresses

import (
	"net/netip"
	"testing"
)

func TestWhichAddressesAreAllowed(t *testing.T) {
	local := []netip.AddrPort{netip.MustParseAddrPort("192.168.1.20:11434"), netip.MustParseAddrPort("[fd00::5]:8000")}
	for _, tt := range []struct {
		address   string
		encrypted bool
		want      bool
	}{
		{"8.8.8.8:443", true, true},
		{"8.8.8.8:8443", true, true},
		{"[2606:4700:4700::1111]:443", true, true},
		{"8.8.8.8:80", false, false}, // public, so it needs HTTPS
		{"192.168.1.20:11434", false, true},
		{"192.168.1.20:11434", true, true},
		{"[::ffff:192.168.1.20]:11434", false, true}, // the same address in another way
		{"[fd00::5]:8000", false, true},
		{"192.168.1.20:11435", true, false}, // another port
		{"192.168.1.21:11434", true, false},
		{"[fd00::5]:8001", true, false},
	} {
		if got := Allowed(netip.MustParseAddrPort(tt.address), tt.encrypted, local); got != tt.want {
			t.Errorf("%s, encrypted %v: %v", tt.address, tt.encrypted, got)
		}
	}
	for _, inside := range []string{
		"0.0.0.0", "0.1.2.3", "10.0.0.1", "100.64.0.1", "100.100.100.200", "127.0.0.1", "127.9.9.9", "169.254.169.254", "168.63.129.16",
		"172.16.0.1", "172.31.255.255", "192.0.0.8", "192.0.2.1", "192.88.99.1", "192.168.0.1", "198.18.0.1", "198.19.255.255",
		"198.51.100.1", "203.0.113.1", "224.0.0.1", "239.255.255.255", "240.0.0.1", "255.255.255.255",
		"::", "::1", "::127.0.0.1", "::ffff:127.0.0.1", "::ffff:10.0.0.1", "64:ff9b::a00:1", "64:ff9b:1::1", "100::1", "2001::1", "2001:db8::1",
		"2002:7f00:1::", "3fff::1", "5f00::1", "fc00::1", "fd00:ec2::254", "fe80::1", "fe80::1%en0", "fec0::1", "ff02::1", "2620:4f:8000::1",
	} {
		if Allowed(netip.AddrPortFrom(netip.MustParseAddr(inside), 443), true, local) {
			t.Errorf("%s is allowed", inside)
		}
	}
}
