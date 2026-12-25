package addresses

import (
	"errors"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	ErrInvalid = errors.New("this isn't a web address that the server can use")
	ErrUnsafe  = errors.New("the server may not connect to this address")
)

var (
	hostName = regexp.MustCompile(`^[a-z0-9]([a-z0-9._-]*[a-z0-9])?$`)
	hostPath = regexp.MustCompile(`^(/[A-Za-z0-9_~.-]+)*$`)
)

// Clean checks a web address that a person entered and writes it in one way, without a slash at the end.
// It can't know where a name leads. That is checked at each connection.
func Clean(text string, local []netip.AddrPort) (string, error) {
	text = strings.TrimSpace(text)
	address, err := url.Parse(text)
	if err != nil || len(text) > 300 || address.User != nil || strings.ContainsAny(text, "?#") ||
		(address.Scheme != "https" && address.Scheme != "http") {
		return "", ErrInvalid
	}
	path := strings.TrimRight(address.EscapedPath(), "/")
	if !hostPath.MatchString(path) || slices.Contains(strings.Split(path, "/"), "..") {
		return "", ErrInvalid
	}
	encrypted := address.Scheme == "https"
	usual := uint64(80)
	if encrypted {
		usual = 443
	}
	port := usual
	if text := address.Port(); text != "" {
		if port, err = strconv.ParseUint(text, 10, 16); err != nil || port == 0 {
			return "", ErrInvalid
		}
	} else if strings.HasSuffix(address.Host, ":") {
		return "", ErrInvalid
	}
	host := strings.ToLower(address.Hostname())
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip.Zone() != "" {
			return "", ErrInvalid
		}
		if !Allowed(netip.AddrPortFrom(ip, uint16(port)), encrypted, local) {
			return "", ErrUnsafe
		}
		if ip.Is6() {
			host = "[" + ip.String() + "]"
		}
	} else if !hostName.MatchString(host) {
		return "", ErrInvalid
	} else if !encrypted && len(local) == 0 {
		return "", ErrUnsafe
	}
	if port != usual {
		host += ":" + strconv.FormatUint(port, 10)
	}
	return address.Scheme + "://" + host + path, nil
}
