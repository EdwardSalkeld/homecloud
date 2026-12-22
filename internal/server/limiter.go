package server

import (
	"net"
	"net/http"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const (
	loginBurst      = 10
	loginInterval   = 3 * time.Second
	maxLimitedAddrs = 10_000
)

// limiter slows repeated login attempts from one address.
type limiter struct {
	mu    sync.Mutex
	addrs map[string]*rate.Limiter
}

func (l *limiter) allow(r *http.Request) bool {
	addr := clientAddr(r)
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.addrs == nil || len(l.addrs) >= maxLimitedAddrs {
		l.addrs = map[string]*rate.Limiter{}
	}
	bucket, ok := l.addrs[addr]
	if !ok {
		bucket = rate.NewLimiter(rate.Every(loginInterval), loginBurst)
		l.addrs[addr] = bucket
	}
	return bucket.Allow()
}

// clientAddr believes X-Real-IP only from a proxy on this machine. It decides
// nothing but the rate limit.
func clientAddr(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		if real := net.ParseIP(r.Header.Get("X-Real-IP")); real != nil {
			return real.String()
		}
	}
	return host
}
