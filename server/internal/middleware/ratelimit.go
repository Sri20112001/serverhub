package middleware

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"serverhub/internal/applog"
)

// Login rate limiting.
//
// Three throttles protect the password endpoints:
//   - per-IP sliding window: ipMaxAttempts attempts per ipWindow.
//   - per-account-and-IP: pairMaxFailures consecutive failures lock that
//     address out of the account for a doubling backoff (baseLockout, capped
//     at maxLockout). The account's owner can still log in from elsewhere.
//   - per-account: acctMaxFailures failures from all addresses combined lock
//     the account everywhere, as the backstop against distributed guessing.
//
// A successful login clears the account's streak and that address's own.
const (
	ipMaxAttempts   = 5
	ipWindow        = time.Minute
	pairMaxFailures = 10
	acctMaxFailures = 100
	baseLockout     = time.Minute
	maxLockout      = 30 * time.Minute
	maxTrackedIPs   = 10000
	maxTrackedAccts = 10000
)

type acctState struct {
	failures     int
	lockoutUntil time.Time
	lockLevel    int // doublings applied, caps the backoff
}

// LoginLimiter is safe for concurrent use. It is pure in-memory state:
// restarting the server resets all counters (fail-closed only while running,
// which is the correct trade-off for a single-instance control plane).
type LoginLimiter struct {
	mu       sync.Mutex
	ipHits   map[string][]time.Time
	accounts map[string]*acctState
}

// NewLoginLimiter returns an empty limiter.
func NewLoginLimiter() *LoginLimiter {
	return &LoginLimiter{
		ipHits:   map[string][]time.Time{},
		accounts: map[string]*acctState{},
	}
}

func (l *LoginLimiter) pruneLocked(now time.Time, ip string) []time.Time {
	hits := l.ipHits[ip]
	kept := hits[:0]
	for _, t := range hits {
		if now.Sub(t) < ipWindow {
			kept = append(kept, t)
		}
	}
	return kept
}

// blocked reports whether the IP or account is currently throttled, with the
// time the caller must wait before retrying.
func (l *LoginLimiter) blocked(ip, user string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if hits := l.pruneLocked(now, ip); len(hits) >= ipMaxAttempts {
		oldest := hits[0]
		for _, t := range hits[1:] {
			if t.Before(oldest) {
				oldest = t
			}
		}
		return true, ipWindow - now.Sub(oldest)
	}
	if user != "" {
		for _, key := range []string{pairKey(ip, user), acctKey(user)} {
			if st, ok := l.accounts[key]; ok && now.Before(st.lockoutUntil) {
				return true, time.Until(st.lockoutUntil)
			}
		}
	}
	return false, 0
}

// recordFailure registers a failed authentication for the IP and account.
func (l *LoginLimiter) recordFailure(ip, user string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if len(l.ipHits) >= maxTrackedIPs {
		l.ipHits = map[string][]time.Time{}
	}
	l.ipHits[ip] = append(l.pruneLocked(now, ip), now)
	if user == "" {
		return
	}
	if len(l.accounts) >= maxTrackedAccts {
		l.accounts = map[string]*acctState{}
	}
	l.countLocked(pairKey(ip, user), pairMaxFailures, now)
	l.countLocked(acctKey(user), acctMaxFailures, now)
}

// The prefixes keep the two kinds of key apart whatever the username contains.
func pairKey(ip, user string) string { return "pair|" + ip + "|" + user }
func acctKey(user string) string     { return "acct|" + user }

// clientKey groups IPv6 addresses by /64, since one host controls a whole /64.
func clientKey(addr string) string {
	ip := net.ParseIP(addr)
	if ip == nil || ip.To4() != nil {
		return addr
	}
	return ip.Mask(net.CIDRMask(64, 128)).String()
}

func (l *LoginLimiter) countLocked(key string, limit int, now time.Time) {
	st, ok := l.accounts[key]
	if !ok {
		st = &acctState{}
		l.accounts[key] = st
	}
	st.failures++
	if st.failures >= limit && now.After(st.lockoutUntil) {
		backoff := baseLockout << st.lockLevel
		if backoff > maxLockout || backoff <= 0 {
			backoff = maxLockout
		}
		st.lockoutUntil = now.Add(backoff)
		if backoff < maxLockout {
			st.lockLevel++
		}
	}
}

// recordSuccess clears the failure streaks of the account and this address (the IP sliding window
// is left intact — a burst of logins from one address stays throttled).
func (l *LoginLimiter) recordSuccess(ip, user string) {
	if user == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.accounts, acctKey(user))
	delete(l.accounts, pairKey(ip, user))
}

// peekUsername best-effort extracts the login username from the request body
// without consuming it (the handler still needs to bind the body).
func peekUsername(c *gin.Context) string {
	if c.Request.Body == nil {
		return ""
	}
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		return ""
	}
	_ = c.Request.Body.Close()
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	var v struct {
		Username string `json:"username"`
	}
	if err := json.Unmarshal(body, &v); err != nil {
		return ""
	}
	return v.Username
}

// LoginRateLimit throttles brute force against the login/token endpoints.
// Successful and failed attempts are recorded by inspecting the response
// status after the handler runs (200 = success, 401 = failure); lockouts
// are audit-logged to the append-only store.
func LoginRateLimit(gdb *gorm.DB, l *LoginLimiter) gin.HandlerFunc {
	if l == nil {
		l = NewLoginLimiter()
	}
	return func(c *gin.Context) {
		ip := clientKey(c.ClientIP())
		user := peekUsername(c)
		if blocked, wait := l.blocked(ip, user); blocked {
			secs := int(wait.Seconds()) + 1
			c.Header("Retry-After", itoa(secs))
			applog.Warn(gdb, "auth", "login throttled ip="+ip+" user="+user)
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "too many login attempts, retry later"})
			return
		}
		c.Next()
		switch c.Writer.Status() {
		case http.StatusOK:
			l.recordSuccess(ip, user)
		case http.StatusUnauthorized:
			l.recordFailure(ip, user)
			if blocked, _ := l.blocked(ip, user); blocked {
				applog.Warn(gdb, "auth", "login lockout engaged user="+user+" ip="+ip)
			}
		}
	}
}

func itoa(n int) string {
	if n < 0 {
		n = 0
	}
	var buf [16]byte
	i := len(buf)
	if n == 0 {
		i--
		buf[i] = '0'
	}
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
