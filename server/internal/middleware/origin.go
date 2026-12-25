package middleware

import (
	"net"
	"net/url"
	"strings"
)

// OriginOf reduces a URL such as "https://host/app" to its origin
// "https://host", the form browsers send. It returns "" for invalid input.
func OriginOf(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// IsPrivateOrigin reports whether an origin is localhost or a literal
// loopback/private IP. Hostnames never match, whatever they start with.
func IsPrivateOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if u.Hostname() == "localhost" {
		return true
	}
	ip := net.ParseIP(u.Hostname())
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}
