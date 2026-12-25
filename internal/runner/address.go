package runner

import (
	"errors"
	"net/netip"
	"net/url"
	"strings"
)

// These texts never repeat the address, because it may contain a password.
var (
	errBadAddress = errors.New("this address doesn't work. Use only the first part of what your browser shows, such as https://chat.example.com")
	errNoHTTPS    = errors.New("this address has no https, so others on the network could read this computer's secret key.\nIf you trust the network, add --insecure")
)

// checkAddress returns the server's address in its shortest form. Only HTTPS is allowed, except to
// this computer itself. risky means that the address is allowed only because of insecure.
func checkAddress(text string, insecure bool) (address string, risky bool, err error) {
	u, err := url.Parse(text)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" ||
		u.User != nil || strings.Trim(u.Path, "/") != "" || strings.ContainsAny(text, "?#") {
		return "", false, errBadAddress
	}
	host := strings.ToLower(u.Host)
	if u.Scheme == "http" && !thisComputer(strings.ToLower(u.Hostname())) {
		if !insecure {
			return "", false, errNoHTTPS
		}
		risky = true
	}
	return u.Scheme + "://" + host, risky, nil
}

func thisComputer(host string) bool {
	ip, err := netip.ParseAddr(host)
	return host == "localhost" || (err == nil && ip.IsLoopback())
}
