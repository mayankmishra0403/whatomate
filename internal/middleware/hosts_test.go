package middleware

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/valyala/fasthttp"
	"github.com/zerodha/fastglue"
)

func hostReq(host, path string) *fastglue.Request {
	ctx := &fasthttp.RequestCtx{}
	ctx.Request.Header.SetHost(host)
	ctx.Request.SetRequestURI(path)
	return &fastglue.Request{RequestCtx: ctx}
}

func TestAllowedHosts(t *testing.T) {
	mw := AllowedHosts(ParseAllowedHosts(" WhatsApp.Example.com , ,other.example.com"))

	for _, tc := range []struct {
		host, path string
		allowed    bool
	}{
		{"whatsapp.example.com", "/api/auth/login", true},
		{"WHATSAPP.EXAMPLE.COM:443", "/api/contacts", true},
		{"other.example.com", "/", true},
		{"8080-abc.instabox.tech", "/api/auth/login", false},
		{"8080-abc.instabox.tech", "/", false},
		{"127.0.0.1:8080", "/api/contacts", false},
		{"", "/api/contacts", false},
		{"8080-abc.instabox.tech", "/health", true},
		{"127.0.0.1:8080", "/ready", true},
	} {
		req := hostReq(tc.host, tc.path)
		got := mw(req)
		if tc.allowed {
			assert.NotNil(t, got, "%s %s should pass", tc.host, tc.path)
		} else {
			assert.Nil(t, got, "%s %s should be blocked", tc.host, tc.path)
			assert.Equal(t, fasthttp.StatusMisdirectedRequest, req.RequestCtx.Response.StatusCode())
		}
	}
}

func TestAllowedHosts_EmptyAllowsAll(t *testing.T) {
	mw := AllowedHosts(ParseAllowedHosts(""))
	assert.NotNil(t, mw(hostReq("anything.example", "/api/x")))
}

func ipReq(remote string, headers map[string]string) *fastglue.Request {
	ctx := &fasthttp.RequestCtx{}
	host, port, _ := net.SplitHostPort(remote)
	ctx.SetRemoteAddr(&net.TCPAddr{IP: net.ParseIP(host), Port: atoiOr(port)})
	for k, v := range headers {
		ctx.Request.Header.Set(k, v)
	}
	return &fastglue.Request{RequestCtx: ctx}
}

func atoiOr(s string) int {
	n := 0
	for _, c := range s {
		n = n*10 + int(c-'0')
	}
	return n
}

func TestExtractClientIP(t *testing.T) {
	const remote = "127.0.0.1:5555"
	for name, tc := range map[string]struct {
		trust   bool
		headers map[string]string
		want    string
	}{
		"no proxy trust ignores headers": {false, map[string]string{"X-Forwarded-For": "1.2.3.4", "CF-Connecting-IP": "5.6.7.8"}, "127.0.0.1"},
		"cloudflare header wins":         {true, map[string]string{"CF-Connecting-IP": "203.0.113.9", "X-Forwarded-For": "9.9.9.9, 203.0.113.9"}, "203.0.113.9"},
		"forged leftmost xff ignored":    {true, map[string]string{"X-Forwarded-For": "6.6.6.6, 198.51.100.7"}, "198.51.100.7"},
		"single xff":                     {true, map[string]string{"X-Forwarded-For": "198.51.100.7"}, "198.51.100.7"},
		"garbage xff tail skipped":       {true, map[string]string{"X-Forwarded-For": "198.51.100.7, not-an-ip"}, "198.51.100.7"},
		"garbage cf header falls back":   {true, map[string]string{"CF-Connecting-IP": "evil", "X-Real-IP": "192.0.2.1"}, "192.0.2.1"},
		"all garbage uses connection":    {true, map[string]string{"X-Forwarded-For": "a, b", "X-Real-IP": "c"}, "127.0.0.1"},
		"ipv6 cloudflare":                {true, map[string]string{"CF-Connecting-IP": "2001:db8::1"}, "2001:db8::1"},
	} {
		got := extractClientIP(ipReq(remote, tc.headers), tc.trust)
		assert.Equal(t, tc.want, got, name)
	}
}
