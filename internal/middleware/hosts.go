package middleware

import (
	"net"
	"strings"

	"github.com/valyala/fasthttp"
	"github.com/zerodha/fastglue"
)

// ParseAllowedHosts parses a comma-separated list of host names (without
// scheme or port) into a lower-cased set.
func ParseAllowedHosts(allowedHosts string) map[string]bool {
	hosts := make(map[string]bool)
	for _, h := range strings.Split(allowedHosts, ",") {
		h = strings.ToLower(strings.TrimSpace(h))
		if h != "" {
			hosts[h] = true
		}
	}
	return hosts
}

// requestHost returns the request's Host header without the port, lower-cased.
func requestHost(r *fastglue.Request) string {
	host := strings.ToLower(strings.TrimSpace(string(r.RequestCtx.Host())))
	if h, _, err := net.SplitHostPort(host); err == nil {
		return h
	}
	return host
}

// AllowedHosts rejects requests whose Host header is not in the allow-list.
// It closes side doors to the app, such as a hosting provider's direct
// preview URL that bypasses the CDN, its client IP headers and its rate
// limiting. An empty allow-list allows every host. The /health and /ready
// probes are always allowed so local health checks keep working.
func AllowedHosts(allowed map[string]bool) fastglue.FastMiddleware {
	return func(r *fastglue.Request) *fastglue.Request {
		if len(allowed) == 0 {
			return r
		}
		switch string(r.RequestCtx.Path()) {
		case "/health", "/ready":
			return r
		}
		if allowed[requestHost(r)] {
			return r
		}
		r.RequestCtx.SetStatusCode(fasthttp.StatusMisdirectedRequest)
		r.RequestCtx.SetContentType("application/json")
		r.RequestCtx.SetBodyString(`{"status":"error","message":"Host not allowed"}`)
		return nil
	}
}
