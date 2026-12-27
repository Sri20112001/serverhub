package middleware

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestOrigins(t *testing.T) {
	for in, want := range map[string]string{
		"https://example.com/app": "https://example.com",
		" http://h:5173 ":         "http://h:5173",
		"nonsense":                "",
	} {
		if got := OriginOf(in); got != want {
			t.Errorf("OriginOf(%q)=%q, want %q", in, got, want)
		}
	}
	for origin, want := range map[string]bool{
		"http://localhost:3000": true, "http://10.1.2.3": true,
		"http://192.168.1.5:8081": true, "http://172.20.0.1": true,
		"http://10.example.com": false, "http://172.32.0.1": false, "https://example.com": false,
	} {
		if got := IsPrivateOrigin(origin); got != want {
			t.Errorf("IsPrivateOrigin(%q)=%v, want %v", origin, got, want)
		}
	}
}

func TestSpoofedForwardedForIsIgnored(t *testing.T) {
	gin.SetMode(gin.TestMode)
	run := func(peer string) (last int) {
		r := gin.New()
		if err := r.SetTrustedProxies([]string{"127.0.0.1"}); err != nil {
			t.Fatal(err)
		}
		r.POST("/login", LoginRateLimit(nil, nil), func(c *gin.Context) { c.Status(http.StatusUnauthorized) })
		for i := 0; i < 6; i++ {
			req := httptest.NewRequest("POST", "/login", nil)
			req.RemoteAddr = peer + ":1234"
			req.Header.Set("X-Forwarded-For", "9.9.9."+strconv.Itoa(i))
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			last = w.Code
		}
		return last
	}
	if got := run("203.0.113.7"); got != http.StatusTooManyRequests {
		t.Errorf("untrusted peer: want 429, got %d", got)
	}
	if got := run("127.0.0.1"); got != http.StatusUnauthorized {
		t.Errorf("trusted proxy with distinct clients: want 401, got %d", got)
	}
}

func TestLockoutStaysWithTheOffendingAddress(t *testing.T) {
	l := NewLoginLimiter()
	fail := func(ip string, n int) {
		for i := 0; i < n; i++ {
			l.recordFailure(ip, "admin")
		}
		delete(l.ipHits, ip) // look past the one-minute IP window
	}
	fail("1.1.1.1", pairMaxFailures)
	if b, _ := l.blocked("1.1.1.1", "admin"); !b {
		t.Error("offending address should be locked out")
	}
	if b, _ := l.blocked("2.2.2.2", "admin"); b {
		t.Error("owner on another address should not be locked out")
	}
	l.recordSuccess("2.2.2.2", "admin")
	if b, _ := l.blocked("1.1.1.1", "admin"); !b {
		t.Error("owner's login must not release the offending address")
	}
	fail("3.3.3.3", acctMaxFailures)
	if b, _ := l.blocked("2.2.2.2", "admin"); !b {
		t.Error("account-wide backstop should engage")
	}
}

func TestClientKey(t *testing.T) {
	if clientKey("2001:db8::1") != clientKey("2001:db8::ffff") {
		t.Error("same /64 should share a key")
	}
	if clientKey("1.2.3.4") == clientKey("1.2.3.5") {
		t.Error("IPv4 addresses must stay distinct")
	}
}
