package localmodels

import (
	"net"
	"net/url"
	"strings"
)

// parseLoopbackHTTPURL accepts only direct HTTP loopback URLs so probes never
// leave the Computer or resolve through proxies.
func parseLoopbackHTTPURL(raw string, requirePort bool) (*url.URL, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, false
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme != "http" || parsed.Host == "" || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, false
	}
	if requirePort && parsed.Port() == "" {
		return nil, false
	}
	host := parsed.Hostname()
	if !strings.EqualFold(host, "localhost") {
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() {
			return nil, false
		}
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	parsed.RawPath = ""
	return parsed, true
}

// loopbackHealthURL parses rawURL as a loopback HTTP endpoint with an explicit
// port and returns its /health URL, or an empty string when rawURL is empty,
// invalid, or not on loopback. When stripV1 is true, a trailing /v1 segment is
// removed first, matching localmodels' own engine health check.
func loopbackHealthURL(rawURL string, stripV1 bool) string {
	parsed, ok := parseLoopbackHTTPURL(rawURL, true)
	if !ok {
		return ""
	}
	path := parsed.Path
	if stripV1 {
		path = strings.TrimSuffix(path, "/v1")
	}
	return parsed.Scheme + "://" + parsed.Host + path + "/health"
}
