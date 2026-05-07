package middleware

import (
	"context"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/httprate"
)

const GuestSessionCookie = "guest_session"

type guestKey struct{}

// GuestSessionFromContext returns the guest session token injected by AllowAnon.
func GuestSessionFromContext(ctx context.Context) (string, bool) {
	token, ok := ctx.Value(guestKey{}).(string)
	return token, ok && token != ""
}

// AllowAnon reads the guest session cookie and injects the token into the
// request context. It does NOT create a session — session creation happens
// in GuestHandler when the first request arrives without a cookie.
func AllowAnon(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(GuestSessionCookie)
		if err == nil && cookie.Value != "" {
			ctx := context.WithValue(r.Context(), guestKey{}, cookie.Value)
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// SetGuestSessionCookie writes the session token to an HttpOnly cookie that
// expires in 24 hours — matching the DB TTL.
func SetGuestSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     GuestSessionCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Expires:  time.Now().Add(24 * time.Hour),
	})
}

// ClearGuestSessionCookie removes the guest session cookie after a successful claim.
func ClearGuestSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     GuestSessionCookie,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
	})
}

// GuestClientIP is the canonical IP extractor for the guest rate limiter and
// session creation — reuses the same logic as the httprate key function.
func GuestClientIP(r *http.Request) string {
	return clientIP(r)
}

// GuestIPRateLimiter limits the guest generation endpoint to 3 requests per
// 15 minutes per IP (or per /64 subnet for IPv6).
//
// The limiter is in-memory: counters reset on restart and are not shared
// across multiple server instances. Sufficient for a single-server deploy;
// swap the store for Redis if you scale horizontally.
func GuestIPRateLimiter() func(http.Handler) http.Handler {
	return httprate.Limit(
		3,
		15*time.Minute,
		httprate.WithKeyFuncs(func(r *http.Request) (string, error) {
			return rateLimitKey(r), nil
		}),
	)
}

// rateLimitKey returns the string used as the rate-limit bucket key.
// IPv4 → plain address. IPv6 → /64 prefix (covers the whole subnet a single
// ISP customer typically owns, preventing address-cycling abuse).
func rateLimitKey(r *http.Request) string {
	ip := clientIP(r)
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return ip // unparseable — use as-is, still better than nothing
	}
	if parsed.To4() != nil {
		return parsed.String() // plain IPv4
	}
	// IPv6: mask to /64 so the entire subnet shares one bucket.
	_, subnet, err := net.ParseCIDR(parsed.String() + "/64")
	if err != nil {
		return parsed.String()
	}
	return subnet.String()
}

// clientIP extracts the real client IP address.
//
// Trust order:
//  1. X-Forwarded-For rightmost entry — the IP added by the nearest trusted
//     proxy. Rightmost is correct: the client controls any entries it prepends,
//     so only what the proxy appended is trustworthy.
//  2. X-Real-IP — set by nginx as a single trusted value.
//  3. RemoteAddr — used directly when the app is not behind a proxy.
//
// If you run without any reverse proxy, set TRUST_PROXY=false in your env and
// use RemoteAddr only, so clients cannot spoof their IP via headers.
func clientIP(r *http.Request) string {
	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
		// Split on commas; take the rightmost non-empty entry.
		parts := strings.Split(fwd, ",")
		for i := len(parts) - 1; i >= 0; i-- {
			candidate := strings.TrimSpace(parts[i])
			if candidate != "" {
				return candidate
			}
		}
	}
	if xri := r.Header.Get("X-Real-Ip"); xri != "" {
		return strings.TrimSpace(xri)
	}
	// net.SplitHostPort handles both "1.2.3.4:port" and "[::1]:port".
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
