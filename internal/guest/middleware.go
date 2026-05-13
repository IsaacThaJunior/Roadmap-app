package guest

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

func GuestSessionFromContext(ctx context.Context) (string, bool) {
	token, ok := ctx.Value(guestKey{}).(string)
	return token, ok && token != ""
}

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

func GuestClientIP(r *http.Request) string {
	return clientIP(r)
}

func GuestIPRateLimiter() func(http.Handler) http.Handler {
	return httprate.Limit(
		3,
		15*time.Minute,
		httprate.WithKeyFuncs(func(r *http.Request) (string, error) {
			return rateLimitKey(r), nil
		}),
	)
}

func rateLimitKey(r *http.Request) string {
	ip := clientIP(r)
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return ip
	}
	if parsed.To4() != nil {
		return parsed.String()
	}
	_, subnet, err := net.ParseCIDR(parsed.String() + "/64")
	if err != nil {
		return parsed.String()
	}
	return subnet.String()
}

func clientIP(r *http.Request) string {
	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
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
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
