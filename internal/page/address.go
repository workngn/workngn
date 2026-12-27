package page

import (
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
)

// OnlyAt passes on only requests to this address, such as http://127.0.0.1:8080, also those for a live
// connection. All others are refused before anything looks at them.
func OnlyAt(address string, next http.Handler) (http.Handler, error) {
	own, err := url.Parse(address)
	if err != nil || own.Hostname() == "" {
		return nil, fmt.Errorf("%q isn't the address of a page", address)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked, err := url.Parse(own.Scheme + "://" + r.Host)
		if err != nil || asked.User != nil || !strings.EqualFold(asked.Hostname(), own.Hostname()) || port(asked) != port(own) {
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "This server only answers at "+address+".", http.StatusMisdirectedRequest)
			return
		}
		next.ServeHTTP(w, r)
	}), nil
}

// port is the one in the address, or the usual one, which browsers leave out.
func port(address *url.URL) string {
	if given := address.Port(); given != "" {
		return given
	}
	return map[string]string{"http": "80", "https": "443"}[address.Scheme]
}

// AfterMove keeps Docker's local health check working. All other requests
// must use the public name and HTTPS, including the runner's live connection.
func AfterMove(built fs.FS, api http.Handler, address, previous string, trusted []netip.Prefix) (http.Handler, error) {
	site, err := withPrevious(built, api, previous)
	if err != nil {
		return nil, err
	}
	public, err := OnlyAt(address, site)
	if err != nil {
		return nil, err
	}
	var warn sync.Once
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/health" && r.Method == http.MethodGet {
			api.ServeHTTP(w, r)
			return
		}
		if r.TLS == nil && r.Header.Get("X-Forwarded-Proto") != "https" {
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "Open "+address+" instead. Use https. If you already do, check X-Forwarded-Proto at the proxy.", http.StatusMisdirectedRequest)
			return
		}
		if r.Header.Get("X-Forwarded-For") != "" {
			from, err := netip.ParseAddrPort(r.RemoteAddr)
			if err == nil && !slices.ContainsFunc(trusted, func(prefix netip.Prefix) bool { return prefix.Contains(from.Addr().Unmap()) }) {
				warn.Do(func() {
					slog.Warn("forwarded visitor address ignored")
				})
			}
		}
		public.ServeHTTP(w, r)
	}), nil
}
