package middleware

import (
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/roadmap/internal/logctx"
)

type contextKey string

const TraceIDKey contextKey = "trace_id"

// slowRequestThreshold is the duration above which a request is logged at Warn
// rather than Info. AI calls regularly take 5–15 s, so 3 s is the right floor.
const slowRequestThreshold = 3 * time.Second

type spyReadCloser struct {
	io.ReadCloser
	bytesRead int
}

type spyResponseWriter struct {
	http.ResponseWriter
	bytesWritten int
	statusCode   int
}

func (r *spyReadCloser) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	r.bytesRead += n
	return n, err
}

func (w *spyResponseWriter) Write(p []byte) (int, error) {
	if w.statusCode == 0 {
		w.statusCode = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(p)
	w.bytesWritten += n
	return n, err
}

func (w *spyResponseWriter) WriteHeader(statusCode int) {
	w.statusCode = statusCode
	w.ResponseWriter.WriteHeader(statusCode)
}

func RequestLogger(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx, lc := logctx.New(r.Context())
			r = r.WithContext(ctx)

			spyReader := &spyReadCloser{ReadCloser: r.Body}
			r.Body = spyReader

			spyWriter := &spyResponseWriter{ResponseWriter: w}

			start := time.Now()
			next.ServeHTTP(spyWriter, r)
			duration := time.Since(start)

			attrs := []any{
				"method", r.Method,
				"path", r.URL.Path,
				"client_ip", redactIP(clientIP(r)),
				"duration", formatDuration(duration),
				"request_body_bytes", spyReader.bytesRead,
				"response_status", spyWriter.statusCode,
				"response_body_bytes", spyWriter.bytesWritten,
			}

			// Normalized route pattern — /projects/{projectID}/roadmap instead of the UUID.
			if rctx := chi.RouteContext(r.Context()); rctx != nil {
				if pattern := rctx.RoutePattern(); pattern != "" {
					attrs = append(attrs, "route", pattern)
				}
			}

			// Per-request ID injected by chi's RequestID middleware — use for log correlation.
			if reqID := chimiddleware.GetReqID(r.Context()); reqID != "" {
				attrs = append(attrs, "request_id", reqID)
			}

			if ua := r.UserAgent(); ua != "" {
				attrs = append(attrs, "user_agent", ua)
			}

			if traceID, ok := r.Context().Value(TraceIDKey).(string); ok && traceID != "" {
				attrs = append(attrs, "trace_id", traceID)
			}
			if lc.UserID != nil {
				attrs = append(attrs, "user_id", lc.UserID.String())
			}
			if lc.ProjectID != nil {
				attrs = append(attrs, "project_id", lc.ProjectID.String())
			}
			if lc.RoadmapID != nil {
				attrs = append(attrs, "roadmap_id", lc.RoadmapID.String())
			}
			if lc.Plan != "" {
				attrs = append(attrs, "plan", lc.Plan)
			}
			if lc.AIDurationMs > 0 {
				attrs = append(attrs, "ai_duration_ms", lc.AIDurationMs)
			}
			if lc.Error != nil {
				attrs = append(attrs, "error", lc.Error)
			}

			if duration > slowRequestThreshold {
				logger.Warn("slow request", attrs...)
			} else {
				logger.Info("request completed", attrs...)
			}
		})
	}
}

func formatDuration(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%.2fms", float64(d)/float64(time.Millisecond))
	}
	return fmt.Sprintf("%.2fs", d.Seconds())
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

func redactIP(address string) string {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		host = address
	}

	ip := net.ParseIP(host)
	if ip == nil {
		return address
	}

	if ip4 := ip.To4(); ip4 != nil {
		parts := strings.Split(host, ".")
		if len(parts) == 4 {
			parts[3] = "x"
			return strings.Join(parts, ".")
		}
	}

	return host
}
