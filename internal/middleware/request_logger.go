package middleware

import (
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/roadmap/internal/logctx"
)

const TraceIDKey contextKey = "trace_id"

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
				"client_ip", redactIP(r.RemoteAddr),
				slog.Duration("duration", duration),
				"request_body_bytes", spyReader.bytesRead,
				"response_status", spyWriter.statusCode,
				"response_body_bytes", spyWriter.bytesWritten,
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
			if lc.Error != nil {
				attrs = append(attrs, "error", lc.Error)
			}

			logger.Info("request completed", attrs...)
		})
	}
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
