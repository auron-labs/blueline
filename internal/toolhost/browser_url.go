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

// isLocalHost reports whether host is on this machine or its local network,
// where a user's running app listens and plain http is acceptable: localhost
// and *.localhost, mDNS *.local names, and loopback, private (RFC 1918 and
// fc00::/7) or link-local IP addresses.
func isLocalHost(host string) bool {
	host = strings.ToLower(host)
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast())
}

// NormalizeBrowserURL turns what the user typed into a loadable address.
// A bare host gets https, a bare local host (localhost:3000, 127.0.0.1,
// [::1], 192.168.1.20:3000, myhost.local) gets http. Only https is accepted,
// plus http for localhost and local network hosts (see isLocalHost): file:,
// javascript:, data: and the like never load.
func NormalizeBrowserURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("Enter a web address.") //nolint:revive,staticcheck // shown as is under the browser pane's address field
	}
	if !strings.Contains(raw, "://") {
		if m := schemePrefix.FindString(raw); m != "" && !isPort(raw[len(m):]) {
			return "", fmt.Errorf("%s addresses are not supported. Use http:// for local addresses or https://.", strings.TrimSuffix(m, ":")) //nolint:revive,staticcheck // shown as is under the browser pane's address field
		}
		raw = "//" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("%q is not a valid web address.", strings.TrimPrefix(raw, "//")) //nolint:revive,staticcheck // shown as is under the browser pane's address field
	}
	if u.Scheme != "" && u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("%s addresses are not supported. Use http:// for local addresses or https://.", u.Scheme) //nolint:revive,staticcheck // shown as is under the browser pane's address field
	}
	if u.Hostname() == "" {
		return "", fmt.Errorf("%q is not a valid web address.", strings.TrimPrefix(raw, "//")) //nolint:revive,staticcheck // shown as is under the browser pane's address field
	}
	local := isLocalHost(u.Hostname())
	switch {
	case u.Scheme == "":
		u.Scheme = "https"
		if local {
			u.Scheme = "http"
		}
	case u.Scheme == "http" && !local:
		return "", errors.New("Plain http is only allowed for localhost and local network addresses. Use https://.") //nolint:revive,staticcheck // shown as is under the browser pane's address field
	}
	return u.String(), nil
}

func isPort(rest string) bool {
	digits, _, _ := strings.Cut(rest, "/")
	_, err := strconv.ParseUint(digits, 10, 16)
	return err == nil
}
