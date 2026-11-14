package toolhost

// browser_url.go: the addresses the built-in browser opens.

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// schemePrefix matches "scheme:" at the start of an address; a port
// ("localhost:3000") looks the same until the text after the colon is seen.
var schemePrefix = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)

// isLoopbackHost reports whether host is the machine's own address, where
// a user's running app listens and plain http is acceptable.
func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// NormalizeBrowserURL turns what the user typed into a loadable address.
// A bare host gets https, a bare loopback host (localhost:3000, 127.0.0.1,
// [::1]) gets http. Only https is accepted, plus http for loopback hosts:
// file:, javascript:, data: and the like never load.
func NormalizeBrowserURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("Enter a web address.") //nolint:revive,staticcheck // shown as is under the browser pane's address field
	}
	if !strings.Contains(raw, "://") {
		if m := schemePrefix.FindString(raw); m != "" && !isPort(raw[len(m):]) {
			return "", fmt.Errorf("%s addresses are not supported. Use http://localhost or https://.", strings.TrimSuffix(m, ":")) //nolint:revive,staticcheck // shown as is under the browser pane's address field
		}
		raw = "//" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("%q is not a valid web address.", strings.TrimPrefix(raw, "//")) //nolint:revive,staticcheck // shown as is under the browser pane's address field
	}
	if u.Scheme != "" && u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("%s addresses are not supported. Use http://localhost or https://.", u.Scheme) //nolint:revive,staticcheck // shown as is under the browser pane's address field
	}
	if u.Hostname() == "" {
		return "", fmt.Errorf("%q is not a valid web address.", strings.TrimPrefix(raw, "//")) //nolint:revive,staticcheck // shown as is under the browser pane's address field
	}
	loopback := isLoopbackHost(u.Hostname())
	switch {
	case u.Scheme == "":
		u.Scheme = "https"
		if loopback {
			u.Scheme = "http"
		}
	case u.Scheme == "http" && !loopback:
		return "", errors.New("Plain http is only allowed for localhost. Use https://.") //nolint:revive,staticcheck // shown as is under the browser pane's address field
	}
	return u.String(), nil
}

func isPort(rest string) bool {
	digits, _, _ := strings.Cut(rest, "/")
	_, err := strconv.ParseUint(digits, 10, 16)
	return err == nil
}
