package page

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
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
