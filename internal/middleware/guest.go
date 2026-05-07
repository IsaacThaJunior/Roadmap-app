package middleware

import (
	"context"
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

// GuestIPRateLimiter limits the guest generation endpoint to 3 requests per
// 15 minutes per IP. This is the outermost abuse barrier before any DB work.
func GuestIPRateLimiter() func(http.Handler) http.Handler {
	return httprate.Limit(
		3,
		15*time.Minute,
		httprate.WithKeyFuncs(func(r *http.Request) (string, error) {
			return realIP(r), nil
		}),
	)
}

// realIP extracts the client IP, honouring X-Forwarded-For behind a proxy.
func realIP(r *http.Request) string {
	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
		// Take the first (leftmost) address — that's the original client.
		if idx := strings.IndexByte(fwd, ','); idx != -1 {
			return strings.TrimSpace(fwd[:idx])
		}
		return strings.TrimSpace(fwd)
	}
	if fwd := r.Header.Get("X-Real-Ip"); fwd != "" {
		return fwd
	}
	// Strip port from RemoteAddr.
	addr := r.RemoteAddr
	if idx := strings.LastIndexByte(addr, ':'); idx != -1 {
		return addr[:idx]
	}
	return addr
}
